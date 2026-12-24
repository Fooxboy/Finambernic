package app

import (
	"strconv"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type TicketStage uint8

const (
	LoadingOrder TicketStage = iota + 1
	OrderBlocked
	EditOrder
	EditDigits
	CheckingOrder
	ReviewOrder
)

// Ticket is an overlay on the instrument. Only a separate hold can submit it.
// A review is an immutable snapshot, separate from the live portfolio.
type Ticket struct {
	Stage                     TicketStage
	Draft                     order.Draft
	Row                       portfolio.Row
	Cash                      *domain.Decimal
	CheckedAt                 time.Time
	Message                   string
	CheckPrice                bool
	CheckStop, CheckCondition bool
	Digits                    Digits
	savedLimit                domain.Decimal
	savedStop                 domain.Decimal
	savedCondition            order.Condition
}

func (t *Ticket) Active() bool  { return t.Stage != 0 }
func (t *Ticket) Loading() bool { return t.Stage == LoadingOrder || t.Stage == CheckingOrder }

func (m *Model) openTicket(side order.Side) Effect {
	m.Ticket = Ticket{Stage: LoadingOrder, Draft: order.Draft{Symbol: m.Selected(), Side: side}}
	return FetchOrder
}

func (t *Ticket) Block(reason string) {
	t.Stage = OrderBlocked
	t.Message = reason
}

// Keep edits when a network error interrupts a review. The previous
// snapshot is still editable, but cannot be used as a completed review.
func (t *Ticket) LoadFailed(reason string) {
	if t.Stage == CheckingOrder {
		t.Stage, t.Message = EditOrder, reason
		return
	}
	t.Block(reason)
}

// SetSnapshot checks a fresh account-specific snapshot on entry and again on
// review. Changing the lot must never silently change the requested quantity.
func (t *Ticket) SetSnapshot(row portfolio.Row, cash *domain.Decimal, now time.Time) {
	if !t.Loading() {
		return
	}
	if row.Position.Symbol != t.Draft.Symbol || row.Params.AccountID == "" {
		t.Block("Данные инструмента изменились. Откройте заявку заново.")
		return
	}
	first := t.Stage == LoadingOrder
	if !first && (row.Params.AccountID != t.Row.Params.AccountID ||
		row.Params.TradeLotSize != t.Row.Params.TradeLotSize ||
		row.Asset.QuoteCurrency != t.Row.Asset.QuoteCurrency) {
		t.Block("Изменились условия заявки. Создайте новый черновик.")
		return
	}
	t.Row, t.Cash, t.CheckedAt, t.Message = row, cash, now, ""
	if first {
		draft, err := order.New(row, t.Draft.Side)
		if err != nil {
			t.Block(err.Error())
			return
		}
		t.Draft = draft
		t.Stage = EditOrder
		return
	}
	if _, err := t.Draft.Estimate(row); err != nil {
		t.Stage, t.Message = EditOrder, err.Error()
		return
	}
	t.Stage = ReviewOrder
}

func (t *Ticket) updateQuote(q domain.Quote) {
	if t.Stage != EditOrder && t.Stage != EditDigits {
		return
	}
	if q.Symbol == t.Draft.Symbol && q.Timestamp.After(t.Row.Quote.Timestamp) {
		t.Row.Quote = q
	}
}

func (t Ticket) candidate() order.Draft {
	d := t.Draft
	if t.Stage == EditDigits {
		if t.CheckPrice {
			d.LimitPrice = t.Digits.Value()
		} else if t.CheckStop {
			d.StopPrice = t.Digits.Value()
		} else {
			d.Lots, _ = strconv.ParseInt(string(t.Digits.Value()), 10, 64)
		}
	}
	return d
}

func (t Ticket) Preview() (order.Estimate, error) { return t.candidate().Estimate(t.Row) }

func (t Ticket) Step() domain.Decimal {
	d := t.candidate()
	price := d.LimitPrice
	if t.CheckStop || !d.Kind.HasLimit() {
		price = d.StopPrice
	}
	step, _ := order.Step(t.Row, price)
	return step
}

// Warnings qualify an estimate. A cash balance is not a broker-approved limit.
func (t Ticket) Warning() string {
	e, err := t.Preview()
	if err != nil {
		return ""
	}
	if t.Draft.Side == order.Buy {
		cash, total := portfolio.Rational(t.Cash), portfolio.Rational(&e.Total)
		if cash == nil {
			return "Остаток собственных средств неизвестен."
		}
		if total != nil && cash.Cmp(total) < 0 {
			return "Сумма превышает собственные средства."
		}
	}
	if t.Row.Params.IsTradable == nil {
		return "Финам не подтвердил доступность торгов."
	}
	if t.Draft.Kind == order.Stop {
		return "Оценка по стоп-цене. Исполнение по рынку может отличаться."
	}
	if t.Draft.Kind == order.Market {
		q := t.Row.Quote
		stamp := q.AskTime
		if t.Draft.Side == order.Sell {
			stamp = q.BidTime
		}
		if stamp.IsZero() {
			stamp = q.Timestamp
		}
		if stamp.IsZero() || t.CheckedAt.Sub(stamp) > time.Minute {
			return "Котировка может быть устаревшей."
		}
		return "Цена исполнения может отличаться."
	}
	return ""
}

func (t *Ticket) startDigits() {
	value, decimals := domain.Decimal(strconv.FormatInt(t.Draft.Lots, 10)), 0
	if t.CheckPrice {
		value, decimals = t.Draft.LimitPrice, int(t.Row.Asset.Decimals)
	} else if t.CheckStop {
		value, decimals = t.Draft.StopPrice, int(t.Row.Asset.Decimals)
	}
	editor, err := NewDigits(value, decimals)
	if err != nil {
		t.Message = err.Error()
		return
	}
	t.Digits, t.Stage = editor, EditDigits
}

func (t *Ticket) handle(k Key) Effect {
	if k == Back {
		t.Message = ""
		switch t.Stage {
		case ReviewOrder, CheckingOrder, EditDigits:
			t.Stage = EditOrder
		default:
			*t = Ticket{}
		}
		return None
	}
	switch t.Stage {
	case OrderBlocked:
		if k == Toggle {
			*t = Ticket{Stage: LoadingOrder, Draft: order.Draft{Side: t.Draft.Side, Symbol: t.Draft.Symbol}}
			return FetchOrder
		}
	case EditDigits:
		t.Message = ""
		if k == Accept {
			d := t.candidate()
			if _, err := d.Estimate(t.Row); err != nil {
				t.Message = err.Error()
				return None
			}
			t.Draft, t.Stage = d, EditOrder
		} else {
			t.Digits.Handle(k)
		}
	case EditOrder:
		t.Message = ""
		switch k {
		case Prev, Next:
			t.changeKind(k)
		case Up, Down:
			t.changeField(k)
		case Left, Right:
			delta := int64(1)
			if k == Left {
				delta = -1
			}
			if t.CheckCondition {
				t.flipCondition()
			} else if t.CheckStop {
				price, err := t.Draft.AdjustStop(t.Row, delta)
				if err != nil {
					t.Message = err.Error()
				} else {
					t.Draft.StopPrice = price
				}
			} else if t.CheckPrice {
				price, err := t.Draft.AdjustPrice(t.Row, delta)
				if err != nil {
					t.Message = err.Error()
				} else {
					t.Draft.LimitPrice = price
				}
			} else {
				t.Draft.Lots = max(1, min(999999999, t.Draft.Lots+delta))
			}
		case Accept:
			if t.CheckCondition {
				t.flipCondition()
			} else {
				t.startDigits()
			}
		case Toggle:
			// A missing market quote may have returned since the last snapshot.
			// Always reload before reviewing and validate on the new data.
			t.Stage = CheckingOrder
			return FetchOrder
		}
	}
	return None
}

func (t *Ticket) changeKind(k Key) {
	d := &t.Draft
	if d.Kind.HasLimit() {
		t.savedLimit = d.LimitPrice
	}
	if d.Kind.HasStop() {
		t.savedStop, t.savedCondition = d.StopPrice, d.Condition
	}
	d.LimitPrice, d.StopPrice, d.Condition = "", "", 0
	if k == Next {
		d.Kind = d.Kind%order.StopLimit + 1
	} else if d.Kind == order.Limit {
		d.Kind = order.StopLimit
	} else {
		d.Kind--
	}
	if d.Kind.HasLimit() {
		d.LimitPrice = t.savedLimit
	}
	if d.Kind.HasStop() {
		d.StopPrice, d.Condition = t.savedStop, t.savedCondition
		if d.StopPrice == "" {
			d.StopPrice, d.Condition = t.savedLimit, order.LastUp
			if d.Side == order.Sell {
				d.Condition = order.LastDown
			}
		}
	}
	t.CheckPrice, t.CheckCondition, t.CheckStop = false, false, false
}

func (t *Ticket) flipCondition() {
	if t.Draft.Condition == order.LastUp {
		t.Draft.Condition = order.LastDown
	} else {
		t.Draft.Condition = order.LastUp
	}
}

func (t *Ticket) changeField(k Key) {
	fields := []*bool{nil}
	if t.Draft.Kind.HasStop() {
		fields = append(fields, &t.CheckCondition, &t.CheckStop)
	}
	if t.Draft.Kind.HasLimit() {
		fields = append(fields, &t.CheckPrice)
	}
	at := 0
	for i, field := range fields {
		if field != nil && *field {
			at = i
			*field = false
		}
	}
	if k == Down {
		at++
	} else {
		at--
	}
	if next := fields[(at+len(fields))%len(fields)]; next != nil {
		*next = true
	}
}
