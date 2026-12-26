package app

import (
	"cmp"
	"slices"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type NewsScope int

const (
	NewsCompany NewsScope = iota
	NewsPortfolio
	NewsFavorites
)

const (
	NewsLines = 12
	newsLimit = 60
)

type NewsStyle uint8

const (
	NewsBold NewsStyle = 1 << iota
	NewsItalic
	NewsLink
)

type NewsLine struct {
	Text           string
	Heading, Quote bool
	// Sparse style changes at UTF-8 byte offsets within Text.
	Spans []NewsSpan
}

type NewsSpan struct {
	Start int
	Style NewsStyle
}

type NewsView struct {
	Scope                          NewsScope
	Company                        string
	Symbols                        []string
	Items                          []domain.NewsItem
	AsOf                           time.Time
	Index                          int
	Live, Loading, More            bool
	Problem, StreamProblem, Notice string

	// Pin the text and scroll offset while the reader is open. Retractions
	// still close it immediately. New revisions are shown on the next open.
	Reading, Revised bool
	Article          domain.NewsItem
	Lines            []NewsLine
	Top              int

	returnTo    Page
	returnDepth bool
	retracted   []revision
}

type newsID struct {
	source string
	id     int64
}

type revision struct {
	key     newsID
	version int64
	deleted bool
}

func articleID(item domain.NewsItem) newsID {
	return newsID{item.Source, item.ID}
}

func (v *NewsView) ApplyHistory(asOf time.Time, items []domain.NewsItem, more bool) {
	v.AsOf, v.More, v.Loading, v.Problem = asOf, more, false, ""
	v.Items, v.retracted, v.Index = nil, nil, 0
	v.ApplyUpdates(items)
}

func (v *NewsView) Fail(message string) {
	v.Loading, v.Live, v.Problem = false, false, message
}

func (v *NewsView) ApplyUpdates(items []domain.NewsItem) {
	if len(items) == 0 {
		return
	}
	var selected newsID
	if v.Index >= 0 && v.Index < len(v.Items) {
		selected = articleID(v.Items[v.Index])
	}
	// The history and the stream overlap. Keep the highest version per
	// source, including recent deletions, so backfill cannot undo a removal.
	active := make(map[newsID]domain.NewsItem, len(v.Items))
	for _, old := range v.Items {
		active[articleID(old)] = old
	}
	for _, item := range items {
		key := articleID(item)
		if current, ok := active[key]; ok && current.Version > item.Version {
			continue
		}
		if slices.ContainsFunc(v.retracted, func(r revision) bool {
			return r.key == key && (r.version > item.Version || r.version == item.Version && r.deleted)
		}) {
			continue
		}
		// Finam can change an item's symbol bindings without a version bump.
		matches := slices.ContainsFunc(item.Symbols, func(s string) bool { return slices.Contains(v.Symbols, s) })
		if item.Deleted || !matches {
			delete(active, key)
			v.retracted = append(v.retracted, revision{key: key, version: item.Version, deleted: item.Deleted})
			if len(v.retracted) > newsLimit {
				v.retracted = slices.Delete(v.retracted, 0, 1)
			}
			if v.Reading && key == articleID(v.Article) {
				v.closeArticle()
				v.Notice = "Публикация больше недоступна."
			}
			continue
		}
		active[key] = item
		if v.Reading && key == articleID(v.Article) && item.Version > v.Article.Version {
			v.Revised = true
		}
	}
	clear(v.Items)
	v.Items = v.Items[:0]
	for _, row := range active {
		v.Items = append(v.Items, row)
	}
	slices.SortFunc(v.Items, func(a, b domain.NewsItem) int {
		return cmp.Or(b.PublishedAt.Compare(a.PublishedAt), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Source, b.Source))
	})
	if len(v.Items) > newsLimit {
		v.More = true
		v.Items = slices.Delete(v.Items, newsLimit, len(v.Items))
	}
	// Follow the newest headline only at the top of the list.
	if v.Index > 0 || v.Reading {
		if i := slices.IndexFunc(v.Items, func(a domain.NewsItem) bool { return articleID(a) == selected }); i >= 0 {
			v.Index = i
		}
	}
	v.Index = max(0, min(len(v.Items)-1, v.Index))
}

func (v *NewsView) closeArticle() {
	v.Reading, v.Revised = false, false
	v.Lines, v.Top, v.Article = nil, 0, domain.NewsItem{}
}

func (m *Model) portfolioSymbols() []string {
	var symbols []string
	for _, row := range m.Portfolio.Rows {
		if s := row.Position.Symbol; s != "" {
			symbols = append(symbols, s)
		}
	}
	slices.Sort(symbols)
	return slices.Compact(symbols)
}

func (m *Model) NewsFilterChanged() bool {
	return m.News.Scope == NewsPortfolio && !slices.Equal(m.News.Symbols, m.portfolioSymbols())
}

func (m *Model) ResetNewsFilter() {
	v := &m.News
	*v = NewsView{
		Scope: v.Scope, Company: v.Company, returnTo: v.returnTo, returnDepth: v.returnDepth,
	}
	switch v.Scope {
	case NewsCompany:
		if v.Company != "" {
			v.Symbols = []string{v.Company}
		}
	case NewsPortfolio:
		v.Symbols = m.portfolioSymbols()
	case NewsFavorites:
		v.Symbols = slices.Clone(m.Market.Favorites)
	}
	v.Loading = len(v.Symbols) > 0
}
