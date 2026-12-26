package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func newsStory(id int64) domain.NewsItem {
	return domain.NewsItem{
		ID: id, Version: 1, Source: "finam", Title: "Отчёт", Text: "Первая версия",
		PublishedAt: time.Unix(id, 0), Symbols: []string{"ABC@MISX"},
	}
}

func newsFromMenu(t *testing.T, m *Model, scope NewsScope, symbols ...string) {
	t.Helper()
	press(t, m, Help, None, m.Page)
	press(t, m, OrdersKey, FetchNews, News)
	if m.Menu.Open || m.Book.Mode != 0 || m.News.Scope != scope || !slices.Equal(m.News.Symbols, symbols) {
		t.Fatalf("unexpected menu target, scope %d symbols %q", m.News.Scope, m.News.Symbols)
	}
}

func TestNewsPortfolioFilterAndAccountExit(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("B@MISX", "ABC@MISX", "B@MISX"), ViewOnly: true}
	newsFromMenu(t, &m, NewsPortfolio, "ABC@MISX", "B@MISX")
	m.SetPortfolio(samplePortfolio("ABC@MISX", "B@MISX"))
	if m.NewsFilterChanged() {
		t.Fatal("row order changed the filter")
	}
	m.SetPortfolio(samplePortfolio("ABC@MISX"))
	if !m.NewsFilterChanged() {
		t.Fatal("removed holding left the old filter active")
	}
	m.ResetNewsFilter()
	m.News.ApplyHistory(time.Unix(100, 0), []domain.NewsItem{newsStory(1)}, false)
	press(t, &m, Accept, LayoutArticle, News)
	press(t, &m, Help, None, News)
	press(t, &m, Up, None, News)
	press(t, &m, Left, None, News)
	press(t, &m, Accept, LeaveAccount, Accounts)
	if m.News.Reading || m.News.Article.Text != "" || len(m.News.Items)+len(m.News.Symbols) != 0 {
		t.Fatal("account news survived logout")
	}
}

func TestNewsEmptyScopes(t *testing.T) {
	m := Model{Page: Holdings}
	newsFromMenu(t, &m, NewsPortfolio)
	press(t, &m, Next, FetchNews, News)
	if m.News.Scope != NewsFavorites || m.News.Loading {
		t.Fatal("empty favorites must not request the entire feed")
	}
	press(t, &m, Next, FetchNews, News)
	if m.News.Scope != NewsPortfolio || m.News.Loading {
		t.Fatal("missing company tab should be skipped")
	}
}

func TestNewsHistoryMenuAbandonsMarketCard(t *testing.T) {
	m := ticketModel()
	m.Market.Card = domain.Listing{Symbol: "OTHER@MISX"}
	m.Info = true
	newsFromMenu(t, &m, NewsCompany, "OTHER@MISX")
	press(t, &m, Help, None, News)
	m.Menu.Item = NavOperations
	press(t, &m, Accept, FetchOperations, Operations)
	press(t, &m, Back, None, Holdings)
	press(t, &m, Accept, None, Instrument)
	if m.MarketCard() || m.Info || m.Selected() != "ABC@MISX" {
		t.Fatal("news → history restored an unrelated market instrument")
	}
}

func TestNewsMarketAndDepthNavigation(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("ABC@MISX")}
	w := openTestMarket(t, &m)
	press(t, &m, Down, None, Market)
	symbol := w.selected().Symbol
	newsFromMenu(t, &m, NewsCompany, symbol)
	press(t, &m, Back, None, Market)
	press(t, &m, ActionY, SaveMarket, Market)
	press(t, &m, Next, None, Market)
	newsFromMenu(t, &m, NewsFavorites, symbol)
	press(t, &m, Back, None, Market)
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Down, None, Instrument)
	newsFromMenu(t, &m, NewsCompany, symbol)
	press(t, &m, Back, None, Instrument)
	if !m.Depth.Active || !m.MarketCard() || m.Selected() != symbol {
		t.Fatal("lost the original market book")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Up, FetchNews, News)
	press(t, &m, Next, FetchNews, News)
	if m.News.Scope != NewsPortfolio || !slices.Equal(m.News.Symbols, []string{"ABC@MISX"}) {
		t.Fatal("market listing leaked into portfolio news")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Back, None, Market)
	if w.Tab != 1 || w.selected().Symbol != symbol {
		t.Fatal("lost favorite after returning from news")
	}
}

func TestNewsReaderRevisionsAndRetractions(t *testing.T) {
	m := ticketModel()
	press(t, &m, Up, FetchNews, News)
	v := &m.News
	old, other := newsStory(1), newsStory(1)
	other.Source = "other"
	v.ApplyHistory(time.Unix(100, 0), []domain.NewsItem{other, old, old}, false)
	if v.Scope != NewsCompany || len(v.Items) != 2 || v.Items[0].Source != old.Source {
		t.Fatal("duplicates, source identity or stable ordering lost")
	}
	press(t, &m, Accept, LayoutArticle, News)
	v.Lines = make([]NewsLine, NewsLines+3)
	press(t, &m, Prev, None, News)
	if v.Top != 0 {
		t.Fatal("scrolled beyond first line")
	}
	press(t, &m, Right, None, News)
	for _, k := range []Key{Down, Toggle, ActionY, OrdersKey} {
		press(t, &m, k, None, News)
	}
	edited := old
	edited.Version, edited.Text = 2, "Исправлено"
	v.ApplyUpdates([]domain.NewsItem{newsStory(2), edited, old})
	if m.Ticket.Active() || v.Top != 3 || !v.Reading || !v.Revised || v.Article.Text != old.Text || v.Index != 1 {
		t.Fatal("stream or trading button interrupted the reader")
	}
	press(t, &m, Back, None, News)
	press(t, &m, Accept, LayoutArticle, News)
	if v.Article.Text != edited.Text || v.Top != 0 || v.Revised {
		t.Fatal("reopening did not show the latest revision")
	}
	v.ApplyUpdates([]domain.NewsItem{{ID: old.ID, Source: old.Source, Version: 3, Deleted: true}, edited})
	if v.Reading || v.Article.Text != "" || v.Notice == "" || len(v.Items) != 2 || v.Items[1].Source != other.Source {
		t.Fatal("withdrawn article remained visible or another source was removed")
	}
	press(t, &m, ActionY, FetchNews, News)
	m.SetPortfolio(samplePortfolio("XYZ@MISX"))
	press(t, &m, Back, None, Holdings)
}

func TestNewsRetagAndWindow(t *testing.T) {
	v := NewsView{Symbols: []string{"ABC@MISX"}}
	old := newsStory(1)
	unlinked := old
	unlinked.Version, unlinked.Symbols = 2, []string{"ABC@RUSX"}
	v.ApplyUpdates([]domain.NewsItem{old, unlinked, old})
	if len(v.Items) != 0 {
		t.Fatal("an older revision restored a listing on the wrong venue")
	}
	relinked := old
	relinked.Version = unlinked.Version
	v.ApplyUpdates([]domain.NewsItem{relinked})
	if len(v.Items) != 1 {
		t.Fatal("symbol bindings can change without a new version")
	}
	for i := 2; i <= newsLimit+1; i++ {
		v.ApplyUpdates([]domain.NewsItem{newsStory(int64(i))})
	}
	if len(v.Items) != newsLimit || !v.More || v.Items[0].ID != newsLimit+1 || v.Items[newsLimit-1].ID != 2 {
		t.Fatal("expected a bounded window of the newest headlines")
	}
}
