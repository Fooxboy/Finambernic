package domain

import "time"

// PayoutEvent is a corporate action, not an account credit. Date is a civil
// date at midnight MSK. For dividends this is the record date. Amount is the
// broker's value per security, never a position total. An offer is optional.
type PayoutEvent struct {
	Symbol     string
	Date       time.Time
	RecordDate time.Time // Coupon record date, zero when unavailable.
	Kind       string    // DIVIDEND, COUPON, AMORTIZATION or OFFER
	Amount     *Decimal
	Currency   string
}
