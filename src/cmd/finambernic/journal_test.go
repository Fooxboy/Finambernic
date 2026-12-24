package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func testJournal(t *testing.T) journal {
	t.Helper()
	return journalFor(filepath.Join(t.TempDir(), "test-config"))
}

func journalEntries(t *testing.T, j journal, account string, n int) []order.State {
	t.Helper()
	rows, err := j.pending(account)
	if err != nil || len(rows) != n {
		t.Fatalf("pending entries: got %d, want %d, err=%v", len(rows), n, err)
	}
	return rows
}

func TestJournalRestartAndAccountIsolation(t *testing.T) {
	dir := t.TempDir()
	j := journalFor(filepath.Join(dir, "config"))
	s := sampleState()
	s.AccountID, s.ID = "private-account-id", ""
	journalEntries(t, j, s.AccountID, 0)
	if err := j.record(s); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(j.path(s))
	if err != nil || bytes.Contains(data, []byte(s.AccountID)) || strings.Contains(j.path(s), s.AccountID) {
		t.Fatal("account identity exposed in file or path")
	}
	reopened := journalFor(filepath.Join(dir, "config"))
	want := s
	want.Uncertain = true
	if got := journalEntries(t, reopened, s.AccountID, 1)[0]; got != want {
		t.Fatal("intent changed across restart")
	}
	other := s
	other.AccountID = "second"
	journalEntries(t, reopened, other.AccountID, 0)
	if err := reopened.record(other); err != nil {
		t.Fatal(err)
	}
	if err := reopened.clear(s); err != nil {
		t.Fatal(err)
	}
	if err := reopened.clear(s); err != nil {
		t.Fatal("clearing an absent record should be idempotent")
	}
	journalEntries(t, j, s.AccountID, 0)
	journalEntries(t, j, other.AccountID, 1)
}

func TestJournalDuplicateAndStaleClear(t *testing.T) {
	j := testJournal(t)
	placement := sampleState()
	placement.ID = ""
	if err := j.record(placement); err != nil {
		t.Fatal(err)
	}
	next := placement
	next.ClientID = "second-client"
	next.Quantity = "30"
	if j.record(next) == nil || !errors.Is(j.clear(next), errJournal) {
		t.Fatal("duplicate replaced or cleared existing entry")
	}
	newer := placement
	newer.At = newer.At.Add(time.Nanosecond)
	if !errors.Is(j.clear(newer), errJournal) {
		t.Fatal("cleared another generation of the record")
	}
	if saved := journalEntries(t, j, "first", 1)[0]; saved.ClientID != placement.ClientID || saved.Quantity != "20" {
		t.Fatal("original changed")
	}
	cancel := sampleState()
	if err := j.record(cancel); err != nil {
		t.Fatal(err)
	}
	other := cancel
	other.ClientID = "other"
	if j.record(other) == nil {
		t.Fatal("same broker ID canceled twice")
	}
	other.ID = "ord2"
	if err := j.record(other); err != nil {
		t.Fatal(err)
	}
	next.Side = order.Sell
	if err := j.record(next); err != nil {
		t.Fatal(err)
	}
	journalEntries(t, j, "first", 4)
}

func TestJournalExclusiveClaim(t *testing.T) {
	j := testJournal(t)
	s := sampleState()
	s.ID = ""
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if j.record(s) == nil {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatal("expected exactly one durable claim")
	}
	journalEntries(t, j, "first", 1)
}

func TestJournalRejectsUnreadableIntents(t *testing.T) {
	j := testJournal(t)
	for _, edit := range []func(*order.State){
		func(s *order.State) { s.AccountID = "" },
		func(s *order.State) { s.Symbol = "" },
		func(s *order.State) { s.At = time.Time{} },
		func(s *order.State) { s.ID, s.ClientID = "", "" },
		func(s *order.State) { s.Symbol = strings.Repeat("S", 8192) },
	} {
		s := sampleState()
		edit(&s)
		if !errors.Is(j.record(s), errJournal) {
			t.Fatal("recorded an unreadable intent")
		}
	}
	journalEntries(t, j, "first", 0)
	if _, err := j.pending(""); !errors.Is(err, errJournal) {
		t.Fatal("empty account accepted")
	}
	if err := j.clear(order.State{}); !errors.Is(err, errJournal) {
		t.Fatal("empty identity accepted")
	}
}

func TestJournalCorruptionIsNotAnEmptyBook(t *testing.T) {
	for _, kind := range []string{"malformed", "wrong filename", "unexpected account", "not uncertain", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			j := testJournal(t)
			s := sampleState()
			if err := j.record(s); err != nil {
				t.Fatal(err)
			}
			path := j.path(s)
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "malformed":
				raw = []byte("{")
			case "wrong filename":
				path = filepath.Join(j.folder("first"), "misplaced.json")
			case "unexpected account":
				raw = bytes.Replace(raw, []byte(`"AccountID":""`), []byte(`"AccountID":"second"`), 1)
			case "not uncertain":
				raw = bytes.Replace(raw, []byte(`"Uncertain":true`), []byte(`"Uncertain":false`), 1)
			case "oversized":
				raw = append(raw, bytes.Repeat([]byte{' '}, 8193)...)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if rows, err := j.pending("first"); !errors.Is(err, errJournal) || rows != nil {
				t.Fatal("corrupt journal accepted")
			}
			if kind != "wrong filename" && !errors.Is(j.clear(s), errJournal) {
				t.Fatal("corrupt entry removed")
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal("evidence of an unknown result lost")
			}
		})
	}
}

func TestJournalClearFailurePreservesUncertainty(t *testing.T) {
	j, src := testJournal(t), sampleTrader()
	src.onWrite = func() {
		s := journalEntries(t, j, "first", 1)[0]
		if err := os.WriteFile(j.path(s), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := submit(t.Context(), src, j, "first", reviewTicket(t, src))
	if len(src.placed) != 1 || r.notSent || !r.state.Uncertain || r.message == "" {
		t.Fatal("journal failure was reported as safe to resend")
	}
}
