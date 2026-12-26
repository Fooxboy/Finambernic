package finam

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	ca "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/corporateactions"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type payoutServer struct {
	ca.UnimplementedCorporateActionsServiceServer
	dividends func(int32) (*ca.GetFutureDividendsResponse, error)
	bonds     func(*ca.GetFutureBondsEventsRequest) (*ca.GetFutureBondsEventsResponse, error)
}

func (s *payoutServer) client(t *testing.T) *Client {
	return testClient(t, func(g *grpc.Server) { ca.RegisterCorporateActionsServiceServer(g, s) })
}

func (s *payoutServer) GetFutureDividends(ctx context.Context, req *ca.GetFutureDividendsRequest) (*ca.GetFutureDividendsResponse, error) {
	if !slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"}) ||
		s.dividends == nil || req.Symbol != "TEST@MISX" || req.Limit != payoutLimit || req.SortDirection != ca.SortDirection_ASC {
		return nil, status.Error(codes.InvalidArgument, "unexpected request")
	}
	return s.dividends(req.Offset)
}

func (s *payoutServer) GetFutureBondsEvents(ctx context.Context, req *ca.GetFutureBondsEventsRequest) (*ca.GetFutureBondsEventsResponse, error) {
	if !slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"}) ||
		s.bonds == nil || req.Symbol != "BOND@MISX" || req.Limit != payoutLimit || req.SortDirection != ca.SortDirection_ASC {
		return nil, status.Error(codes.InvalidArgument, "unexpected request")
	}
	return s.bonds(req)
}

func TestFutureDividendsPages(t *testing.T) {
	s := &payoutServer{dividends: func(offset int32) (*ca.GetFutureDividendsResponse, error) {
		row := &ca.Dividend{Date: &date.Date{Year: 2028, Month: 2, Day: 29}}
		switch offset {
		case 0:
			row.Amount = &decimal.Decimal{Value: "0.012345678901"}
			row.Currency = "USD"
		case 1:
			row.Date.Month = 4 // Undeclared amount and currency.
		default:
			return nil, status.Error(codes.InvalidArgument, "bad offset")
		}
		return &ca.GetFutureDividendsResponse{
			Dividends: []*ca.Dividend{row}, Pagination: &ca.Pagination{Total: 2, Offset: offset, Limit: 1, HasNext: offset == 0},
		}, nil
	}}
	c := s.client(t)
	rows, err := c.FutureDividends(t.Context(), "TEST@MISX")
	if err != nil || len(rows) != 2 {
		t.Fatalf("got %d rows: %v", len(rows), err)
	}
	_, zone := rows[0].Date.Zone()
	if rows[0].Symbol != "TEST@MISX" || rows[0].Kind != "DIVIDEND" || rows[0].Amount == nil ||
		*rows[0].Amount != "0.012345678901" || rows[0].Currency != "USD" || zone != 3*3600 ||
		!rows[0].Date.Equal(time.Date(2028, 2, 28, 21, 0, 0, 0, time.UTC)) || !rows[0].RecordDate.IsZero() ||
		rows[1].Amount != nil || rows[1].Currency != "" || rows[1].Date.Month() != time.April {
		t.Errorf("unexpected dividend data: %+v", rows)
	}
}

