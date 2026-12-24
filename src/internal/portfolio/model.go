// Package portfolio combines broker snapshots with instrument data for display.
package portfolio

import (
	"math/big"
	"slices"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type Instrument struct {
	Asset  domain.Asset
	Params domain.AssetParams
	Quote  domain.Quote
}

type Portfolio struct {
	Equity, UnrealizedProfit *domain.Decimal
	Cash                     []domain.Money
	Rows                     []Row
}

type Row struct {
	Position            domain.Position
	Asset               domain.Asset
	Params              domain.AssetParams
	Quote               domain.Quote
	Ticker, Venue, Name string
	Lots, Price         *domain.Decimal
	Currency            string
	FromQuote           bool
	// Value is an indicative signed market value in Currency. Neither
	// market prices nor position sums override the broker's equity or PnL.
	Value *domain.Decimal
}

// Build preserves all positions, including theoretical and zero-quantity
// entries, in broker order. Treat shared decimal and detail pointers as immutable.
func Build(account domain.Account, instruments map[string]Instrument) Portfolio {
	out := Portfolio{
		Equity: account.Equity, UnrealizedProfit: account.UnrealizedProfit,
		Cash: slices.Clone(account.Cash),
		Rows: make([]Row, len(account.Positions)),
	}
	for i, position := range account.Positions {
		out.Rows[i] = buildRow(account.ID, position, instruments[position.Symbol])
	}
	return out
}

func buildRow(accountID string, p domain.Position, data Instrument) Row {
	ticker, venue, _ := strings.Cut(p.Symbol, "@")
	row := Row{
		Position: p, Ticker: ticker, Venue: venue,
		Price: p.CurrentPrice, Currency: p.CurrentPriceCurrency,
	}
	if p.Symbol == "" {
		return row
	}
	a := data.Asset
	if a.Symbol == p.Symbol && (a.Ticker == "" || a.Ticker == ticker) &&
		(a.MIC == "" || venue == "" || a.MIC == venue) {
		row.Asset = a
		row.Name = a.Name
		if row.Venue == "" {
			row.Venue = a.MIC
		}
	}
	if accountID != "" && data.Params.AccountID == accountID && data.Params.Symbol == p.Symbol {
		row.Params = data.Params
	}
	if data.Quote.Symbol == p.Symbol {
		row.Quote = data.Quote
	}
	qty := rational(p.Quantity)
	if qty != nil {
		size := lotSize(row)
		if size != nil && size.Sign() > 0 {
			row.Lots = exactDecimal(new(big.Rat).Quo(qty, size))
		}
	}
	if !ordinaryPrice(row.Asset) || (row.Currency != "" && row.Currency != row.Asset.QuoteCurrency) {
		return row
	}
	row.Currency = row.Asset.QuoteCurrency
	if row.Quote.Last != nil {
		row.Price = row.Quote.Last
		row.FromQuote = true
	}
	if price := rational(row.Price); price != nil && price.Sign() >= 0 && qty != nil {
		row.Value = exactDecimal(new(big.Rat).Mul(qty, price))
	}
	return row
}

func lotSize(row Row) *big.Rat {
	if row.Params.TradeLotSize != 0 {
		return new(big.Rat).SetInt64(row.Params.TradeLotSize)
	}
	return rational(row.Asset.LotSize)
}

// A quote in points or percent of par cannot be valued as money per share.
func ordinaryPrice(a domain.Asset) bool {
	if a.Future != nil || a.Option != nil || a.Bond != nil || a.QuoteCurrency == "" {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(a.Type)) {
	case "EQUITIES", "FUNDS", "ETF", "STOCK", "SHARE", "EQUITY", "АКЦИЯ", "АКЦИИ":
		cost := rational(&a.PriceCost)
		if cost == nil {
			return false
		}
		// Finam supplies price_cost as a binary64, e.g. 1.0000000000000004
		// for a unit-priced fund. Allow two binary64 steps above 1 only
		// for this scale check. Never multiply a holding by that noise.
		delta := cost.Sub(cost, big.NewRat(1, 1))
		return delta.Abs(delta).Cmp(big.NewRat(1, 1<<51)) <= 0
	default:
		return false
	}
}
