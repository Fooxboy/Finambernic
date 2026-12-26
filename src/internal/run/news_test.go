package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type newsTestSource struct {
	*testSource
	at, from, to, start time.Time
	symbols             []string
	history, live       int
	historyErr, liveErr error
	streams             chan stream[[]domain.NewsItem]
}

func newsFixture(t *testing.T) (*newsTestSource, *Feed, *app.Model) {
	t.Helper()
	src := &newsTestSource{
		testSource: fixture("first", "A@M"),
		at:         time.Date(2026, 1, 1, 1, 2, 3, 0, time.FixedZone("MSK", 3*3600)),
		streams:    make(chan stream[[]domain.NewsItem], 8),
	}
	f := Start(t.Context(), src, "first", finam.Watch)
	t.Cleanup(f.Close)
	m := &app.Model{Page: app.News, News: app.NewsView{Company: "A@M", Symbols: []string{"A@M"}}}
	poll(f, m)
	return src, f, m
}

func (s *newsTestSource) Clock(context.Context) (time.Time, error) {
	return s.at, nil
}

func (s *newsTestSource) NewsHistory(_ context.Context, symbols []string, from, to time.Time) ([]domain.NewsItem, bool, error) {
	s.from, s.to, s.symbols = from, to, slices.Clone(symbols)
	s.history++
	return []domain.NewsItem{{
		Source: "wire", ID: 1, Version: 1, PublishedAt: from, Symbols: s.symbols, Title: "Событие",
	}}, true, s.historyErr
}

func (s *newsTestSource) SubscribeNews(ctx context.Context, symbols []string, from time.Time, emit func([]domain.NewsItem) error) error {
	s.start = from
	s.live++
	if s.liveErr != nil {
		return s.liveErr
	}
	st := stream[[]domain.NewsItem]{ctx: ctx, symbols: slices.Clone(symbols), in: make(chan []domain.NewsItem, 16)}
	s.streams <- st
	return st.serve(emit)
}

func TestNewsBrokerTimeHistoryHeartbeatAndEdits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := newsFixture(t)
		f.LoadNews(m)
		synctest.Wait()
		st := receive(t, s.streams)
		if !m.News.Loading || len(m.News.Items) > 0 || !m.News.AsOf.IsZero() {
			t.Fatal("news worker mutated the model")
		}
		if !s.to.Equal(s.at) || s.to.Location() != time.UTC || s.to.Sub(s.from) != 7*24*time.Hour || !s.start.Equal(s.to) ||
			!slices.Equal(s.symbols, m.News.Symbols) || !slices.Equal(st.symbols, s.symbols) || len(f.slots) != 0 {
			t.Fatal("wrong filter, history bounds, backfill boundary or retained unary slot")
		}
		if !f.Poll(m, time.Now()) || m.News.Loading || m.News.Live || len(m.News.Items) != 1 || !m.News.More || !m.News.AsOf.Equal(s.at) {
			t.Fatal("history did not arrive before the first live message")
		}
		st.in <- nil
		poll(f, m)
		if !m.News.Live || len(m.News.Items) != 1 {
			t.Fatal("heartbeat must mark live and retain history")
		}
		update := m.News.Items[0]
		update.Title, update.Version = "Исправлено", 2
		st.in <- []domain.NewsItem{update}
		poll(f, m)
		if len(m.News.Items) != 1 || m.News.Items[0].Title != update.Title {
			t.Fatal("edit duplicated or lost")
		}
		st.in <- []domain.NewsItem{{Source: "wire", ID: 1, Version: 3, Deleted: true}}
		poll(f, m)
		if len(m.News.Items) != 0 {
			t.Fatal("withdrawn article remained visible")
		}
	})
}

func TestNewsScopeChangeRefreshAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := newsFixture(t)
		for _, scope := range []app.NewsScope{app.NewsFavorites, app.NewsPortfolio} {
			m.News = app.NewsView{Scope: scope}
			f.LoadNews(m)
			poll(f, m)
			if f.news != nil || m.News.Loading || s.history+s.live > 0 {
				t.Fatal("empty scope requested unfiltered news")
			}
		}
		m.ResetNewsFilter()
		f.LoadNews(m)
		synctest.Wait()
		first := receive(t, s.streams)
		// The old filter already has queued history. Only the replacement
		// scope may reach the model when the account changes in this frame.
		receive(t, s.accounts).in <- domain.Account{ID: f.id, Positions: []domain.Position{{Symbol: "B@M"}}}
		poll(f, m)
		synctest.Wait()
		second := receive(t, s.streams)
		if !errors.Is(first.ctx.Err(), context.Canceled) || len(m.News.Items) > 0 ||
			!slices.Equal(second.symbols, []string{"B@M"}) || !slices.Equal(m.News.Symbols, second.symbols) {
			t.Fatal("old portfolio news escaped its visit")
		}
		for range 10 {
			second.in <- nil
		}
		synctest.Wait() // worker is blocked on the full output queue
		f.LoadNews(m)
		synctest.Wait()
		third := receive(t, s.streams)
		poll(f, m)
		if !errors.Is(second.ctx.Err(), context.Canceled) || m.News.Live || len(m.News.Items) != 1 {
			t.Fatal("refresh did not discard buffered updates")
		}
		third.in <- nil
		m.Account++
		poll(f, m)
		if f.news != nil || third.ctx.Err() == nil || m.News.Live {
			t.Fatal("another account received the old stream")
		}
		m.Account--
		f.LoadNews(m)
		synctest.Wait()
		last := receive(t, s.streams)
		m.Page = app.Holdings
		poll(f, m)
		if f.news != nil || last.ctx.Err() == nil {
			t.Fatal("leaving news did not cancel its subscription")
		}
	})
}

func TestNewsRetryResumesFromHistoryBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := newsFixture(t)
		f.LoadNews(m)
		poll(f, m)
		st := receive(t, s.streams)
		st.in <- nil
		poll(f, m)
		close(st.in)
		poll(f, m)
		if m.News.Live || m.News.StreamProblem == "" || len(m.News.Items) != 1 {
			t.Fatal("disconnect did not preserve the snapshot and mark it offline")
		}
		time.Sleep(time.Second) // upper bound of the first Watch backoff
		poll(f, m)
		st = receive(t, s.streams)
		if s.history != 1 || s.live != 2 || !s.start.Equal(s.to) || m.News.Live {
			t.Fatal("stream reopened with a gap or indicated live before its first message")
		}
		st.in <- slices.Clone(m.News.Items)
		poll(f, m)
		if !m.News.Live || m.News.StreamProblem != "" || len(m.News.Items) != 1 {
			t.Fatal("replay did not restore the stream or duplicated a headline")
		}
	})
}

func TestNewsFailuresRetainOnlyValidHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := newsFixture(t)
		at := s.at
		s.at = time.Time{}
		f.LoadNews(m)
		poll(f, m)
		if s.history+s.live != 0 || m.News.Loading || m.News.Problem == "" {
			t.Fatal("missing clock must prevent history and subscription")
		}
		s.at = at
		s.historyErr = status.Error(codes.ResourceExhausted, "private")
		f.LoadNews(m)
		poll(f, m)
		if s.live != 0 || len(m.News.Items) > 0 || !strings.Contains(m.News.Problem, "лимит") || strings.Contains(m.News.Problem, "private") {
			t.Fatal("failed history used, followed by stream, or disclosed")
		}
		s.historyErr = nil
		s.liveErr = status.Error(codes.PermissionDenied, "private")
		f.LoadNews(m)
		poll(f, m)
		time.Sleep(time.Minute)
		poll(f, m)
		if s.live != 1 || s.history != 2 || m.News.Live || m.News.Problem != "" || len(m.News.Items) != 1 ||
			!strings.Contains(m.News.StreamProblem, "доступ") || strings.Contains(m.News.StreamProblem, "private") {
			t.Fatal("subscription error must preserve history without retry or private details")
		}
	})
}

func TestNewsDeadlineAndClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := newsFixture(t)
		for range cap(f.slots) {
			f.slots <- struct{}{}
		}
		f.LoadNews(m)
		synctest.Wait()
		time.Sleep(30 * time.Second)
		poll(f, m)
		if m.News.Loading || !strings.Contains(m.News.Problem, "таймаут") || s.history+s.live != 0 {
			t.Fatal("skipped read presented as an empty history")
		}
		for range cap(f.slots) {
			<-f.slots
		}
		f.LoadNews(m)
		synctest.Wait()
		last := receive(t, s.streams)
		f.Close()
		synctest.Wait()
		if last.ctx.Err() == nil || f.Poll(m, time.Now()) || len(m.News.Items) != 0 {
			t.Fatal("closed feed retained a worker or delivered queued history")
		}
	})
}
