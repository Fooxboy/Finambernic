package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func calendarFixture() app.Model {
	month := time.Date(2026, 8, 1, 0, 0, 0, 0, chartMSK)
	day := func(n int) time.Time { return month.AddDate(0, 0, n-1) }
	dec := func(s string) *domain.Decimal { return new(domain.Decimal(s)) }
	return app.Model{
		Page: app.Calendar, Accounts: []app.AccountCard{{Alias: "Основной", Number: "КлФ-1234567"}},
		Calendar: app.CalendarView{
			Month: month, AsOf: day(2).Add(time.Hour * 14), Index: 1, Total: dec("4395.2"), Currency: "RUB",
			Rows: []app.PayoutRow{
				{Date: day(4), Kind: "COUPON", Name: "ОФЗ 26254", Symbol: "SU26254RMFS1@MISX",
					Quantity: dec("15"), Unit: dec("86.8"), Amount: dec("1302"), Currency: "RUB", RecordDate: day(3)},
				{Date: day(12), Kind: "DIVIDEND", Name: "Сбербанк", Symbol: "SBER@MISX",
					Quantity: dec("30"), Unit: dec("34.84"), Amount: dec("1045.2"), Currency: "RUB"},
				{Date: day(21), Kind: "AMORTIZATION", Name: "РЖД 001Р-01R", Symbol: "RU000A100000@MISX",
					Quantity: dec("10"), Unit: dec("200"), Amount: dec("2000"), Currency: "RUB"},
				{Date: day(21), Kind: "COUPON", Name: "РЖД 001Р-01R", Symbol: "RU000A100000@MISX",
					Quantity: dec("10"), Unit: dec("4.8"), Amount: dec("48"), Currency: "RUB"},
				{Date: day(31), Kind: "OFFER", Name: "Север 001Р-02", Symbol: "RU000A120000@MISX", Quantity: dec("25")},
			},
		},
	}
}

func TestCalendarScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := calendarFixture()
		view := &m.Calendar
		render := func(name string) { t.Helper(); tradeFrame(t, p, &m, "calendar-"+name) }
		render("forecast")
		// August starts on Saturday. Wednesday the 12th is in week three,
		// Monday the 31st in week six. The list focus must follow the grid.
		if p.img.RGBAAt(107, 276) != gold || p.img.RGBAAt(336, 179) != gold || Animating(&m) {
			t.Fatal("wrong day, list selection or animation")
		}
		view.Index = 4
		render("last")
		if p.img.RGBAAt(31, 375) != gold || p.img.RGBAAt(336, 103) != gold {
			t.Fatal("sixth week or second list page missing")
		}
		view.Detail = true
		render("offer")
		view.Index = 1
		render("dividend")
		view.Index = 0
		render("coupon")
		view.Rows[0].Amount, view.Rows[0].RecordDate = nil, view.Month
		render("closed")
		view.Rows[0].Name = strings.Repeat("Бумага", 1000)
		view.Rows[0].Symbol = strings.Repeat("X", 1000)
		view.Index = 99
		view.Currency, view.Total = "MULTI", nil
		render("mixed")
		view.Index, view.Detail, view.Actual = 0, false, true
		view.Rows = []app.PayoutRow{{
			Date: view.AsOf.Add(-time.Hour), Kind: "DIVIDEND", Name: "Сбербанк", Symbol: "SBER@MISX",
			Description: "Дивиденды по акциям Сбербанка", Amount: new(domain.Decimal("910")), Currency: "RUB",
		}}
		view.Total, view.Currency = view.Rows[0].Amount, "RUB"
		render("actual")
		view.Detail = true
		render("credit")
		view.Detail, view.Incomplete, view.Problem = false, true, "Часть данных недоступна"
		render("partial")
		view.Rows, view.Total = nil, nil
		render("partial-empty")
		partial := bytes.Clone(p.img.Pix)
		view.Problem, view.Incomplete = "", false
		render("empty")
		if bytes.Equal(partial, p.img.Pix) {
			t.Fatal("missing records look like a confirmed empty month")
		}
		view.AsOf, view.Problem = time.Time{}, "Финам не ответил."
		render("failed")
		view.Loading = true
		render("loading")
		loading := bytes.Clone(p.img.Pix)
		m.Spinner += 4
		if !Animating(&m) || bytes.Equal(loading, p.Draw(&m).Pix) {
			t.Fatal("loading progress not animated")
		}
		view.Loading, m.Help = false, true
		render("help")
	}
}
