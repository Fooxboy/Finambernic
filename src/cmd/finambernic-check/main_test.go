package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestReadKey(t *testing.T) {
	const marker = "synthetic-token"
	limit := strings.Repeat("x", 4096)
	for _, tt := range []struct {
		name, content, want string
	}{
		{"plain", marker, marker},
		{"utf8-bom-and-crlf", "\ufeff" + marker + "\r\n", marker},
		{"surrounding-space", " \t" + marker + "\n", marker},
		{"size-limit", limit, limit},
		{"too-large-before-trimming", limit + "\n", ""},
		{"empty", "", ""},
		{"bom-only", "\ufeff \r\n", ""},
		{"two-lines", marker + "\r\nother", ""},
		{"embedded-space", marker + " other", ""},
		{"embedded-tab", marker + "\tother", ""},
		{"nul", marker + "\x00", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "synthetic-file")
			if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := readKey(path)
			if got != tt.want || (err != nil) != (tt.want == "") {
				t.Fatalf("unexpected key result: length %d, error present %t", len(got), err != nil)
			}
			if err != nil && strings.Contains(err.Error(), marker) {
				t.Error("key contents exposed in error")
			}
		})
	}
	path := filepath.Join(t.TempDir(), "missing-file")
	if got, err := readKey(path); err == nil || got != "" || strings.Contains(err.Error(), "missing-file") {
		t.Error("missing key file should fail without exposing its path")
	}
}

func TestSelectAccounts(t *testing.T) {
	ids := []string{"test-first", "test-second"}
	for _, tt := range []struct {
		name, choice string
		ids, want    []string
		wantErr      bool
	}{
		{"market-without-accounts", "market", nil, nil, false},
		{"market-ignores-accounts", "market", ids, nil, false},
		{"no-accounts", "", nil, nil, true},
		{"all-without-accounts", "all", nil, nil, true},
		{"sole-account", "", ids[:1], []string{"test-first"}, false},
		{"ambiguous-default", "", ids, nil, true},
		{"all", "all", ids, []string{"test-first", "test-second"}, false},
		{"first", "1", ids, []string{"test-first"}, false},
		{"last", "2", ids, []string{"test-second"}, false},
		{"zero", "0", ids, nil, true},
		{"negative", "-1", ids, nil, true},
		{"past-last", "3", ids, nil, true},
		{"account-id-is-not-index", "test-first", ids, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := selectAccounts(tt.ids, tt.choice)
			if (err != nil) != tt.wantErr || !slices.Equal(got, tt.want) {
				t.Fatalf("selected %v, error %v", got, err)
			}
			if err != nil && strings.Contains(err.Error(), "test-") {
				t.Error("account ID exposed in error")
			}
		})
	}
}

func TestCheckBars(t *testing.T) {
	first := domain.Candle{
		Timestamp: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Open:      new(domain.Decimal("0")), High: new(domain.Decimal("1")),
		Low: new(domain.Decimal("-1")), Close: new(domain.Decimal("0")),
	}
	next := first
	next.Timestamp = first.Timestamp.Add(5 * time.Minute)
	for _, tt := range []struct {
		name    string
		bars    []domain.Candle
		wantErr bool
	}{
		{"empty", nil, true},
		{"single-without-volume", []domain.Candle{first}, false},
		{"ordered", []domain.Candle{first, next}, false},
		{"duplicate", []domain.Candle{first, next, next}, true},
		{"reversed", []domain.Candle{next, first}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkBars(tt.bars); (err != nil) != tt.wantErr {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
	for _, field := range []string{"open", "high", "low", "close"} {
		t.Run("missing-"+field, func(t *testing.T) {
			partial := next
			switch field {
			case "open":
				partial.Open = nil
			case "high":
				partial.High = nil
			case "low":
				partial.Low = nil
			case "close":
				partial.Close = nil
			}
			if err := checkBars([]domain.Candle{first, partial}); err == nil {
				t.Error("accepted incomplete candle")
			}
		})
	}
}
