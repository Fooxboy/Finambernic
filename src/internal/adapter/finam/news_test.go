package finam

import (
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/news"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type newsServer struct {
	news.UnimplementedNewsServiceServer
	history func(*news.GetNewsHistoryRequest) (*news.GetNewsHistoryResponse, error)
	stream  func(*news.SubscribeNewsRequest, grpc.ServerStreamingServer[news.SubscribeNewsResponse]) error
}

func (s *newsServer) client(t *testing.T) *Client {
	t.Helper()
	return testClient(t, func(g *grpc.Server) { news.RegisterNewsServiceServer(g, s) })
}

func (s *newsServer) GetNewsHistory(ctx context.Context, req *news.GetNewsHistoryRequest) (*news.GetNewsHistoryResponse, error) {
	if !slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"}) || s.history == nil {
		return nil, status.Error(codes.Unauthenticated, "unexpected call")
	}
	return s.history(req)
}

func (s *newsServer) SubscribeNews(req *news.SubscribeNewsRequest, stream grpc.ServerStreamingServer[news.SubscribeNewsResponse]) error {
	if !slices.Equal(metadata.ValueFromIncomingContext(stream.Context(), "authorization"), []string{"Bearer test-token"}) || s.stream == nil {
		return status.Error(codes.Unauthenticated, "unexpected call")
	}
	return s.stream(req, stream)
}

func testArticle(id int64, at time.Time) *news.NewsItem {
	return &news.NewsItem{
		Id: id, Version: 1, Source: "finam", Title: "Тест", Text: "Первый абзац.\n\nВторой абзац.",
		PublishedAt: timestamppb.New(at), Symbols: []string{"OTHER@MISX", "AAA@MISX"},
	}
}

func TestNewsHistoryPaginationAndIdentities(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	to := from.Add(24 * time.Hour)
	s := &newsServer{history: func(req *news.GetNewsHistoryRequest) (*news.GetNewsHistoryResponse, error) {
		if !slices.Equal(req.GetFilter().GetSymbols(), []string{"AAA@MISX", "SPB@US@RUSX"}) ||
			!req.TimeRange.GetFrom().AsTime().Equal(from) || !req.TimeRange.GetTo().AsTime().Equal(to) || req.PageSize != newsPageSize {
			return nil, status.Error(codes.InvalidArgument, "query changed")
		}
		a := testArticle(1, to.Add(-time.Nanosecond))
		switch req.Cursor {
		case "":
			foreign := testArticle(2, from)
			foreign.Symbols = []string{"AAA@OTHR"}
			return &news.GetNewsHistoryResponse{Items: []*news.NewsItem{a, foreign}, NextCursor: "opaque/+=="}, nil
		case "opaque/+==":
			updated, other := testArticle(1, a.PublishedAt.AsTime()), testArticle(1, from)
			updated.Version, updated.Title = 2, "Исправлено"
			other.Source = "other"
			return &news.GetNewsHistoryResponse{Items: []*news.NewsItem{a, updated, a, other}}, nil
		default:
			return nil, status.Error(codes.InvalidArgument, "unexpected cursor")
		}
	}}
	rows, more, err := s.client(t).NewsHistory(t.Context(), []string{"AAA@MISX", "AAA@MISX", "SPB@US@RUSX"}, from, to)
	if err != nil || more || len(rows) != 2 || rows[0].Version != 2 || rows[0].Title != "Исправлено" ||
		rows[0].Text != "Первый абзац.\n\nВторой абзац." || rows[1].Source != "other" || !rows[1].PublishedAt.Equal(from) {
		t.Fatalf("unexpected history: %+v, more %t, %v", rows, more, err)
	}
}

func TestNewsHistoryBounds(t *testing.T) {
	from := time.Unix(100, 0)
	s := &newsServer{history: func(req *news.GetNewsHistoryRequest) (*news.GetNewsHistoryResponse, error) {
		page, _ := strconv.Atoi(req.Cursor)
		if page >= newsPages || len(req.GetFilter().GetSymbols()) != 0 {
			return nil, status.Error(codes.InvalidArgument, "unexpected page")
		}
		res := &news.GetNewsHistoryResponse{NextCursor: strconv.Itoa(page + 1)}
		for i := range newsPageSize {
			item := testArticle(int64(page*newsPageSize+i+1), from)
			item.Symbols = nil
			res.Items = append(res.Items, item)
		}
		return res, nil
	}}
	rows, more, err := s.client(t).NewsHistory(t.Context(), nil, from, from.Add(time.Hour))
	if err != nil || !more || len(rows) != newsPageSize*newsPages {
		t.Fatalf("got %d articles, more %t, %v", len(rows), more, err)
	}
}

