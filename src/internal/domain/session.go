package domain

import "time"

// Session describes access without exposing the secret or access token.
type Session struct {
	AccountIDs  []string
	ReadOnly    bool
	ExpiresAt   time.Time
	Permissions []MarketPermission
}

type MarketPermission struct {
	MIC, Country, Continent string
	Worldwide               bool
	QuoteLevel              string
	DelayMinutes            int32
}
