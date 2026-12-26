package app

import (
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

var payoutZone = time.FixedZone("MSK", 3*3600)

// Date is a record date for dividends, an event date for bonds and a
// transaction timestamp for credits. Only credits describe actual cash flow.
type PayoutRow struct {
	Date, RecordDate                          time.Time
	Kind, Name, Symbol, Currency, Description string
	Quantity, Unit, Amount                    *domain.Decimal
}

func (r PayoutRow) Label() string { return payoutLabel(r.Kind) }

func payoutLabel(kind string) string {
	switch kind {
	case "DIVIDEND":
		return "Дивиденды"
	case "COUPON":
		return "Купон"
	case "AMORTIZATION":
		return "Амортизация"
	case "OFFER":
		return "Оферта"
	}
	return "Доход"
}

type payoutTab struct {
	months  map[time.Time][]PayoutRow
	month   time.Time
	index   int
	problem string
}

type CalendarView struct {
	Month, AsOf             time.Time
	Actual, Loading, Detail bool
	Problem                 string
	Index                   int
	Rows                    []PayoutRow
	Total                   *domain.Decimal
	Currency                string
	Incomplete              bool

	plan, credits payoutTab
	returnTo      Page
	instrument    string
	returnDepth   bool
}

func payoutMonth(at time.Time) time.Time {
	t := at.In(payoutZone)
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, payoutZone)
}

func (v *CalendarView) tab() *payoutTab {
	if v.Actual {
		return &v.credits
	}
	return &v.plan
}

func (tab *payoutTab) add(row PayoutRow) {
	month := payoutMonth(row.Date)
	tab.months[month] = append(tab.months[month], row)
}

func (tab *payoutTab) prepare(start, end time.Time, step int) {
	for _, rows := range tab.months {
		slices.SortStableFunc(rows, func(a, b PayoutRow) int {
			if cmp := a.Date.Compare(b.Date); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.Symbol, b.Symbol)
		})
	}
	// Initially show the nearest month with data. On refresh keep the
	// selected month, even if a previously announced event disappeared.
	if !tab.month.IsZero() && !tab.month.Before(start) && tab.month.Before(end) {
		return
	}
	tab.month = start
	if step < 0 {
		tab.month = end.AddDate(0, -1, 0)
	}
	tab.jump(step, start, end, true)
}

func (tab *payoutTab) jump(step int, start, end time.Time, includeCurrent bool) {
	candidate := tab.month
	if !includeCurrent {
		candidate = candidate.AddDate(0, step, 0)
	}
	for ; !candidate.Before(start) && candidate.Before(end); candidate = candidate.AddDate(0, step, 0) {
		if len(tab.months[candidate]) > 0 {
			tab.month, tab.index = candidate, 0
			return
		}
	}
}

func (v *CalendarView) Apply(asOf time.Time, positions []portfolio.Row, events []domain.PayoutEvent, tx []domain.Transaction, forecastProblem, actualProblem string) {
	if asOf.IsZero() {
		v.Fail("Время Финама недоступно.")
		return
	}
	v.AsOf, v.Loading, v.Detail = asOf.In(payoutZone), false, false
	v.plan = payoutTab{month: v.plan.month, months: make(map[time.Time][]PayoutRow), problem: forecastProblem}
	v.credits = payoutTab{month: v.credits.month, months: make(map[time.Time][]PayoutRow), problem: actualProblem}
	current := payoutMonth(asOf)
	today := current.AddDate(0, 0, v.AsOf.Day()-1)
	start, end := current.AddDate(0, -3, 0), current.AddDate(0, 12, 0)
	bySymbol := make(map[string]portfolio.Row, len(positions))
	for _, r := range positions {
		symbol := r.Position.Symbol
		if _, exists := bySymbol[symbol]; exists {
			bySymbol[symbol] = portfolio.Row{}
			continue
		}
		bySymbol[symbol] = r
	}
	for _, event := range events {
		if event.Date.Before(today) || !event.Date.Before(end) {
			continue
		}
		if row, ok := forecastRow(event, bySymbol[event.Symbol], today); ok {
			v.plan.add(row)
		}
	}
	for _, transaction := range tx {
		if transaction.Category != "INCOME" || transaction.At.Before(start) || !transaction.At.Before(asOf) {
			continue
		}
		if row, ok := creditRow(transaction, bySymbol); ok {
			v.credits.add(row)
		}
	}
	v.plan.prepare(current, end, 1)
	v.credits.prepare(start, current.AddDate(0, 1, 0), -1)
	v.selectMonth()
}

