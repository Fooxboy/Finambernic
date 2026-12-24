package domain

import "time"

// Transaction preserves a broker operation. Change is the signed RUB amount
// when available. TransferQty is in securities and carries no valuation.
type Transaction struct {
	ID, Category string
	At           time.Time
	Change       *Money
	TransferQty  *Decimal
}

// Trade is an execution. Quantity is unsigned and measured in units, not lots.
// Side is BUY or SELL. The commission may use a different currency from Price.
type Trade struct {
	ID, Symbol, Side string
	At               time.Time
	Quantity, Price  *Decimal
	Currency         string
	Commission       *Money
}
