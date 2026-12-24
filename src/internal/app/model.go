// Package app owns navigation and the currently visible portfolio.
package app

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type Key int

const (
	Up Key = iota + 1
	Down
	Left
	Right
	Accept
	Back
	Toggle
	Prev
	Next
	Refresh
	Help
	Close
)

type Page int

const (
	Welcome Page = iota
	Accounts
	Holdings
	Instrument
	Cash
	EnterKey
	PairPhone
)

type Effect int

const (
	None Effect = iota
	Login
	ConfirmSession
	UpdateAccounts
	Logout
	OpenAccount
	LeaveAccount
	Quit
	StartPairing
	ApprovePairing
)

const PageSize = 4

var Periods = [...]string{"M5", "H1", "D"}

type Series struct{ Symbol, Period string }
type History struct {
	Bars   []domain.Candle
	Failed bool
}

// AccountCard contains only the masked identifier and fields needed for selection.
type AccountCard struct {
	Masked, Alias, Kind string
	Equity              *domain.Decimal
	EquityCurrency      string
	Loading, Failed     bool
}

type Model struct {
	Page                                      Page
	Interactive, PhoneSelected                bool
	Keyboard                                  Keyboard
	Pair                                      Pairing
	Help, Enlarged, Line, Total               bool
	Busy, ConfirmFull                         bool
	ConfirmLogout, LogoutSelected             bool
	Error                                     string
	Accounts                                  []AccountCard
	Spinner                                   int
	LabelsFailed                              bool
	Account, Index, Offset, CashIndex, Period int
	Portfolio                                 portfolio.Portfolio
	Updated                                   time.Time
	AccountOffline, QuotesOffline             bool
	AccountRetrying, QuotesRetrying           bool
	AccountPolling, QuotesPolling             bool
	AccountReason, QuotesReason               string
	History                                   map[Series]History
}

func (m *Model) Clear() {
	m.Portfolio = portfolio.Portfolio{}
	m.Index, m.Offset, m.CashIndex, m.Period = 0, 0, 0, 0
	m.Enlarged, m.Line, m.Total = false, false, false
	m.Error = ""
	m.Busy = false
	m.Updated = time.Time{}
	m.AccountOffline, m.QuotesOffline = false, false
	m.AccountRetrying, m.QuotesRetrying = false, false
	m.AccountPolling, m.QuotesPolling = false, false
	m.AccountReason, m.QuotesReason = "", ""
	m.History = make(map[Series]History)
}

func (m *Model) Selected() string {
	if m.Index >= 0 && m.Index < len(m.Portfolio.Rows) {
		return m.Portfolio.Rows[m.Index].Position.Symbol
	}
	return ""
}

func (m *Model) SetPortfolio(p portfolio.Portfolio) {
	symbol := m.Selected()
	m.Portfolio = p
	if symbol != "" && m.Selected() != symbol {
		for i, r := range p.Rows {
			if r.Position.Symbol == symbol {
				m.Index = i
				break
			}
		}
		if m.Page == Instrument && m.Selected() != symbol {
			m.Page = Holdings
			m.Enlarged = false
		}
	}
	m.clamp()
}

func (m *Model) clamp() {
	n := len(m.Portfolio.Rows)
	m.Index = max(0, min(m.Index, n-1))
	m.Offset = max(0, min(m.Offset, m.Index, n-PageSize), m.Index-PageSize+1)
	m.CashIndex = max(0, min(m.CashIndex, len(m.Portfolio.Cash)-1))
}

func (m *Model) Handle(k Key) Effect {
	if k == Close {
		m.Keyboard.Clear()
		m.Pair = Pairing{}
		return Quit
	}
	if m.ConfirmLogout {
		switch k {
		case Left, Right:
			m.LogoutSelected = k == Right
		case Back, Accept:
			if k == Accept && m.LogoutSelected {
				m.resetLogin()
				return Logout
			}
			m.ConfirmLogout, m.LogoutSelected = false, false
		}
		return None
	}
	if m.Interactive && (m.Page == Welcome || m.Page == EnterKey || m.Page == PairPhone) {
		return m.loginInput(k)
	}
	if k == Help {
		m.Help = !m.Help
		return None
	}
	if m.Help {
		if k == Back || k == Accept {
			m.Help = false
		}
		return None
	}
	if k == Back {
		if m.Page == Accounts || (m.Page == Welcome && m.ConfirmFull) {
			m.ConfirmLogout, m.LogoutSelected = true, false
			return None
		}
		switch m.Page {
		case Welcome:
			if m.Busy {
				*m = Model{}
				return Logout
			}
			return Quit
		case Instrument:
			if m.Enlarged {
				m.Enlarged = false
			} else {
				m.Page = Holdings
			}
		case Cash:
			m.Page = Holdings
		case Holdings:
			m.Clear()
			m.Page = Accounts
			return LeaveAccount
		}
		return None
	}
	if m.Busy {
		return None
	}
	switch m.Page {
	case Welcome:
		if m.ConfirmFull && k == Accept {
			m.ConfirmFull = false
			return ConfirmSession
		}
		if k == Accept || (k == Refresh && !m.ConfirmFull) {
			m.Busy = true
			m.Error = ""
			return Login
		}
	case Accounts:
		switch k {
		case Refresh:
			return UpdateAccounts
		case Up, Prev, Left:
			m.Account = max(0, m.Account-1)
		case Down, Next, Right:
			m.Account = max(0, min(len(m.Accounts)-1, m.Account+1))
		case Accept:
			if len(m.Accounts) > 0 {
				m.Clear()
				m.Page = Holdings
				m.Busy = true
				return OpenAccount
			}
		}
	case Holdings, Instrument, Cash:
		if k == Refresh {
			m.Clear()
			m.Page = Holdings
			m.Busy = true
			return OpenAccount
		}
		if k == Next || k == Prev {
			if m.Page == Cash {
				m.Page = Holdings
			} else {
				m.Page = Cash
			}
			m.Enlarged = false
			return None
		}
		switch m.Page {
		case Holdings:
			switch k {
			case Up:
				m.Index--
			case Down:
				m.Index++
			case Left:
				m.Index -= PageSize
			case Right:
				m.Index += PageSize
			case Toggle:
				m.Total = !m.Total
			case Accept:
				if m.Selected() != "" {
					m.Page = Instrument
					m.Period = 0
					m.Enlarged = false
				}
			}
		case Instrument:
			switch k {
			case Accept:
				m.Enlarged = !m.Enlarged
			case Toggle:
				m.Line = !m.Line
			case Up, Right:
				m.Period = (m.Period + 1) % len(Periods)
			case Down, Left:
				m.Period = (m.Period + len(Periods) - 1) % len(Periods)
			}
		case Cash:
			switch k {
			case Up:
				m.CashIndex--
			case Down:
				m.CashIndex++
			}
		}
		m.clamp()
	}
	return None
}
