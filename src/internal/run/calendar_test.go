package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type calendarTestSource struct {
	*testSource
	at               time.Time
	clockErr, txErr  error
	assets           map[string]domain.Asset
	fail             map[string]error
	lookups, actions []string
	bondFrom, bondTo time.Time
	txFrom, txTo     time.Time
	txID             string
	wait             chan operationsRequest
}

func calendarFixture(t *testing.T) (*calendarTestSource, *Feed, *app.Model) {
	t.Helper()
	s := &calendarTestSource{
		testSource: fixture("second", "A@M", "B@M"),
		at:         time.Date(2026, 12, 31, 21, 5, 0, 0, time.UTC),
		assets: map[string]domain.Asset{
			"A@M": {Symbol: "A@M", Name: "Акция", Type: "EQUITIES"},
			"B@M": {Symbol: "B@M", Name: "Облигация", Type: "BONDS"},
		},
		fail: make(map[string]error),
	}
	for i := range s.account.Positions {
		s.account.Positions[i].Quantity = new(domain.Decimal("2"))
	}
	f := Start(t.Context(), s, "second", once)
	t.Cleanup(f.Close)
	m := &app.Model{Page: app.Calendar, Account: 1}
	poll(f, m)
	f.items["A@M"] = portfolio.Instrument{Asset: s.assets["A@M"]}
	return s, f, m
}

func (s *calendarTestSource) Clock(context.Context) (time.Time, error) {
	return s.at, s.clockErr
}

func (s *calendarTestSource) GetAsset(_ context.Context, id, symbol string) (domain.Asset, error) {
	if id != s.account.ID {
		return domain.Asset{}, errors.New("wrong account")
	}
	s.lookups = append(s.lookups, symbol)
	return s.assets[symbol], nil
}

func (s *calendarTestSource) Transactions(_ context.Context, id string, from, to time.Time) ([]domain.Transaction, error) {
	s.txID, s.txFrom, s.txTo = id, from, to
	return []domain.Transaction{{
		ID: "credit", At: s.at.Add(-time.Minute), Category: "INCOME", Name: "Купон",
		Change: &domain.Money{Currency: "RUB", Units: 100},
	}}, s.txErr
}

func (s *calendarTestSource) FutureDividends(ctx context.Context, symbol string) ([]domain.PayoutEvent, error) {
	s.actions = append(s.actions, symbol)
	if s.wait != nil {
		if err := awaitOperations(ctx, s.wait, symbol, time.Time{}, time.Time{}); err != nil {
			return nil, err
		}
	}
	return []domain.PayoutEvent{{
		Symbol: symbol, Date: s.at.Add(-5 * time.Minute), Kind: "DIVIDEND",
		Currency: "RUB", Amount: new(domain.Decimal("12.34")),
	}}, s.fail[symbol]
}

func (s *calendarTestSource) FutureBondEvents(_ context.Context, symbol string, from, to time.Time) ([]domain.PayoutEvent, error) {
	s.actions = append(s.actions, symbol)
	s.bondFrom, s.bondTo = from, to
	return []domain.PayoutEvent{{
		Symbol: symbol, Date: from, Kind: "COUPON", Currency: "RUB", Amount: new(domain.Decimal("3")),
	}}, s.fail[symbol]
}

func TestCalendarMoscowIntervalsAndPositions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := calendarFixture(t)
		f.LoadCalendar(m)
		synctest.Wait()
		if !m.Calendar.Loading || !m.Calendar.AsOf.IsZero() {
			t.Fatal("worker applied calendar before Poll")
		}
		if !f.Poll(m, time.Now()) || m.Calendar.Loading || m.Calendar.Problem != "" || !m.Calendar.AsOf.Equal(s.at) {
			t.Fatal("failed to apply a completed calendar")
		}
		// 31 Dec 21:05 UTC is 1 Jan 00:05 MSK.
		today := s.at.Add(-5 * time.Minute).In(time.FixedZone("MSK", 3*3600))
		if !s.bondFrom.Equal(today) || !s.bondTo.Equal(today.AddDate(1, 0, -1)) ||
			s.txID != "second" || !s.txFrom.Equal(today.AddDate(0, -3, 0)) || !s.txTo.Equal(s.at) {
			t.Fatal("wrong account, civil day or month boundaries")
		}
		if !slices.Equal(s.lookups, []string{"B@M"}) || !slices.Equal(s.actions, []string{"A@M", "B@M"}) {
			t.Fatal("missed uncached holding or ignored cached metadata")
		}
		if len(m.Calendar.Rows) != 2 || m.Calendar.Rows[1].Name != "Облигация" ||
			m.Calendar.Total == nil || *m.Calendar.Total != "30.68" {
			t.Fatal("failed to value positions in units")
		}
		m.Handle(app.Toggle)
		if !m.Calendar.Actual || len(m.Calendar.Rows) != 1 || m.Calendar.Rows[0].Amount == nil || *m.Calendar.Rows[0].Amount != "100" {
			t.Fatal("missing received income")
		}
		m.Handle(app.Prev)
		poll(f, m)
		if len(s.actions) != 2 {
			t.Fatal("month navigation reloaded the forecast")
		}
		f.LoadCalendar(m)
		poll(f, m)
		if len(s.lookups) != 1 || len(s.actions) != 4 {
			t.Fatal("refresh must reuse asset descriptions but fetch fresh events")
		}
	})
}

func TestCalendarPartialAndLimitedReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := calendarFixture(t)
		s.fail["A@M"] = status.Error(codes.ResourceExhausted, "private")
		f.LoadCalendar(m)
		poll(f, m)
		if len(s.actions) != 1 || len(s.lookups) != 0 || !strings.Contains(m.Calendar.Problem, "лимит") ||
			strings.Contains(m.Calendar.Problem, "private") || len(m.Calendar.Rows) != 0 {
			t.Fatal("forecast continued after quota or leaked a partial response")
		}
		m.Handle(app.Toggle)
		if len(m.Calendar.Rows) != 1 || m.Calendar.Problem != "" {
			t.Fatal("failed forecast discarded credits")
		}
		s.fail["A@M"], s.txErr = errors.New("private action"), status.Error(codes.PermissionDenied, "private")
		f.LoadCalendar(m)
		poll(f, m)
		if len(m.Calendar.Rows) != 0 || !strings.Contains(m.Calendar.Problem, "доступ") || strings.Contains(m.Calendar.Problem, "private") {
			t.Fatal("failed transactions were accepted or private error exposed")
		}
		m.Handle(app.Toggle)
		if len(m.Calendar.Rows) != 1 || m.Calendar.Rows[0].Symbol != "B@M" || !m.Calendar.Incomplete {
			t.Fatal("failed holding discarded the independent bond event")
		}
	})
}

func TestCalendarExcludeInvalidOrUnsupportedHoldings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, _ := calendarFixture(t)
		var rows []portfolio.Row
		for _, item := range []struct{ symbol, qty, kind string }{
			{"A@M", "1", "EQUITIES"}, {"A@M", "1", "EQUITIES"}, {"A@B", "1", "FUND"},
			{"", "2", "ETF"}, {"B@M", "0", "BONDS"}, {"C@M", "-2", "STOCK"},
			{"D@M", "bad", "BONDS"}, {"E@M", "1", "OPTIONS"},
		} {
			rows = append(rows, portfolio.Row{
				Position: domain.Position{Symbol: item.symbol, Quantity: new(domain.Decimal(item.qty))},
				Asset:    domain.Asset{Symbol: item.symbol, Type: item.kind},
			})
		}
		r := f.readCalendar(t.Context(), s, rows)
		if len(r.events) != 1 || r.forecastProblem == "" || !slices.Equal(s.actions, []string{"A@B"}) {
			t.Fatal("scheduled unsupported, ambiguous, or non-positive positions")
		}
	})
}

func TestCalendarPositionChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := calendarFixture(t)
		feed := receive(t, s.accounts)
		send := func(qty string) {
			account := s.account
			account.Positions = slices.Clone(account.Positions)
			slices.Reverse(account.Positions)
			account.Positions[0].Quantity = new(domain.Decimal(qty))
			feed.in <- account
			poll(f, m)
		}
		f.LoadCalendar(m)
		poll(f, m)
		send("2.00")
		if len(m.Calendar.Rows) != 2 || m.Calendar.Problem != "" {
			t.Fatal("row order or equivalent quantity invalidated forecast")
		}
		send("4")
		if len(m.Calendar.Rows) != 0 || m.Calendar.Problem == "" {
			t.Fatal("position change left stale estimates")
		}
		s.wait = make(chan operationsRequest, 1)
		f.LoadCalendar(m)
		synctest.Wait()
		wait := receive(t, s.wait)
		send("5")
		wait.done <- nil
		poll(f, m)
		if m.Calendar.Loading || len(m.Calendar.Rows) != 0 || m.Calendar.Problem == "" {
			t.Fatal("late forecast overwrote a newer position")
		}
		m.Handle(app.Toggle)
		if len(m.Calendar.Rows) != 1 {
			t.Fatal("position change must preserve credits")
		}
	})
}

func TestCalendarCancellationAndTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := calendarFixture(t)
		s.wait = make(chan operationsRequest, 1)
		start := func() context.Context {
			f.LoadCalendar(m)
			synctest.Wait()
			return receive(t, s.wait).ctx
		}
		first := start()
		next := start()
		if first.Err() != context.Canceled {
			t.Fatal("refresh did not cancel old forecast")
		}
		time.Sleep(time.Minute)
		poll(f, m)
		if next.Err() != context.DeadlineExceeded || m.Calendar.Loading || m.Calendar.Problem == "" {
			t.Fatal("expired forecast treated as a successful read")
		}
		m.Handle(app.Toggle)
		if len(m.Calendar.Rows) != 1 {
			t.Fatal("forecast timeout lost completed credits")
		}
		exit := start()
		m.Page = app.Holdings
		poll(f, m)
		synctest.Wait()
		if exit.Err() != context.Canceled || f.calendar != nil {
			t.Fatal("leaving calendar did not stop pending requests")
		}
		m.Page = app.Calendar
		closeFeed := start()
		f.Close()
		synctest.Wait()
		if closeFeed.Err() != context.Canceled || len(f.slots) != 0 || f.Poll(m, time.Now()) {
			t.Fatal("feed close retained a worker or applied a stale reply")
		}
	})
}

func TestCalendarClockAndAccountChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := calendarFixture(t)
		s.clockErr = errors.New("private time failure")
		f.LoadCalendar(m)
		poll(f, m)
		if m.Calendar.Loading || m.Calendar.Problem == "" || strings.Contains(m.Calendar.Problem, "private") ||
			len(s.actions) != 0 || s.txID != "" {
			t.Fatal("missing broker time should prevent all reads")
		}
		s.clockErr = nil
		f.LoadCalendar(m)
		synctest.Wait()
		m.Account = 0
		poll(f, m)
		if f.calendar != nil || len(m.Calendar.Rows) > 0 || !m.Calendar.AsOf.IsZero() {
			t.Fatal("old rows reached another account")
		}
	})
}
