package main

// loginMemory is available only in the interactive handheld flow. The OS
// retains the key between launches, never a portfolio or the broker's JWT.
type loginMemory struct {
	load   func() (string, error)
	save   func(string) error
	forget func() error
}

func (t *terminal) restore() {
	m := &t.model
	t.dirty = true
	key, err := t.memory.load()
	if err != nil {
		m.Restoring, m.Busy = true, false
		m.Error = "Не удалось прочитать сохранённый ключ."
		return
	}
	if key == "" {
		m.ResetLogin()
		return
	}
	m.Restoring, m.Busy, m.Error = true, true, ""
	// Always authenticate again, including TokenDetails, account list and
	// permissions. A temporary transport failure must not discard the key.
	t.begin(key)
}
