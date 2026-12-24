package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type testOrderSource struct {
	permission error
	wait       chan struct{}
	account    domain.Account
	asset      domain.Asset
	params     domain.AssetParams
	quote      domain.Quote
}

func (s *testOrderSource) CheckTradeAccess(ctx context.Context, id string) error {
	if s.wait != nil {
		<-ctx.Done()
		close(s.wait)
		return ctx.Err()
	}
	return s.permission
}
func (s *testOrderSource) GetAccount(context.Context, string) (domain.Account, error) {
	return s.account, nil
}
func (s *testOrderSource) GetAsset(context.Context, string, string) (domain.Asset, error) {
	return s.asset, nil
}
func (s *testOrderSource) GetAssetParams(context.Context, string, string) (domain.AssetParams, error) {
	return s.params, nil
}
func (s *testOrderSource) LastQuote(context.Context, string) (domain.Quote, error) {
	return s.quote, nil
}

func sampleOrderSource() testOrderSource {
	const symbol = "S@X"
	return testOrderSource{
		account: domain.Account{ID: "first", Positions: []domain.Position{{Symbol: symbol, Quantity: new(domain.Decimal("100"))}}, Cash: []domain.Money{{Currency: "USD", Units: 30}, {Currency: "RUB", Units: 1100}}},
		asset:   domain.Asset{Symbol: symbol, Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1", MinStep: 1, Decimals: 2},
		params:  domain.AssetParams{Symbol: symbol, AccountID: "first", IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}, TradeLotSize: 10},
		quote:   domain.Quote{Symbol: symbol, Ask: new(domain.Decimal("22.15")), Bid: new(domain.Decimal("22.10"))},
	}
}

func (s *testOrderSource) portfolio() portfolio.Portfolio {
	return portfolio.Build(s.account, map[string]portfolio.Instrument{
		s.asset.Symbol: {Asset: s.asset, Params: s.params, Quote: s.quote},
	})
}

func TestOrderSnapshot(t *testing.T) {
	s := sampleOrderSource()
	read := func(s testOrderSource) orderSnapshot { return readOrderData(t.Context(), &s, "first", "S@X", false) }
	ok := read(s)
	if ok.message != "" || ok.funds.Cash == nil || *ok.funds.Cash != "1100" || ok.row.Params.AccountID != "first" || *ok.row.Lots != "10" {
		t.Fatal("wrong currency, account or instrument")
	}
	for _, tc := range []struct {
		change func(*testOrderSource)
		reason string
	}{
		{func(s *testOrderSource) { s.permission = finam.ErrTradingDenied }, "только просмотр"},
		{func(s *testOrderSource) { s.permission = finam.ErrAccountDenied }, "счёт недоступен"},
		{func(s *testOrderSource) { s.permission = errors.New("private") }, "проверить права"},
		{func(s *testOrderSource) { s.account.ID = "second" }, "данные счёта"},
		{func(s *testOrderSource) { s.params.AccountID = "second" }, "параметры"},
		{func(s *testOrderSource) { s.asset.Symbol = "other" }, "параметры"},
		{func(s *testOrderSource) { s.quote.Symbol = "other" }, "котировку"},
		{func(s *testOrderSource) { s.account.Positions = nil }, "позиции нет"},
	} {
		changed := s
		tc.change(&changed)
		r := read(changed)
		if !strings.Contains(r.message, tc.reason) || strings.Contains(r.message, "private") || r.row.Position.Symbol != "" {
			t.Fatal("missing or unsafe warning", tc.reason)
		}
	}
}

func TestOrderLoadCancel(t *testing.T) {
	term := testDevice(t)
	s := sampleOrderSource()
	m := &term.model
	m.Page = app.Instrument
	m.Portfolio = s.portfolio()
	if m.Handle(app.ActionY) != app.FetchOrder {
		t.Fatal("sell not requested")
	}
	s.wait = make(chan struct{})
	term.startOrder(&s, "first")
	term.frame([]app.Key{app.Back})
	select {
	case <-s.wait:
	case <-time.After(time.Second):
		t.Fatal("request not cancelled")
	}
	if term.pending.result != nil || m.Ticket.Active() {
		t.Fatal("cancelled draft survived")
	}
	s.wait = nil
	m.Handle(app.Toggle)
	term.startOrder(&s, "first")
	deadline := time.Now().Add(2 * time.Second)
	for m.Ticket.Loading() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		term.frame(nil)
	}
	if m.Ticket.Stage != app.EditOrder || m.Ticket.Draft.LimitPrice != "22.15" {
		t.Fatal("late cancellation affected the next draft")
	}
}