func TestNewsInvalidQueryAndResponse(t *testing.T) {
	from := time.Unix(100, 0)
	to := from.Add(time.Hour)
	for name, damage := range map[string]func(*news.NewsItem){
		"missing source":    func(a *news.NewsItem) { a.Source = "" },
		"oversized source":  func(a *news.NewsItem) { a.Source = strings.Repeat("x", newsCodeBytes+1) },
		"oversized symbol":  func(a *news.NewsItem) { a.Symbols = []string{strings.Repeat("x", newsCodeBytes) + "@MISX"} },
		"missing version":   func(a *news.NewsItem) { a.Version = 0 },
		"missing time":      func(a *news.NewsItem) { a.PublishedAt = nil },
		"invalid time":      func(a *news.NewsItem) { a.PublishedAt.Nanos = -1 },
		"upper bound":       func(a *news.NewsItem) { a.PublishedAt = timestamppb.New(to) },
		"below lower bound": func(a *news.NewsItem) { a.PublishedAt = timestamppb.New(from.Add(-time.Nanosecond)) },
	} {
		t.Run(name, func(t *testing.T) {
			s := &newsServer{history: func(req *news.GetNewsHistoryRequest) (*news.GetNewsHistoryResponse, error) {
				a := testArticle(2, from)
				damage(a)
				return &news.GetNewsHistoryResponse{Items: []*news.NewsItem{testArticle(1, from), a}}, nil
			}}
			if rows, _, err := s.client(t).NewsHistory(t.Context(), nil, from, to); !errors.Is(err, errNews) || len(rows) != 0 {
				t.Errorf("expected no results and a data error, got %v, %v", rows, err)
			}
		})
	}
	c := (&newsServer{}).client(t)
	for _, invalid := range []string{"", "@MISX", "AAA", "AAA@", " AAA@MISX"} {
		if _, _, err := c.NewsHistory(t.Context(), []string{invalid}, from, to); !errors.Is(err, errNews) {
			t.Errorf("accepted invalid symbol %q, err %v", invalid, err)
		}
	}
	if _, _, err := c.NewsHistory(t.Context(), nil, to, from); !errors.Is(err, errNews) {
		t.Errorf("reversed span: %v", err)
	}
	if _, err := c.news.GetNews(t.Context(), &news.GetNewsRequest{}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("unexpected unary RPC allowed: %v", err)
	}
}

func TestNewsSanitizesRPCFailures(t *testing.T) {
	failure := status.Error(codes.ResourceExhausted, "sensitive message")
	s := &newsServer{
		history: func(req *news.GetNewsHistoryRequest) (*news.GetNewsHistoryResponse, error) {
			return nil, failure
		},
		stream: func(*news.SubscribeNewsRequest, grpc.ServerStreamingServer[news.SubscribeNewsResponse]) error {
			return failure
		},
	}
	c := s.client(t)
	_, _, historyErr := c.NewsHistory(t.Context(), nil, time.Unix(1, 0), time.Unix(2, 0))
	streamErr := c.SubscribeNews(t.Context(), nil, time.Time{}, func([]domain.NewsItem) error { return nil })
	for _, err := range []error{historyErr, streamErr} {
		if status.Code(err) != codes.ResourceExhausted || strings.Contains(err.Error(), "sensitive") {
			t.Errorf("RPC error not sanitized: %v", err)
		}
	}
}

func TestSubscribeNewsHeartbeatAndRetraction(t *testing.T) {
	from := time.Unix(100, 0)
	s := &newsServer{stream: func(req *news.SubscribeNewsRequest, stream grpc.ServerStreamingServer[news.SubscribeNewsResponse]) error {
		if !slices.Equal(req.GetFilter().GetSymbols(), []string{"AAA@MISX"}) || !req.From.AsTime().Equal(from) {
			return status.Error(codes.InvalidArgument, "unexpected request")
		}
		if err := stream.Send(&news.SubscribeNewsResponse{}); err != nil {
			return err
		}
		foreign := testArticle(2, from)
		foreign.Symbols = []string{"AAA@OTHR"}
		return stream.Send(&news.SubscribeNewsResponse{Items: []*news.NewsItem{
			foreign, testArticle(1, from), {Id: 1, Source: "finam", Version: 2, Deleted: true, Title: "hidden", Text: "hidden"},
			{Id: 3, Source: "finam", Version: 5, Deleted: true, Symbols: []string{"AAA@OTHR"}},
		}})
	}}
	var batches [][]domain.NewsItem
	err := s.client(t).SubscribeNews(t.Context(), []string{"AAA@MISX"}, from, func(rows []domain.NewsItem) error {
		batches = append(batches, rows)
		return nil
	})
	if !errors.Is(err, io.EOF) || len(batches) != 2 || len(batches[0]) != 0 || len(batches[1]) != 4 {
		t.Fatalf("got batches %v, %v", batches, err)
	}
	if unlinked := batches[1][0]; unlinked.ID != 2 || unlinked.Version != 1 || unlinked.Deleted ||
		unlinked.Title != "" || unlinked.Text != "" || len(unlinked.Symbols) != 0 {
		t.Errorf("unexpected payload after symbol change: %+v", unlinked)
	}
	del := batches[1][2]
	if !del.Deleted || del.ID != 1 || del.Version != 2 || del.Source != "finam" || del.Title != "" || del.Text != "" {
		t.Errorf("invalid retraction: %+v", del)
	}
	if del = batches[1][3]; !del.Deleted || del.ID != 3 || del.Version != 5 {
		t.Errorf("lost retraction after symbol change: %+v", del)
	}
}

func TestSubscribeNewsCancellation(t *testing.T) {
	stopped := make(chan struct{})
	s := &newsServer{stream: func(req *news.SubscribeNewsRequest, stream grpc.ServerStreamingServer[news.SubscribeNewsResponse]) error {
		defer close(stopped)
		if req.From != nil {
			return status.Error(codes.InvalidArgument, "unexpected backfill")
		}
		if err := stream.Send(&news.SubscribeNewsResponse{}); err != nil {
			return err
		}
		<-stream.Context().Done()
		return stream.Context().Err()
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := s.client(t).SubscribeNews(ctx, nil, time.Time{}, func([]domain.NewsItem) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("news subscription still running")
	}
}