func TestFutureBondEventsDates(t *testing.T) {
	start := &date.Date{Year: 2027, Month: 1, Day: 1}
	end := &date.Date{Year: 2027, Month: 1, Day: 31}
	s := &payoutServer{bonds: func(req *ca.GetFutureBondsEventsRequest) (*ca.GetFutureBondsEventsResponse, error) {
		if !proto.Equal(req.DateFrom, start) || !proto.Equal(req.DateTo, end) || req.Offset != 0 {
			return nil, status.Error(codes.InvalidArgument, "wrong calendar range")
		}
		return &ca.GetFutureBondsEventsResponse{
			Symbol: req.Symbol, Pagination: &ca.Pagination{Total: 100}, // Total is ignored for bonds.
			Events: []*ca.BondEvent{
				{Date: start, Type: ca.BondEventType_COUPON, Currency: wrapperspb.String("RUB"), Value: &decimal.Decimal{Value: "41.50"},
					EventDetails: &ca.BondEvent_CouponDetails{CouponDetails: &ca.CouponEventDetails{
						RecordDate: &date.Date{Year: 2026, Month: 12, Day: 29},
					}}},
				{Date: start, Type: ca.BondEventType_AMORTIZATION, Currency: wrapperspb.String("RUB"), Value: &decimal.Decimal{Value: "100"}},
				{Date: end, Type: ca.BondEventType_OFFER, EventDetails: &ca.BondEvent_OfferDetails{OfferDetails: &ca.OfferEventDetails{Price: &decimal.Decimal{Value: "95"}}}},
			},
		}, nil
	}}
	from := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 31).Add(-time.Nanosecond)
	rows, err := s.client(t).FutureBondEvents(t.Context(), "BOND@MISX", from, to)
	if err != nil || len(rows) != 3 {
		t.Fatalf("got %d rows: %v", len(rows), err)
	}
	if rows[0].Symbol != "BOND@MISX" || !rows[0].Date.Equal(from) || !rows[0].RecordDate.Equal(from.AddDate(0, 0, -3)) ||
		rows[0].Kind != "COUPON" || rows[0].Currency != "RUB" || rows[0].Amount == nil || *rows[0].Amount != "41.50" ||
		rows[1].Kind != "AMORTIZATION" || rows[1].Amount == nil || *rows[1].Amount != "100" ||
		rows[2].Kind != "OFFER" || rows[2].Amount != nil || rows[2].Currency != "" || !rows[2].Date.Equal(from.AddDate(0, 0, 30)) {
		t.Errorf("unexpected bond data: %+v", rows)
	}
}

func TestFutureBondEventsRejectInvalidResponse(t *testing.T) {
	day := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, damage := range map[string]func(*ca.GetFutureBondsEventsResponse){
		"wrong venue":  func(r *ca.GetFutureBondsEventsResponse) { r.Symbol = "BOND@OTHR" },
		"out of range": func(r *ca.GetFutureBondsEventsResponse) { r.Events[0].Date.Day = 2 },
		"unknown kind": func(r *ca.GetFutureBondsEventsResponse) { r.Events[0].Type = 101 },
		"wrong details": func(r *ca.GetFutureBondsEventsResponse) {
			r.Events[0].EventDetails = &ca.BondEvent_OfferDetails{OfferDetails: &ca.OfferEventDetails{}}
		},
		"invalid record date": func(r *ca.GetFutureBondsEventsResponse) {
			r.Events[0].EventDetails = &ca.BondEvent_CouponDetails{CouponDetails: &ca.CouponEventDetails{RecordDate: &date.Date{Year: 2026, Month: 2, Day: 29}}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &payoutServer{bonds: func(req *ca.GetFutureBondsEventsRequest) (*ca.GetFutureBondsEventsResponse, error) {
				r := &ca.GetFutureBondsEventsResponse{Symbol: req.Symbol, Events: []*ca.BondEvent{{Date: req.DateFrom, Type: ca.BondEventType_COUPON}}}
				damage(r)
				return r, nil
			}}
			if rows, err := s.client(t).FutureBondEvents(t.Context(), "BOND@MISX", day, day); !errors.Is(err, errPayouts) || len(rows) != 0 {
				t.Fatalf("accepted invalid bond event: %v", err)
			}
		})
	}
}

