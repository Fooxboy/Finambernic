package app

func (m *Model) openNews() Effect {
	if m.Page == News {
		return None
	}
	v := NewsView{Scope: NewsPortfolio, Company: m.MenuSymbol(), returnTo: m.Page}
	switch m.Page {
	case Instrument:
		v.Scope, v.returnDepth = NewsCompany, m.Depth.Active
		m.Depth = Depth{}
	case Market:
		if m.Market.Tab == 1 {
			v.Scope = NewsFavorites
		} else if v.Company != "" {
			v.Scope = NewsCompany
		}
	}
	m.Page, m.News = News, v
	m.ResetNewsFilter()
	return FetchNews
}

func (m *Model) closeNews() Effect {
	v := m.News
	m.Page, m.News = v.returnTo, NewsView{}
	switch m.Page {
	case Instrument:
		if v.Company == "" || m.Selected() != v.Company {
			m.Page, m.Info, m.Enlarged = Holdings, false, false
		} else {
			m.Depth = Depth{Active: v.returnDepth}
		}
	case Calendar:
		// Portfolio changes can invalidate the forecast while news is open.
		m.Calendar.Loading = true
		return FetchCalendar
	case Operations:
		if m.Ops.Loading {
			return FetchOperations
		}
	case Analytics:
		if m.Analysis.Loading || m.Analysis.LoadingAssets {
			return FetchAnalysis
		}
	case Market, Cash:
	default:
		m.Page = Holdings
	}
	return None
}

func (m *Model) newsInput(k Key) Effect {
	v := &m.News
	if v.Reading {
		switch k {
		case Back, Accept:
			v.closeArticle()
		case Up:
			v.Top--
		case Down:
			v.Top++
		case Left, Prev:
			v.Top -= NewsLines - 1
		case Right, Next:
			v.Top += NewsLines - 1
		}
		v.Top = max(0, min(len(v.Lines)-NewsLines, v.Top))
		return None
	}
	switch k {
	case Back:
		return m.closeNews()
	case Prev, Next:
		step := NewsScope(1)
		if k == Prev {
			step = -1
		}
		v.Scope = (v.Scope + 3 + step) % 3
		if v.Scope == NewsCompany && v.Company == "" {
			v.Scope = (v.Scope + 3 + step) % 3
		}
		m.ResetNewsFilter()
		return FetchNews
	case Refresh:
		if !v.Loading {
			m.ResetNewsFilter()
			return FetchNews
		}
	case Up, Down, Left, Right:
		v.Notice = ""
		switch k {
		case Up:
			v.Index--
		case Down:
			v.Index++
		case Left:
			v.Index -= PageSize
		case Right:
			v.Index += PageSize
		}
		v.Index = max(0, min(len(v.Items)-1, v.Index))
	case Accept:
		if v.Index >= 0 && v.Index < len(v.Items) {
			v.Reading, v.Article, v.Notice = true, v.Items[v.Index], ""
			return LayoutArticle
		}
	}
	return None
}
