package app

type PairStep uint8

const (
	ScanQR PairStep = iota
	VerifyPhone
	SendKey
)

// Pairing contains only the data the console needs to display. The QR matrix
// carries a short-lived pairing nonce, never an API key.
type Pairing struct {
	Step              PairStep
	Matrix            [][]bool
	Fingerprint, Code string
	Seconds           int
}

func (m *Model) resetLogin() {
	m.Keyboard.Clear()
	*m = Model{Interactive: m.Interactive}
}

func (m *Model) loginInput(k Key) Effect {
	if m.Busy {
		if k == Back {
			m.resetLogin()
			return Logout
		}
		return None
	}
	switch m.Page {
	case EnterKey:
		action := m.Keyboard.Handle(k)
		switch action {
		case Logout:
			m.resetLogin()
		case Login:
			m.Error = ""
			m.Busy = true
		default:
			if k == Accept || k == Toggle {
				m.Error = ""
			}
		}
		return action
	case PairPhone:
		switch k {
		case Back:
			m.resetLogin()
			m.PhoneSelected = true
			return Logout
		case Accept:
			if m.Pair.Step == VerifyPhone {
				return ApprovePairing
			}
		case Toggle:
			// Stop the listener before falling back to on-device input.
			m.resetLogin()
			m.Page = EnterKey
			m.Keyboard.Reset()
			return Logout
		}
	case Welcome:
		if m.Help {
			if k == Back || k == Help || k == Accept {
				m.Help = false
			}
			return None
		}
		switch k {
		case Help:
			m.Help = true
		case Back:
			return Quit
		case Up, Down, Left, Right:
			m.PhoneSelected = !m.PhoneSelected
			m.Error = ""
		case Accept:
			m.Error = ""
			if m.PhoneSelected {
				m.Page = PairPhone
				return StartPairing
			}
			m.Page = EnterKey
			m.Keyboard.Reset()
		}
	}
	return None
}