func TestFutureDividendsRejectInvalidResponse(t *testing.T) {
	day := &date.Date{Year: 2027, Month: 1, Day: 1}
	for name, response := range map[string]*ca.GetFutureDividendsResponse{
		"no date":            {Dividends: []*ca.Dividend{{}}},
		"normalized date":    {Dividends: []*ca.Dividend{{Date: &date.Date{Year: 2027, Month: 2, Day: 29}}}},
		"missing year":       {Dividends: []*ca.Dividend{{Date: &date.Date{Month: 2, Day: 1}}}},
		"negative":           {Dividends: []*ca.Dividend{{Date: day, Amount: &decimal.Decimal{Value: "-1"}}}},
		"malformed":          {Dividends: []*ca.Dividend{{Date: day, Amount: &decimal.Decimal{Value: "1/3"}}}},
		"huge exponent":      {Dividends: []*ca.Dividend{{Date: day, Amount: &decimal.Decimal{Value: "1e100000"}}}},
		"malformed currency": {Dividends: []*ca.Dividend{{Date: day, Currency: "A B"}}},
		"stalled":            {Pagination: &ca.Pagination{HasNext: true}},
		"gap":                {Pagination: &ca.Pagination{Total: 1}},
		"offset":             {Pagination: &ca.Pagination{Offset: 1}},
		"numerically equal":  {Dividends: []*ca.Dividend{{Date: day, Amount: &decimal.Decimal{Value: "10"}}, {Date: day, Amount: &decimal.Decimal{Value: "1e1"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &payoutServer{dividends: func(int32) (*ca.GetFutureDividendsResponse, error) { return response, nil }}
			if rows, err := s.client(t).FutureDividends(t.Context(), "TEST@MISX"); !errors.Is(err, errPayouts) || len(rows) != 0 {
				t.Fatalf("accepted invalid dividend: %v", err)
			}
		})
	}
}

func TestPayoutRPCFailure(t *testing.T) {
	s := &payoutServer{dividends: func(offset int32) (*ca.GetFutureDividendsResponse, error) {
		if offset == 0 {
			return &ca.GetFutureDividendsResponse{Dividends: []*ca.Dividend{{Date: &date.Date{Year: 2027, Month: 1, Day: 1}}}, Pagination: &ca.Pagination{HasNext: true}}, nil
		}
		return nil, status.Error(codes.ResourceExhausted, "sensitive message")
	}}
	c := s.client(t)
	if rows, err := c.FutureDividends(t.Context(), "TEST@MISX"); status.Code(err) != codes.ResourceExhausted || strings.Contains(err.Error(), "sensitive") || len(rows) != 0 {
		t.Fatalf("expected sanitized error and no partial rows, got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.FutureDividends(ctx, "TEST@MISX"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancellation lost: %v", err)
	}
	if _, err := c.FutureDividends(t.Context(), " "); !errors.Is(err, errPayouts) {
		t.Errorf("empty symbol accepted: %v", err)
	}
	if _, err := c.FutureBondEvents(t.Context(), "BOND@MISX", time.Time{}, time.Now()); !errors.Is(err, errPayouts) {
		t.Errorf("bad interval accepted: %v", err)
	}
	if _, err := c.actions.GetPastDividends(t.Context(), &ca.GetPastDividendsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("unrelated method left the read-only allowlist: %v", err)
	}
}

func TestPayoutPageBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Client{gate: make(chan struct{}, 1), secret: "test-secret"}
		c.access = access{token: "test-token", session: domain.Session{ReadOnly: true, ExpiresAt: time.Now().Add(time.Hour)}}
		var calls int
		rows, err := readPayouts(t.Context(), c, "TEST@MISX", &c.dividendsPace,
			func(_ context.Context, offset int32) ([]*date.Date, *ca.Pagination, error) {
				calls++
				return []*date.Date{{Year: 2027, Month: 1, Day: offset + 1}}, &ca.Pagination{Offset: offset, HasNext: true}, nil
			}, func(d *date.Date) (domain.PayoutEvent, error) {
				return payoutEvent("TEST@MISX", "DIVIDEND", d, nil, "")
			})
		if !errors.Is(err, errPayouts) || calls != payoutPages || len(rows) != 0 {
			t.Errorf("endless pagination gave %d rows from %d calls: %v", len(rows), calls, err)
		}
	})
}
