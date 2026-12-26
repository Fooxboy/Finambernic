package run

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type calendarSource interface {
	Clock(context.Context) (time.Time, error)
	Transactions(context.Context, string, time.Time, time.Time) ([]domain.Transaction, error)
	GetAsset(context.Context, string, string) (domain.Asset, error)
	FutureDividends(context.Context, string) ([]domain.PayoutEvent, error)
	FutureBondEvents(context.Context, string, time.Time, time.Time) ([]domain.PayoutEvent, error)
}

type calendarLoad struct {
	account int
	cancel  context.CancelFunc
	reply   <-chan calendarResult
	stale   bool
}

type calendarResult struct {
	at, from                                time.Time
	rows                                    []portfolio.Row
	events                                  []domain.PayoutEvent
	tx                                      []domain.Transaction
	forecastProblem, actualProblem, failure string
}

// Each visit or explicit refresh owns a single request. Paging through the
// months uses the same snapshot and does not issue more broker requests.
func (f *Feed) LoadCalendar(m *app.Model) {
	if f == nil {
		m.Calendar.Fail("Счёт недоступен.")
		return
	}
	if f.calendar != nil {
		f.calendar.cancel()
		f.calendar = nil
	}
	if m.Page != app.Calendar {
		return
	}
	src, ok := f.src.(calendarSource)
	if !ok || f.ctx.Err() != nil || f.account.ID != f.id || f.id == "" {
		m.Calendar.Fail("Календарь недоступен.")
		return
	}
	// Build copies the positions and cached assets on the render thread.
	// Shared decimal pointers are immutable. Never read f.items from a worker.
	rows := portfolio.Build(f.account, f.items).Rows
	ctx, cancel := context.WithTimeout(f.ctx, 45*time.Second)
	reply := make(chan calendarResult, 1)
	f.calendar = &calendarLoad{account: m.Account, cancel: cancel, reply: reply}
	m.Calendar.Loading = true
	go func() {
		defer cancel()
		reply <- f.readCalendar(ctx, src, rows)
	}()
}

func (f *Feed) pollCalendar(m *app.Model) bool {
	load := f.calendar
	if load == nil {
		return false
	}
	if m.Page != app.Calendar || m.Account != load.account || !m.Calendar.Loading {
		load.cancel()
		f.calendar = nil
		return false
	}
	select {
	case r := <-load.reply:
		f.calendar = nil
		if r.failure != "" {
			m.Calendar.Fail(r.failure)
			return true
		}
		if r.actualProblem == "" {
			history := operationsResult{from: r.from, to: r.at, tx: r.tx}
			history.checkCoverage(f.account)
			r.actualProblem = history.txProblem
		}
		if m.AccountOffline && r.forecastProblem == "" {
			r.forecastProblem = "Нет связи со счётом. Проверьте позиции."
		}
		// Metadata acquired for off-screen positions can be reused by the
		// next calendar read. Do not overwrite any live quotes or permissions.
		if !load.stale && f.items != nil {
			for _, row := range r.rows {
				symbol := row.Position.Symbol
				item := f.items[symbol]
				if symbol != "" && row.Asset.Symbol == symbol && item.Asset.Symbol == "" {
					item.Asset = row.Asset
					f.items[symbol] = item
				}
			}
		}
		m.Calendar.Apply(r.at, r.rows, r.events, r.tx, r.forecastProblem, r.actualProblem)
		if load.stale {
			m.Calendar.InvalidateForecast()
		}
		return true
	default:
		return false
	}
}

// An execution may change quantities during or after the read. Keep posted
// credits but invalidate the projections, without polling again on every tick.
func (f *Feed) checkCalendarPositions(m *app.Model, next []domain.Position) {
	if m.Page != app.Calendar || f.calendar == nil && m.Calendar.AsOf.IsZero() {
		return
	}
	// Most account updates only move prices. Avoid allocations on that path.
	if slices.EqualFunc(f.account.Positions, next, func(a, b domain.Position) bool {
		return a.Symbol == b.Symbol && (a.Quantity == b.Quantity ||
			a.Quantity != nil && b.Quantity != nil && *a.Quantity == *b.Quantity)
	}) {
		return
	}
	// Counts preserve duplicate listings. Use exact quantities so e.g. 1.0 and
	// 1.00 or a different row order do not trigger spurious warnings.
	type holding struct{ symbol, units string }
	quantities := func(positions []domain.Position) map[holding]int {
		out := make(map[holding]int, len(positions))
		for _, pos := range positions {
			var units string
			if q := portfolio.Rational(pos.Quantity); q != nil {
				units = q.RatString()
			}
			out[holding{pos.Symbol, units}]++
		}
		return out
	}
	if maps.Equal(quantities(f.account.Positions), quantities(next)) {
		return
	}
	if f.calendar != nil {
		f.calendar.stale = true
	} else {
		m.Calendar.InvalidateForecast()
	}
}