func forecastRow(e domain.PayoutEvent, position portfolio.Row, today time.Time) (PayoutRow, bool) {
	qty := portfolio.Rational(position.Position.Quantity)
	if e.Symbol == "" || position.Position.Symbol != e.Symbol || qty == nil || qty.Sign() <= 0 {
		return PayoutRow{}, false
	}
	row := PayoutRow{
		Date: e.Date.In(payoutZone), RecordDate: e.RecordDate, Kind: e.Kind, Name: position.Name,
		Symbol: e.Symbol, Quantity: position.Position.Quantity, Currency: e.Currency, Unit: e.Amount,
	}
	switch e.Kind {
	case "OFFER":
		// An offer is a choice, not an automatic payment.
		return row, true
	case "DIVIDEND", "COUPON", "AMORTIZATION":
	default:
		return PayoutRow{}, false
	}
	// Today's holdings cannot tell us who held the bond on a past record date.
	if !e.RecordDate.IsZero() && e.RecordDate.Before(today) {
		return row, true
	}
	if unit := portfolio.Rational(e.Amount); unit != nil && unit.Sign() >= 0 && e.Currency != "" {
		row.Amount = portfolio.ExactDecimal(unit.Mul(unit, qty))
	}
	return row, true
}

func creditRow(tx domain.Transaction, positions map[string]portfolio.Row) (PayoutRow, bool) {
	money := tx.Original
	if money == nil || money.Currency == "" || money.Units == 0 && money.Nanos == 0 {
		money = tx.Change
	}
	if money == nil || money.Currency == "" || money.Units < 0 || money.Nanos < 0 || money.Units == 0 && money.Nanos == 0 {
		return PayoutRow{}, false
	}
	row := PayoutRow{
		Date: tx.At.In(payoutZone), Kind: incomeKind(tx.Name), Name: tx.Name, Description: tx.Name,
		Currency: money.Currency, Amount: portfolio.CashAmount(*money),
	}
	// Do not split one cash movement between several instruments or require
	// the account to still own securities that generated historical income.
	if len(tx.Symbols) == 1 {
		row.Symbol = tx.Symbols[0]
		if name := positions[row.Symbol].Name; name != "" {
			row.Name = name
		} else {
			row.Name, _ = domain.SplitSymbol(row.Symbol)
		}
	}
	if row.Name == "" {
		row.Name = row.Label()
	}
	return row, true
}

func (v *CalendarView) selectMonth() {
	tab := v.tab()
	v.Month, v.Rows, v.Problem = tab.month, tab.months[tab.month], tab.problem
	v.Index = max(0, min(tab.index, len(v.Rows)-1))
	v.Detail, v.Total, v.Currency, v.Incomplete = false, nil, "", v.Problem != ""
	sum := new(big.Rat)
	for _, row := range v.Rows {
		if row.Kind == "OFFER" {
			continue
		}
		amount := portfolio.Rational(row.Amount)
		if amount == nil || row.Currency == "" {
			v.Incomplete = true
			continue
		}
		if v.Currency != "" && v.Currency != row.Currency {
			v.Currency = "MULTI"
			return
		}
		v.Currency = row.Currency
		sum.Add(sum, amount)
	}
	if v.Currency != "" {
		v.Total = portfolio.ExactDecimal(sum)
	}
}

func (v *CalendarView) InvalidateForecast() {
	v.plan = payoutTab{month: v.plan.month, problem: "Позиции изменились. Обновите календарь."}
	if !v.Actual {
		v.selectMonth()
	}
}

func (v *CalendarView) Fail(message string) {
	*v = CalendarView{
		Problem: message, Actual: v.Actual, returnTo: v.returnTo,
		instrument: v.instrument, returnDepth: v.returnDepth,
	}
}
