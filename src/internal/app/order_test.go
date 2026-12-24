package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func ticketModel() Model {
	const sym = "ABC@MISX"
	row := portfolio.Row{
		Position: domain.Position{Symbol: sym, Quantity: new(domain.Decimal("40"))},
		Quote:    domain.Quote{Symbol: sym, Timestamp: time.Unix(400, 0), Bid: new(domain.Decimal("42.15")), Ask: new(domain.Decimal("42.20"))},
		Asset:    domain.Asset{Symbol: sym, Type: "EQUITIES", PriceCost: "1", QuoteCurrency: "RUB", Decimals: 2, MinStep: 5},
		Params:   domain.AssetParams{Symbol: sym, AccountID: "one", IsTradable: new(true), TradeLotSize: 10},
	}
	return Model{Page: Instrument, Period: 1, Portfolio: portfolio.Portfolio{Rows: []portfolio.Row{row}}}
}

func TestDraftFlow(t *testing.T) {
	m := ticketModel()
	f := &m.Ticket
	row := m.Portfolio.Rows[0]
	press(t, &m, Toggle, FetchOrder, Instrument)
	press(t, &m, Toggle, None, Instrument)
	if !f.Loading() || f.Draft.Side != order.Buy {
		t.Fatal("not loading buy")
	}
	f.SetSnapshot(row, new(domain.Decimal("500")), time.Unix(401, 0))
	if f.Stage != EditOrder || f.Draft.Lots != 1 || f.Warning() != "" {
		t.Fatal("invalid default ticket")
	}
	press(t, &m, Right, None, Instrument)
	if f.Warning() == "" {
		t.Fatal("missing cash warning")
	}
	press(t, &m, Down, None, Instrument)
	press(t, &m, Right, None, Instrument)
	if f.Draft.LimitPrice != "42.25" || f.Draft.Lots != 2 {
		t.Fatal("wrong step or quantity")
	}
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	if f.Stage != EditDigits || f.Message == "" || f.Draft.LimitPrice != "42.25" {
		t.Fatal("off-grid input accepted")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Next, None, Instrument)
	if f.Draft.Kind != order.Market || f.Draft.LimitPrice != "" || f.CheckPrice {
		t.Fatal("limit leaked into market")
	}
	row.Quote.Timestamp = time.Unix(404, 0)
	row.Quote.Ask = new(domain.Decimal("42.50"))
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{row}})
	if e, err := f.Preview(); err != nil || e.Total != "850" {
		t.Fatal("missing quote change")
	}
	press(t, &m, Prev, None, Instrument)
	if f.Draft.LimitPrice != "42.25" {
		t.Fatal("user's limit overwritten by live data")
	}
	original := f.Draft
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(row, new(domain.Decimal("1000")), time.Unix(405, 0))
	if f.Stage != ReviewOrder || f.Draft != original {
		t.Fatal("invalid review")
	}
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, Right, None, Instrument)
	row.Quote.Timestamp = time.Unix(410, 0)
	row.Quote.Ask = new(domain.Decimal("43"))
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{row}})
	if *f.Row.Quote.Ask != "42.50" || f.Draft != original {
		t.Fatal("review changed")
	}
	press(t, &m, Back, None, Instrument)
	if f.Stage != EditOrder || f.Draft != original {
		t.Fatal("draft lost after review")
	}
	press(t, &m, Back, None, Instrument)
	if f.Active() || m.Period != 1 {
		t.Fatal("did not return to same chart")
	}
}

func TestDraftAccountAndInstrument(t *testing.T) {
	m := ticketModel()
	row := m.Portfolio.Rows[0]
	press(t, &m, ActionY, FetchOrder, Instrument)
	f := &m.Ticket
	f.SetSnapshot(row, nil, time.Now())
	if f.Draft.Side != order.Sell || f.Draft.LimitPrice != "42.15" {
		t.Fatal("sell must use bid")
	}
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	if f.Draft.Lots != 2 {
		t.Fatal("quantity not applied")
	}
	press(t, &m, Help, None, Instrument)
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, Back, None, Instrument)
	if f.Stage != EditOrder {
		t.Fatal("help leaked input")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	row.Params.AccountID = "two"
	f.SetSnapshot(row, nil, time.Now())
	if f.Stage != OrderBlocked || f.Message == "" {
		t.Fatal("account changed while reviewing")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	m.SetPortfolio(samplePortfolio("XYZ@MISX"))
	if m.Page != Holdings || f.Active() {
		t.Fatal("draft survived missing position")
	}
}

func TestDraftCancellationAndChangedLot(t *testing.T) {
	m := ticketModel()
	row := m.Portfolio.Rows[0]
	press(t, &m, Toggle, FetchOrder, Instrument)
	f := &m.Ticket
	f.SetSnapshot(row, nil, time.Now())
	press(t, &m, Toggle, FetchOrder, Instrument)
	press(t, &m, Back, None, Instrument)
	f.SetSnapshot(row, nil, time.Now())
	if f.Stage != EditOrder {
		t.Fatal("late review")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	row.Params.TradeLotSize = 100
	f.SetSnapshot(row, nil, time.Now())
	if f.Stage != OrderBlocked {
		t.Fatal("lot silently changed")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, ActionY, FetchOrder, Instrument)
	press(t, &m, Back, None, Instrument)
	if f.Active() {
		t.Fatal("loading not canceled")
	}
}