func (f *Feed) readCalendar(ctx context.Context, src calendarSource, rows []portfolio.Row) calendarResult {
	r := calendarResult{rows: rows}
	var clockErr error
	f.batch(ctx, 1, func(int) { r.at, clockErr = src.Clock(ctx) })
	if clockErr != nil || r.at.IsZero() || ctx.Err() != nil {
		r.failure = "Не удалось получить время Финама."
		return r
	}
	r.at = r.at.In(time.FixedZone("MSK", 3*3600))
	today := time.Date(r.at.Year(), r.at.Month(), r.at.Day(), 0, 0, 0, 0, r.at.Location())
	month := today.AddDate(0, 0, 1-today.Day())
	r.from = month.AddDate(0, -3, 0)
	last := month.AddDate(1, 0, -1)

	// Two independent lanes. A timeout waiting for a slot must not be
	// reported as an empty period or discard another lane's finished work.
	r.forecastProblem, r.actualProblem = "Прогноз · таймаут", "Зачисления · таймаут"
	f.batch(ctx, 2, func(i int) {
		if i == 0 {
			tx, err := src.Transactions(ctx, f.id, r.from, r.at)
			if err != nil {
				r.actualProblem = operationsProblem("Зачисления", err)
				return
			}
			r.tx, r.actualProblem = tx, ""
			return
		}
		r.events, r.forecastProblem = f.readForecast(ctx, src, rows, today, last)
	})
	return r
}

// Keep corporate action requests sequential so that a rate-limit response
// stops the rest of this batch immediately, including uncached asset lookups.
func (f *Feed) readForecast(ctx context.Context, src calendarSource, rows []portfolio.Row, today, last time.Time) ([]domain.PayoutEvent, string) {
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.Position.Symbol]++
	}
	var events []domain.PayoutEvent
	var problem string
	const partial = "Прогноз неполный"
	for i := range rows {
		if ctx.Err() != nil {
			return events, operationsProblem(partial, ctx.Err())
		}
		row := &rows[i]
		symbol := row.Position.Symbol
		qty := portfolio.Rational(row.Position.Quantity)
		if qty != nil && qty.Sign() <= 0 {
			continue
		}
		if qty == nil || symbol == "" || counts[symbol] != 1 {
			problem = partial
			continue
		}
		batch, err := f.readPayouts(ctx, src, row, today, last)
		if err != nil {
			problem = operationsProblem(partial, err)
			if status.Code(err) == codes.ResourceExhausted || status.Code(err) == codes.Unauthenticated {
				break
			}
			continue
		}
		for _, event := range batch {
			if event.Symbol != symbol || event.Date.IsZero() {
				problem = partial
				continue
			}
			if !event.Date.Before(today) && !event.Date.After(last) {
				events = append(events, event)
			}
		}
	}
	return events, problem
}

func (f *Feed) readPayouts(ctx context.Context, src calendarSource, row *portfolio.Row, today, last time.Time) ([]domain.PayoutEvent, error) {
	symbol := row.Position.Symbol
	if row.Asset.Symbol != symbol {
		a, err := src.GetAsset(ctx, f.id, symbol)
		if err != nil {
			return nil, err
		}
		if a.Symbol != symbol {
			return nil, errUnexpectedSnapshot
		}
		row.Asset, row.Name = a, a.Name
	}
	a := row.Asset
	if a.Future != nil || a.Option != nil {
		return nil, nil
	}
	kind := strings.ToUpper(strings.TrimSpace(a.Type))
	if a.Bond != nil || kind == "BONDS" || kind == "BOND" {
		return src.FutureBondEvents(ctx, symbol, today, last)
	}
	switch kind {
	case "EQUITIES", "EQUITY", "STOCK", "SHARE", "АКЦИЯ", "АКЦИИ", "FUNDS", "FUND", "ETF":
		return src.FutureDividends(ctx, symbol)
	case "":
		return nil, errUnexpectedSnapshot
	}
	return nil, nil
}
