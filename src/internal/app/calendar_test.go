package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func payoutHolding(symbol, qty string) portfolio.Row {
	return portfolio.Row{
		Position: domain.Position{Symbol: symbol, Quantity: new(domain.Decimal(qty))},
		Name:     "Бумага", Lots: new(domain.Decimal("2")),
	}
}

func payout(at time.Time, symbol, kind, value string) domain.PayoutEvent {
	return domain.PayoutEvent{Date: at, Symbol: symbol, Kind: kind, Currency: "RUB", Amount: new(domain.Decimal(value))}
}

func TestCalendarAmountsAndDates(t *testing.T) {
	// Already January 1st in Moscow. Include today's record date, not just
	// events after the time of day returned by Clock.
	now := time.Date(2026, 12, 31, 21, 1, 0, 0, time.UTC)
	today := time.Date(2027, 1, 1, 0, 0, 0, 0, payoutZone)
	late := today.AddDate(0, 0, 20)
	positions := []portfolio.Row{payoutHolding("A", "20"), payoutHolding("B", "3"), payoutHolding("S", "-1")}
	events := []domain.PayoutEvent{
		payout(late, "B", "COUPON", "8.12345678901"),
		payout(late, "B", "AMORTIZATION", "100"),
		payout(late, "B", "OFFER", "9999"),
		payout(today, "A", "DIVIDEND", "4.92"),
		payout(today, "S", "DIVIDEND", "25"),
		payout(today, "OTHER", "COUPON", "25"),
		payout(today.AddDate(0, 0, -1), "A", "DIVIDEND", "11"),
		payout(today.AddDate(1, 0, 0), "A", "DIVIDEND", "22"),
	}
	var v CalendarView
	v.Apply(now, positions, events, nil, "", "")
	if v.Incomplete || v.Currency != "RUB" || v.Total == nil || *v.Total != "422.77037036703" {
		t.Fatal("total must use exact per-security amounts, excluding offers and short positions")
	}
	if len(v.Rows) != 4 || !v.Month.Equal(today) || v.Rows[0].Label() != "Дивиденды" ||
		*v.Rows[0].Amount != "98.4" || v.Rows[3].Amount != nil || len(v.plan.months) != 1 {
		t.Fatal("wrong month, ordering or position quantity")
	}
	events[0].RecordDate = today.AddDate(0, 0, -1)
	events[1].Amount = nil
	v.Apply(now, positions, events, nil, "", "")
	if !v.Incomplete || v.Total == nil || *v.Total != "98.4" || v.Rows[1].Amount != nil || v.Rows[1].Unit == nil {
		t.Fatal("a closed record date or unknown amount must not promise a payment")
	}
	events[0].RecordDate, events[0].Currency = today, "USD"
	v.Apply(now, positions, events, nil, "", "")
	if v.Total != nil || v.Currency != "MULTI" {
		t.Fatal("different currencies combined")
	}
}

func TestCalendarPostedIncome(t *testing.T) {
	month := time.Date(2027, 1, 1, 0, 0, 0, 0, payoutZone)
	now := month.Add(time.Hour)
	credit := domain.Transaction{
		At: month.UTC(), Name: "ДИВИДЕНДЫ", Symbols: []string{"OLD@MISX"}, Category: "INCOME",
		Change: &domain.Money{Currency: "RUB", Units: 100}, Original: &domain.Money{Currency: "USD", Units: 1},
	}
	funds := credit
	funds.At, funds.Name = month.Add(time.Minute), "Вознаграждение"
	funds.Symbols, funds.Original = []string{"A", "B"}, &domain.Money{Currency: "USD", Nanos: 550_000_000}
	deposit, reversal, past, older, pending := credit, credit, credit, credit, credit
	deposit.Category, reversal.Original = "DEPOSIT", &domain.Money{Currency: "USD", Units: -25}
	past.At, past.Name = month.AddDate(0, -3, 0), "Купонная выплата"
	older.At, pending.At = past.At.Add(-time.Nanosecond), now
	var v CalendarView
	v.Actual = true
	v.Apply(now, nil, nil, []domain.Transaction{funds, deposit, credit, reversal, past, older, pending}, "Нет прогноза", "")
	if v.Problem != "" || v.Incomplete || len(v.Rows) != 2 || *v.Total != "1.55" || v.Currency != "USD" {
		t.Fatal("expected credits only, in the original currency")
	}
	if v.Rows[0].Name != "OLD" || v.Rows[0].Kind != "DIVIDEND" || v.Rows[1].Symbol != "" || v.Rows[1].Kind != "INCOME" {
		t.Fatal("credit assigned to the wrong symbol or kind")
	}
	v.moveMonth(Left)
	if !v.Month.Equal(past.At) || len(v.Rows) != 1 || v.Rows[0].Kind != "COUPON" {
		t.Fatal("incorrect MSK history boundary")
	}
	v.moveMonth(Prev)
	if !v.Month.Equal(past.At) {
		t.Fatal("navigated before the loaded interval")
	}
}

