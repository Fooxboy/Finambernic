// Finambernic displays real account data locally. It never writes a portfolio
// snapshot or an access token to disk.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/keyfile"
	"github.com/Fooxboy/Finambernic/src/internal/platform/window"
	"github.com/Fooxboy/Finambernic/src/internal/run"
	"github.com/Fooxboy/Finambernic/src/internal/ui"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const desktop = runtime.GOOS == "windows"

func main() {
	path := ""
	if desktop {
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			path = filepath.Join(dir, "Finambernic", "private", "finam.txt")
		}
	}
	flag.StringVar(&path, "key-file", path, "путь к локальному файлу с ключом для просмотра")
	flag.Parse()
	if err := start(path); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось открыть окно Finambernic:", err)
		os.Exit(1)
	}
}

func start(path string) error {
	renderer, err := ui.New(desktop)
	if err != nil {
		return err
	}
	t := &terminal{file: path, renderer: renderer, dirty: true}
	defer t.logout()
	return window.Run(t.frame)
}

type connection struct {
	client       *finam.Client
	session      domain.Session
	labels       labels
	labelsFailed bool
	err          error
}

type terminal struct {
	file        string
	renderer    *ui.Renderer
	model       app.Model
	connect     chan connection
	cancel      context.CancelFunc
	current     connection
	feed        *run.Feed
	previews    chan preview
	stopPreview context.CancelFunc
	dirty       bool
	nextFrame   time.Time
}

func login(ctx context.Context, file string, full bool) connection {
	secret, err := keyfile.Read(file)
	if err != nil {
		return connection{err: errKeyFile}
	}
	open := finam.Open
	if desktop && full {
		open = finam.OpenForDiagnostics
	}
	c, err := open(ctx, secret)
	if err != nil {
		return connection{err: err}
	}
	session, err := c.Session(ctx)
	if err == nil && len(session.AccountIDs) == 0 {
		err = finam.ErrAccountDenied
	}
	if err != nil {
		c.Close()
		return connection{err: err}
	}
	names, labelsErr := readLabels(file)
	return connection{client: c, session: session, labels: names, labelsFailed: labelsErr != nil}
}

var errKeyFile = errors.New("key file not readable")

func (t *terminal) begin() {
	t.logout()
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan connection)
	t.cancel, t.connect = cancel, ch
	file := t.file
	go func() {
		// On Windows, inspect the key once. A trading-capable key still
		// requires explicit confirmation before reading any account.
		result := login(ctx, file, desktop)
		select {
		case ch <- result:
		case <-ctx.Done():
			if result.client != nil {
				result.client.Close()
			}
		}
	}()
}

func (t *terminal) logout() {
	t.stopPreviews()
	if t.feed != nil {
		t.feed.Close()
		t.feed = nil
	}
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.connect = nil
	if t.current.client != nil {
		t.current.client.Close()
	}
	t.current = connection{}
}

func (t *terminal) connected(r connection) {
	t.connect = nil
	m := &t.model
	m.Busy = false
	if r.err != nil {
		switch {
		case errors.Is(r.err, finam.ErrReadOnlyRequired):
			m.Error = "Нужен ключ с правом «Просмотр»."
		case errors.Is(r.err, finam.ErrAccountDenied):
			m.Error = "Для этого ключа нет доступных счетов."
		case errors.Is(r.err, errKeyFile):
			m.Error = "Не удалось прочитать файл ключа. Откройте помощь."
		case status.Code(r.err) == codes.Unauthenticated:
			m.Error = "Финам отклонил ключ. Проверьте срок действия."
		case status.Code(r.err) == codes.ResourceExhausted:
			m.Error = "Достигнут лимит запросов. Повторите позже."
		default:
			m.Error = "Финам не ответил. Проверьте время и повторите вход."
		}
		return
	}
	t.current = r
	m.FullKey = !r.session.ReadOnly
	m.LabelsFailed = r.labelsFailed
	m.Accounts = r.labels.cards(r.session.AccountIDs)
	if m.FullKey {
		m.ConfirmFull = true
		return
	}
	t.showAccounts()
}

func (t *terminal) frame(keys []window.Key) (*image.RGBA, bool) {
	now := time.Now()
	for _, key := range keys {
		t.dirty = true
		switch t.model.Handle(key) {
		case app.Quit:
			return nil, true
		case app.Login:
			t.begin()
		case app.Logout:
			t.logout()
		case app.ConfirmSession, app.UpdateAccounts:
			t.showAccounts()
		case app.OpenAccount:
			t.stopPreviews()
			if t.feed != nil {
				t.feed.Close()
			}
			id := t.current.session.AccountIDs[t.model.Account]
			t.feed = run.Start(context.Background(), t.current.client, id, finam.Watch)
		case app.LeaveAccount:
			if t.feed != nil {
				t.feed.Close()
				t.feed = nil
			}
			t.showAccounts()
		}
	}
	select {
	case result := <-t.connect:
		t.connected(result)
		t.dirty = true
	default:
	}
	t.updatePreviews()
	if t.feed != nil && t.feed.Poll(&t.model, now) {
		t.dirty = true
	}
	animating := t.model.Busy
	if t.model.Page == app.Accounts {
		for _, card := range t.model.Accounts {
			animating = animating || card.Loading
		}
	}
	if animating && !t.model.Help && !t.model.ConfirmLogout && !now.Before(t.nextFrame) {
		t.model.Spinner = (t.model.Spinner + 1) % 16
		t.dirty = true
	}
	if !t.dirty || len(keys) == 0 && now.Before(t.nextFrame) {
		return nil, false
	}
	t.dirty = false
	t.nextFrame = now.Add(125 * time.Millisecond)
	return t.renderer.Draw(&t.model), false
}
