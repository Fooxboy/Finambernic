package app

func (m *Model) openCalendar() Effect {
	if m.Page == Calendar {
		return None
	}
	v := CalendarView{Loading: true, returnTo: m.Page}
	if m.Page == Instrument {
		v.instrument, v.returnDepth = m.Selected(), m.Depth.Active
		m.Depth = Depth{}
	}
	m.Page, m.Calendar = Calendar, v
	return FetchCalendar
}

func (m *Model) closeCalendar() Effect {
	v := m.Calendar
	m.Page, m.Calendar = v.returnTo, CalendarView{}
	switch m.Page {
	case Instrument:
		if v.instrument == "" || m.Selected() != v.instrument {
			m.Page, m.Info, m.Enlarged = Holdings, false, false
		} else {
			m.Depth = Depth{Active: v.returnDepth}
		}
	case Operations:
		if m.Ops.Loading {
			return FetchOperations
		}
	case Analytics:
		if m.Analysis.Loading || m.Analysis.LoadingAssets {
			return FetchAnalysis
		}
	case Cash, Market:
	default:
		m.Page = Holdings
	}
	return None
}

func (m *Model) calendarInput(k Key) Effect {
	v := &m.Calendar
	switch {
	case v.Detail && (k == Back || k == Accept):
		v.Detail = false
	case k == Back:
		return m.closeCalendar()
	case v.Loading:
		return None
	case k == Refresh && !v.Detail:
		v.Loading = true
		return FetchCalendar
	case v.AsOf.IsZero():
		return None
	case k == Up || k == Down:
		if k == Up {
			v.Index = max(0, v.Index-1)
		} else {
			v.Index = max(0, min(len(v.Rows)-1, v.Index+1))
		}
		v.tab().index = v.Index
	case v.Detail:
		return None
	case k == Accept:
		v.Detail = len(v.Rows) > 0
	case k == Toggle:
		v.Actual = !v.Actual
		v.selectMonth()
	case k == Prev || k == Next || k == Left || k == Right:
		v.moveMonth(k)
	}
	return None
}

func (v *CalendarView) moveMonth(k Key) {
	first := payoutMonth(v.AsOf)
	start, end := first, first.AddDate(0, 12, 0)
	if v.Actual {
		start, end = first.AddDate(0, -3, 0), first.AddDate(0, 1, 0)
	}
	step := 1
	if k == Prev || k == Left {
		step = -1
	}
	tab := v.tab()
	if k == Left || k == Right {
		tab.jump(step, start, end, false)
	} else if target := tab.month.AddDate(0, step, 0); !target.Before(start) && target.Before(end) {
		tab.month, tab.index = target, 0
	}
	if tab.month != v.Month {
		v.selectMonth()
	}
}
