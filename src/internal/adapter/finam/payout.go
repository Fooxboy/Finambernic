package finam

import (
	"context"
	"errors"
	"time"

	ca "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/corporateactions"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/genproto/googleapis/type/decimal"
)

const (
	payoutLimit = 100
	payoutPages = 8
)

var (
	payoutZone = time.FixedZone("MSK", 3*3600)
	errPayouts = errors.New("неполные или некорректные данные календаря")
)

// FutureDividends returns record dates, not payment dates. The response
// carries no symbol, so keep each request tied to one listing.
func (c *Client) FutureDividends(ctx context.Context, symbol string) ([]domain.PayoutEvent, error) {
	return readPayouts(ctx, c, symbol, &c.dividendsPace, func(ctx context.Context, offset int32) ([]*ca.Dividend, *ca.Pagination, error) {
		r, err := c.actions.GetFutureDividends(ctx, &ca.GetFutureDividendsRequest{
			Symbol: symbol, Limit: payoutLimit, Offset: offset, SortDirection: ca.SortDirection_ASC,
		})
		if err != nil {
			return nil, nil, rpcError("GetFutureDividends", err)
		}
		if r == nil {
			return nil, nil, errPayouts
		}
		if p := r.Pagination; p != nil && p.Total != 0 {
			end := int64(offset) + int64(len(r.Dividends))
			if int64(p.Total) < end || p.HasNext != (int64(p.Total) > end) {
				return nil, nil, errPayouts
			}
		}
		return r.Dividends, r.Pagination, nil
	}, func(d *ca.Dividend) (domain.PayoutEvent, error) {
		return payoutEvent(symbol, "DIVIDEND", d.GetDate(), d.GetAmount(), d.GetCurrency())
	})
}

func payoutDay(t time.Time) time.Time {
	y, m, d := t.In(payoutZone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, payoutZone)
}

func payoutDate(t time.Time) *date.Date {
	return &date.Date{Year: int32(t.Year()), Month: int32(t.Month()), Day: int32(t.Day())}
}

// FutureBondEvents includes both calendar endpoints in Moscow time.
func (c *Client) FutureBondEvents(ctx context.Context, symbol string, from, to time.Time) ([]domain.PayoutEvent, error) {
	if from.IsZero() || to.IsZero() {
		return nil, errPayouts
	}
	from, to = payoutDay(from), payoutDay(to)
	if from.After(to) || from.Year() < 1 || to.Year() > 9999 {
		return nil, errPayouts
	}
	return readPayouts(ctx, c, symbol, &c.bondsPace, func(ctx context.Context, offset int32) ([]*ca.BondEvent, *ca.Pagination, error) {
		r, err := c.actions.GetFutureBondsEvents(ctx, &ca.GetFutureBondsEventsRequest{
			Symbol: symbol, DateFrom: payoutDate(from), DateTo: payoutDate(to),
			Limit: payoutLimit, Offset: offset, SortDirection: ca.SortDirection_ASC,
		})
		if err != nil {
			return nil, nil, rpcError("GetFutureBondsEvents", err)
		}
		if r.GetSymbol() != symbol {
			return nil, nil, errPayouts
		}
		return r.Events, r.Pagination, nil
	}, func(b *ca.BondEvent) (domain.PayoutEvent, error) {
		var details bool
		switch b.GetType() {
		case ca.BondEventType_COUPON:
			details = b.GetCouponDetails() != nil
		case ca.BondEventType_AMORTIZATION:
			details = b.GetAmortizationDetails() != nil
		case ca.BondEventType_OFFER:
			details = b.GetOfferDetails() != nil
		default:
			return domain.PayoutEvent{}, errPayouts
		}
		if b.EventDetails != nil && !details {
			return domain.PayoutEvent{}, errPayouts
		}
		e, err := payoutEvent(symbol, b.Type.String(), b.Date, b.Value, b.Currency.GetValue())
		if err != nil || e.Date.Before(from) || e.Date.After(to) {
			return domain.PayoutEvent{}, errPayouts
		}
		if record := b.GetCouponDetails().GetRecordDate(); record != nil {
			e.RecordDate, err = payoutTime(record)
			if err != nil {
				return domain.PayoutEvent{}, err
			}
		}
		return e, nil
	})
}

func payoutTime(d *date.Date) (time.Time, error) {
	if d == nil || d.Year < 1 || d.Year > 9999 || d.Month < 1 || d.Month > 12 || d.Day < 1 || d.Day > 31 {
		return time.Time{}, errPayouts
	}
	at := time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, payoutZone)
	if at.Day() != int(d.Day) { // time.Date normalizes dates such as February 30.
		return time.Time{}, errPayouts
	}
	return at, nil
}

func payoutEvent(symbol, kind string, d *date.Date, value *decimal.Decimal, currency string) (domain.PayoutEvent, error) {
	at, err := payoutTime(d)
	if err != nil || currency != "" && len(currency) != 3 {
		return domain.PayoutEvent{}, errPayouts
	}
	for _, c := range currency {
		if c < 'A' || c > 'Z' {
			return domain.PayoutEvent{}, errPayouts
		}
	}
	amount, err := number(value)
	if err != nil {
		return domain.PayoutEvent{}, errPayouts
	}
	return domain.PayoutEvent{Symbol: symbol, Date: at, Kind: kind, Amount: amount, Currency: currency}, nil
}

// Pagination.total is ignored by the bond endpoint. Advance by the actual
// row count and follow has_next, even if the server reduces the page size.
func readPayouts[T any](ctx context.Context, c *Client, symbol string, pace *historyPacer,
	fetch func(context.Context, int32) ([]T, *ca.Pagination, error),
	decode func(T) (domain.PayoutEvent, error),
) ([]domain.PayoutEvent, error) {
	if !validID(symbol) {
		return nil, errPayouts
	}
	var events []domain.PayoutEvent
	type eventKey struct {
		date                   time.Time
		kind, currency, amount string
	}
	seen := make(map[eventKey]bool)
	for range payoutPages {
		if err := pace.wait(ctx); err != nil {
			return nil, err
		}
		call, cancel, err := c.authorize(ctx, "", readRequest)
		if err != nil {
			return nil, err
		}
		offset := int32(len(events))
		rows, p, err := fetch(call, offset)
		cancel()
		if err != nil {
			return nil, err
		}
		if len(rows) > payoutLimit || p == nil && (offset != 0 || len(rows) == payoutLimit) {
			return nil, errPayouts
		}
		if p != nil && (p.Offset != offset || p.Limit < 0 || p.Limit > 0 && len(rows) > int(p.Limit) || p.HasNext && len(rows) == 0) {
			return nil, errPayouts
		}
		for _, row := range rows {
			e, err := decode(row)
			if err != nil {
				return nil, err
			}
			// There is no event ID. Do not silently drop or count a possible
			// duplicate twice. Compare numerical values across wire formats.
			k := eventKey{date: e.Date, kind: e.Kind, currency: e.Currency}
			if e.Amount != nil {
				n := portfolio.Rational(e.Amount)
				if n == nil || n.Sign() < 0 {
					return nil, errPayouts
				}
				k.amount = n.RatString()
			}
			if seen[k] {
				return nil, errPayouts
			}
			seen[k] = true
			events = append(events, e)
		}
		if !p.GetHasNext() {
			return events, nil
		}
	}
	return nil, errPayouts
}