func TestCalendarNavigationAndInvalidation(t *testing.T) {
	m := Model{Page: Holdings, ViewOnly: true}
	press(t, &m, Help, None, Holdings)
	press(t, &m, Next, FetchCalendar, Calendar)
	press(t, &m, ActionY, None, Calendar)
	press(t, &m, Accept, None, Calendar)
	v := &m.Calendar
	if !v.Loading || v.Detail || m.Menu.Open {
		t.Fatal("calendar shortcut leaked to another screen")
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, payoutZone)
	at := start.AddDate(0, 0, 30)
	events := []domain.PayoutEvent{
		payout(start.AddDate(0, 1, 0), "AAA", "DIVIDEND", "1.2"),
		payout(start.AddDate(0, 1, 1), "AAA", "DIVIDEND", "1.8"),
		payout(start.AddDate(1, 0, -1), "AAA", "DIVIDEND", "2"),
	}
	v.Apply(at, []portfolio.Row{payoutHolding("AAA", "10")}, events, nil, "", "Нет истории")
	if v.Month.Month() != time.January || v.Month.Year() != 2027 {
		t.Fatal("did not open on nearest available month")
	}
	press(t, &m, Accept, None, Calendar)
	press(t, &m, Down, None, Calendar)
	press(t, &m, ActionY, None, Calendar)
	if v.Index != 1 || !v.Detail || m.Ticket.Active() {
		t.Fatal("details should change selection without trading")
	}
	press(t, &m, Back, None, Calendar)
	press(t, &m, Toggle, None, Calendar)
	if !v.Actual || v.Problem != "Нет истории" || len(v.Rows) != 0 || v.Total != nil {
		t.Fatal("forecast data leaked into posted transactions")
	}
	press(t, &m, Toggle, None, Calendar)
	if v.Index != 1 || !v.Month.Equal(events[0].Date) {
		t.Fatal("lost selected forecast event")
	}
	press(t, &m, Next, None, Calendar)
	if len(v.Rows) != 0 || v.Total != nil || v.Month.Month() != time.February {
		t.Fatal("month key should include empty months")
	}
	press(t, &m, Right, None, Calendar)
	press(t, &m, Next, None, Calendar)
	if len(v.Rows) != 1 || v.Month.Month() != time.November {
		t.Fatal("did not jump to the last available month")
	}
	press(t, &m, Accept, None, Calendar)
	v.InvalidateForecast()
	if v.Detail || v.Rows != nil || v.Total != nil || v.Problem == "" {
		t.Fatal("changed holdings left a stale estimate on screen")
	}
	press(t, &m, ActionY, FetchCalendar, Calendar)
	v.Fail("Ошибка")
	press(t, &m, Refresh, FetchCalendar, Calendar)
	press(t, &m, Back, None, Holdings)
	if v.Loading || !v.AsOf.IsZero() {
		t.Fatal("calendar retained after exit")
	}
}

func TestCalendarBackAndMenu(t *testing.T) {
	m := Model{Page: Instrument, Depth: Depth{Active: true}}
	m.Portfolio.Rows = []portfolio.Row{payoutHolding("A", "7")}
	press(t, &m, Help, None, Instrument)
	press(t, &m, Next, FetchCalendar, Calendar)
	press(t, &m, Help, None, Calendar)
	press(t, &m, Toggle, None, Calendar)
	if !m.Help || m.Calendar.Actual {
		t.Fatal("menu shortcut changed the selected tab")
	}
	press(t, &m, Back, None, Calendar)
	press(t, &m, Back, None, Instrument)
	if !m.Depth.Active {
		t.Fatal("expected to return to the book")
	}
	m.openCalendar()
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{payoutHolding("B", "4")}})
	press(t, &m, Back, None, Holdings)
	if m.Depth.Active {
		t.Fatal("reopened another instrument's book")
	}
	press(t, &m, Prev, None, Cash)
	press(t, &m, Accept, FetchCalendar, Calendar)
	press(t, &m, Back, None, Cash)
	press(t, &m, Toggle, FetchOperations, Operations)
	m.openCalendar()
	press(t, &m, Back, FetchOperations, Operations)
	m.Clear()
	if m.Calendar.Loading || m.Ops.Loading {
		t.Fatal("account data survived reset")
	}
}
