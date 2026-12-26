package run

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/keyfile"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/grpc/status"
)

// Explicit opt-in only. Exercise the real read path without printing account
// IDs, symbols, balances, broker messages or credentials.
func TestCalendarLive(t *testing.T) {
	path := os.Getenv("FINAMBERNIC_TEST_CALENDAR_KEY_FILE")
	if path == "" {
		t.Skip("live calendar test disabled")
	}
	key, err := keyfile.Read(path)
	if err != nil {
		t.Fatal("calendar test key unavailable")
	}
	client, err := finam.Open(t.Context(), key)
	if err != nil {
		t.Fatal("calendar authentication failed", status.Code(err))
	}
	defer client.Close()
	session, err := client.Session(t.Context())
	if err != nil || len(session.AccountIDs) == 0 {
		t.Fatal("no accounts available", status.Code(err))
	}
	for i, id := range session.AccountIDs {
		account, err := client.GetAccount(t.Context(), id)
		if err != nil {
			t.Errorf("account %d: snapshot failed (%s)", i+1, status.Code(err))
			continue
		}
		f := Feed{id: id, slots: make(chan struct{}, 2)}
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		result := f.readCalendar(ctx, client, portfolio.Build(account, nil).Rows)
		cancel()
		if result.failure != "" || result.forecastProblem != "" || result.actualProblem != "" {
			t.Errorf("account %d: %s %s %s", i+1, result.failure, result.forecastProblem, result.actualProblem)
		}
		var view app.CalendarView
		view.Apply(result.at, result.rows, result.events, result.tx, result.forecastProblem, result.actualProblem)
		if view.Month.IsZero() || len(result.events) > 0 && len(view.Rows) == 0 {
			t.Errorf("account %d: calendar model incomplete", i+1)
		}
		t.Logf("account %d: %d upcoming events", i+1, len(result.events))
	}
}
