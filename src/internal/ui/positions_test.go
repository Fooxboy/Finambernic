package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func TestBondQuoteLabels(t *testing.T) {
	bond := portfolio.Row{
		Asset: domain.Asset{Type: "BONDS", ISIN: "XXDEMO000001"},
		Name:  "Демо 001Р-01", Ticker: "DEMO1", Venue: "MISX", Currency: "RUB",
	}
	title, detail := cardLabels(bond)
	if title != bond.Name || detail != "XXDEMO000001 · MISX" || positionName(bond) != title {
		t.Fatal("expected issuer and full ISIN on the card")
	}
	unit := priceUnit(bond, bond.Currency)
	if unit != "%" || price(new(domain.Decimal("98.79")), unit) != "98,79 %" || price(nil, unit) != "—" {
		t.Fatal("MOEX bond quote unit must be percent of par, with no unit on missing prices")
	}
	bond.Asset.Type = ""
	bond.Asset.Bond = &domain.BondDetails{}
	bond.Asset.ISIN = ""
	bond.Name = ""
	bond.Venue = "OTHER"
	if title, code := cardLabels(bond); title != "Облигация" || code != "DEMO1 · OTHER" || priceUnit(bond, "USD") != "" {
		t.Fatal("missing or ambiguous information must not be invented")
	}
	stock := portfolio.Row{Ticker: "DEMO", Name: "Демо", Venue: "MISX", Asset: domain.Asset{Type: "EQUITIES"}}
	if title, code := cardLabels(stock); title != "DEMO · MISX" || code != "Демо" || priceUnit(stock, "RUB") != "RUB" || positionName(stock) != "DEMO" {
		t.Fatal("stock labels changed")
	}
	pending := portfolio.Row{Ticker: "XXDEMO000001", Venue: "MISX"}
	if _, detail := cardLabels(pending); detail != "XXDEMO000001 · MISX" || priceUnit(pending, "RUB") != "" {
		t.Fatal("an unresolved ISIN must be readable while its quote unit is unknown")
	}
}

func TestOpenPositionResultLabels(t *testing.T) {
	p, err := New(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		value *domain.Decimal
		label string
	}{
		{new(domain.Decimal("-2.34")), "Убыток"},
		{new(domain.Decimal("2.34")), "Прибыль"},
		{new(domain.Decimal("-0.001")), "Итог"},
		{nil, "Итог"},
	} {
		name := openResult(tt.value)
		if name != tt.label+" по открытым позициям" || p.width(16, name) > 278 {
			t.Fatalf("wrong or oversized label %q", name)
		}
	}
}

func TestBondScreens(t *testing.T) {
	r, err := New(true)
	if err != nil {
		t.Fatal(err)
	}
	m := app.Model{Page: app.Holdings, Updated: time.Date(2026, 1, 1, 13, 30, 0, 0, time.UTC), History: make(map[app.Series]app.History)}
	m.Portfolio.Equity = new(domain.Decimal("104028.36"))
	m.Portfolio.UnrealizedProfit = new(domain.Decimal("518.73"))
	for i, code := range []string{"XXDEMO000001", "XXDEMO000002", "XXDEMO000003", "XXDEMO000004"} {
		name := []string{"Демо 001Р-01", "Облигация с длинным названием БО-24", "ОФЗ 00000", ""}[i]
		row := portfolio.Row{
			Name: name, Ticker: code, Venue: "MISX", Currency: "RUB",
			Asset: domain.Asset{Type: "BONDS", ISIN: code}, Price: new(domain.Decimal("98.79")), Lots: new(domain.Decimal("3")),
			Position: domain.Position{
				Symbol: code + "@MISX", AveragePrice: new(domain.Decimal("100")), AveragePriceCurrency: "RUB",
				DailyPnL: new(domain.Decimal("3.4")), UnrealizedPnL: new(domain.Decimal("-36.3")),
			},
		}
		s, size := r.rowName(row)
		if r.width(size, s) > 140 || (i == 1 && !strings.HasSuffix(s, "БО-24")) || (i == 3 && s != code) {
			t.Errorf("issue not identifiable in the list: %q", s)
		}
		m.Portfolio.Rows = append(m.Portfolio.Rows, row)
		var bars []domain.Candle
		for j, v := range []domain.Decimal{"97.3", "97.51", "98", "97.9", "98.1", "98.2", "98.5", "98.3", "98.45", "98.73", "98.79"} {
			bars = append(bars, domain.Candle{Timestamp: m.Updated.Add(time.Duration(j-10) * 5 * time.Minute), Open: &v, Low: &v, High: &v, Close: &v})
		}
		m.History[app.Series{Symbol: row.Position.Symbol, Period: "M5"}] = app.History{Bars: bars}
	}
	for _, view := range []string{"bonds", "bond-card"} {
		im := r.Draw(&m)
		if dir := os.Getenv("FINAMBERNIC_TEST_FRAMES"); dir != "" {
			f, err := os.Create(filepath.Join(dir, view+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, im); err != nil {
				f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		m.Handle(app.Accept)
	}
}
