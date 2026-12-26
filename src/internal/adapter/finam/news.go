package finam

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/news"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Each page contains the full article bodies. Bound both memory and the
// number of requests made on a handheld, even if a cursor never terminates.
const (
	newsPageSize  = 20
	newsPages     = 3
	newsCodeBytes = 128
	newsMaxTags   = 1024
)

var errNews = errors.New("некорректные данные новостей")

func newsFilter(symbols []string) (*news.NewsFilter, error) {
	filter := &news.NewsFilter{}
	seen := make(map[string]bool, len(symbols))
	for _, symbol := range symbols {
		ticker, mic := domain.SplitSymbol(symbol)
		if len(symbol) > newsCodeBytes || !validID(ticker) || !validID(mic) {
			// Silently dropping an invalid filter could request all news.
			return nil, errNews
		}
		if !seen[symbol] {
			filter.Symbols = append(filter.Symbols, symbol)
			seen[symbol] = true
		}
	}
	return filter, nil
}

func decodeNews(raw *news.NewsItem, filter *news.NewsFilter) (domain.NewsItem, bool, error) {
	if raw.GetId() <= 0 || raw.Version <= 0 || len(raw.Source) > newsCodeBytes || !validID(raw.Source) {
		return domain.NewsItem{}, false, errNews
	}
	item := domain.NewsItem{ID: raw.Id, Version: raw.Version, Source: raw.Source, Deleted: raw.Deleted}
	// A retraction may lack symbols. Forward it by identity even when a
	// ticker filter is active. Never expose a withdrawn headline or body.
	if item.Deleted {
		return item, true, nil
	}
	if len(raw.Symbols) > newsMaxTags {
		return domain.NewsItem{}, false, errNews
	}
	if len(filter.Symbols) > 0 && !slices.ContainsFunc(raw.Symbols, func(s string) bool {
		return slices.Contains(filter.Symbols, s)
	}) {
		// In the stream the article might have lost its previous symbol.
		// Forward only its identity so the reader can remove it.
		return item, false, nil
	}
	tags, err := newsFilter(raw.Symbols)
	if err != nil || !raw.PublishedAt.IsValid() || strings.TrimSpace(raw.Title) == "" && strings.TrimSpace(raw.Text) == "" {
		return domain.NewsItem{}, false, errNews
	}
	item.Title, item.Text = raw.Title, raw.Text
	item.PublishedAt = raw.PublishedAt.AsTime()
	item.Symbols = tags.Symbols
	return item, true, nil
}

// NewsHistory reads the newest articles in [from, to). The bool is true if
// older pages are still available. Cursors are tied to the exact same query.
func (c *Client) NewsHistory(ctx context.Context, symbols []string, from, to time.Time) ([]domain.NewsItem, bool, error) {
	filter, err := newsFilter(symbols)
	span := &news.NewsTimeRange{From: timestamppb.New(from), To: timestamppb.New(to)}
	if err != nil || from.IsZero() || !from.Before(to) || !span.From.IsValid() || !span.To.IsValid() {
		return nil, false, errNews
	}
	req := &news.GetNewsHistoryRequest{Filter: filter, TimeRange: span, PageSize: newsPageSize}
	type identity struct {
		source string
		id     int64
	}
	var items []domain.NewsItem
	index := make(map[identity]int)
	cursors := make(map[string]bool)
	for range newsPages {
		if err := c.newsPace.wait(ctx); err != nil {
			return nil, false, err
		}
		call, cancel, err := c.authorize(ctx, "", readRequest)
		if err != nil {
			return nil, false, err
		}
		page, err := c.news.GetNewsHistory(call, req)
		cancel()
		if err != nil {
			return nil, false, rpcError("GetNewsHistory", err)
		}
		if page == nil || len(page.Items) > newsPageSize || cursors[page.NextCursor] {
			return nil, false, errNews
		}
		for _, raw := range page.Items {
			item, match, err := decodeNews(raw, filter)
			if err != nil {
				return nil, false, err
			}
			if !match {
				continue
			}
			if !item.Deleted && (item.PublishedAt.Before(from) || !item.PublishedAt.Before(to)) {
				return nil, false, errNews
			}
			key := identity{source: item.Source, id: item.ID}
			if i, ok := index[key]; ok {
				// Symbol links may be revised without a version bump.
				if item.Version > items[i].Version || item.Version == items[i].Version && !items[i].Deleted {
					items[i] = item
				}
				continue
			}
			index[key] = len(items)
			items = append(items, item)
		}
		if page.NextCursor == "" {
			return items, false, nil
		}
		req.Cursor = page.NextCursor
		cursors[page.NextCursor] = true
	}
	return items, true, nil
}

// SubscribeNews delivers ordered updates, including empty heartbeat batches.
// The optional backfill starts at from. Finam checks its 24-hour limit against
// the server clock because the console clock can drift during sleep.
func (c *Client) SubscribeNews(ctx context.Context, symbols []string, from time.Time, emit func([]domain.NewsItem) error) error {
	filter, err := newsFilter(symbols)
	if err != nil || emit == nil {
		return errNews
	}
	req := &news.SubscribeNewsRequest{Filter: filter}
	if !from.IsZero() {
		req.From = timestamppb.New(from)
		if !req.From.IsValid() {
			return errNews
		}
	}
	ctx, cancel, err := c.authorize(ctx, "", readStream)
	if err != nil {
		return err
	}
	defer cancel()
	stream, err := c.news.SubscribeNews(ctx, req)
	if err != nil {
		return rpcError("SubscribeNews", err)
	}
	for {
		res, err := stream.Recv()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, io.EOF) {
			return io.EOF
		}
		if err != nil {
			return rpcError("SubscribeNews", err)
		}
		var batch []domain.NewsItem
		for _, raw := range res.GetItems() {
			item, _, err := decodeNews(raw, filter)
			if err != nil {
				return err
			}
			batch = append(batch, item)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := emit(batch); err != nil {
			return err
		}
	}
}
