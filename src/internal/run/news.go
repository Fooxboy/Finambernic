package run

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type newsSource interface {
	Clock(context.Context) (time.Time, error)
	NewsHistory(context.Context, []string, time.Time, time.Time) ([]domain.NewsItem, bool, error)
	SubscribeNews(context.Context, []string, time.Time, func([]domain.NewsItem) error) error
}

type newsLoad struct {
	account int
	symbols []string
	cancel  context.CancelFunc
	updates <-chan newsUpdate
}

type newsUpdate struct {
	asOf                   time.Time
	items                  []domain.NewsItem
	more                   bool
	failure, streamProblem string
}

// Each visit, filter change or refresh gets a new mailbox. Even a buffered
// update from the previous visit to the same instrument cannot reach Poll.
func (f *Feed) LoadNews(m *app.Model) {
	if f == nil {
		m.News.Fail("Счёт недоступен.")
		return
	}
	if f.news != nil {
		f.news.cancel()
		f.news = nil
	}
	if m.Page != app.News {
		return
	}
	v := &m.News
	v.Live, v.StreamProblem = false, ""
	if len(v.Symbols) == 0 {
		// Finam interprets an empty filter as a request for all news.
		v.Loading = false
		return
	}
	src, ok := f.src.(newsSource)
	if !ok || f.ctx.Err() != nil || f.id == "" || f.account.ID != f.id {
		v.Fail("Новости недоступны.")
		return
	}
	ctx, cancel := context.WithCancel(f.ctx)
	symbols := slices.Clone(v.Symbols)
	updates := make(chan newsUpdate, 4)
	f.news = &newsLoad{account: m.Account, symbols: symbols, cancel: cancel, updates: updates}
	v.Loading = true
	go func() {
		defer cancel()
		defer close(updates)
		f.readNews(ctx, src, symbols, updates)
	}()
}

func (f *Feed) pollNews(m *app.Model, accountChanged bool) bool {
	load := f.news
	if m.Page != app.News || load != nil && m.Account != load.account {
		if load != nil {
			load.cancel()
			f.news = nil
		}
		return false
	}
	if accountChanged && m.NewsFilterChanged() {
		m.ResetNewsFilter()
		f.LoadNews(m)
		return true
	}
	if load == nil {
		return false
	}
	if !slices.Equal(load.symbols, m.News.Symbols) {
		load.cancel()
		f.news = nil
		return false
	}
	v := &m.News
	changed := false
	// Bound work per frame even if the server continuously sends batches.
	for range cap(load.updates) {
		select {
		case u, ok := <-load.updates:
			if !ok {
				f.news = nil
				return changed
			}
			switch {
			case u.failure != "":
				v.Fail(u.failure)
			case !u.asOf.IsZero():
				v.ApplyHistory(u.asOf, u.items, u.more)
			case u.streamProblem != "":
				v.Live, v.StreamProblem = false, u.streamProblem
			default:
				// An empty heartbeat confirms a connection, not an empty list.
				if len(u.items) == 0 && v.Live {
					continue
				}
				v.Live, v.StreamProblem = true, ""
				if len(u.items) != 0 {
					v.ApplyUpdates(u.items)
				}
			}
			changed = true
		default:
			return changed
		}
	}
	return changed
}

func (f *Feed) readNews(ctx context.Context, src newsSource, symbols []string, updates chan<- newsUpdate) {
	send := func(u newsUpdate) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case updates <- u:
			return nil
		}
	}
	snapshot := f.newsSnapshot(ctx, src, symbols)
	if send(snapshot) != nil || snapshot.failure != "" {
		return
	}

	// History excludes its upper endpoint. Replay from that same instant
	// on every attempt so a brief outage or token refresh leaves no gap.
	from := snapshot.asOf
	listen := func(ctx context.Context) error {
		err := src.SubscribeNews(ctx, symbols, from, func(items []domain.NewsItem) error {
			return send(newsUpdate{items: items})
		})
		if err == nil {
			return io.EOF
		}
		return err
	}
	err := f.watch(ctx, listen, func(int, time.Duration, error) {
		send(newsUpdate{streamProblem: "Восстанавливаем подписку…"})
	})
	if ctx.Err() == nil && err != nil {
		send(newsUpdate{streamProblem: operationsProblem("Подписка", err)})
	}
}

// Bound both the wait for a feed slot and all history pages. The live
// stream must not occupy a unary slot or inherit the history deadline.
func (f *Feed) newsSnapshot(ctx context.Context, src newsSource, symbols []string) newsUpdate {
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var snapshot newsUpdate
	var err error
	f.batch(call, 1, func(int) {
		snapshot.asOf, err = src.Clock(call)
		if err != nil || snapshot.asOf.IsZero() {
			return
		}
		to := snapshot.asOf.UTC()
		snapshot.items, snapshot.more, err = src.NewsHistory(call, symbols, to.Add(-7*24*time.Hour), to)
	})
	if err == nil {
		err = call.Err()
	}
	if err != nil {
		return newsUpdate{failure: operationsProblem("Новости", err)}
	}
	if snapshot.asOf.IsZero() {
		return newsUpdate{failure: "Не удалось получить время Финама."}
	}
	return snapshot
}
