package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/store/dbgen"
)

const (
	defaultFanoutBuffer         = 64
	defaultFanoutBackoffInitial = 100 * time.Millisecond
	defaultFanoutBackoffMax     = 10 * time.Second
)

// pgEventFanout мультиплексирует PostgreSQL LISTEN/NOTIFY по каналу sdd_events
// через одно выделенное соединение на PGStore вместо удержания соединения из pgxpool на каждого подписчика.
type pgEventFanout struct {
	mu             sync.Mutex
	started        bool
	closed         bool
	subs           map[uint64]chan int64
	nextID         uint64
	cancel         context.CancelFunc
	done           chan struct{}
	listenFn       func(ctx context.Context, emit func(int64)) error
	bufSize        int
	backoffInitial time.Duration
	backoffMax     time.Duration
}

func newPGEventFanout(pool *pgxpool.Pool) *pgEventFanout {
	return newPGEventFanoutWithListener(func(ctx context.Context, emit func(int64)) error {
		if pool == nil {
			return errors.New("pgx pool is nil")
		}
		cfg := pool.Config()
		if cfg == nil || cfg.ConnConfig == nil {
			return errors.New("pgx pool conn config unavailable")
		}
		conn, err := pgx.ConnectConfig(ctx, cfg.ConnConfig.Copy())
		if err != nil {
			return fmt.Errorf("connect listen conn: %w", err)
		}
		defer func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = conn.Close(closeCtx)
		}()

		if err := dbgen.New(conn).ListenSDDEvents(ctx); err != nil {
			return fmt.Errorf("listen sdd_events: %w", err)
		}
		for {
			notif, err := conn.WaitForNotification(ctx)
			if err != nil {
				return err
			}
			seq, parseErr := strconv.ParseInt(notif.Payload, 10, 64)
			if parseErr != nil {
				continue
			}
			emit(seq)
		}
	})
}

func newPGEventFanoutWithListener(listenFn func(ctx context.Context, emit func(int64)) error) *pgEventFanout {
	return &pgEventFanout{
		subs:           make(map[uint64]chan int64),
		listenFn:       listenFn,
		bufSize:        defaultFanoutBuffer,
		backoffInitial: defaultFanoutBackoffInitial,
		backoffMax:     defaultFanoutBackoffMax,
	}
}

func (f *pgEventFanout) Subscribe(ctx context.Context) (<-chan int64, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil, nil, errors.New("event fanout closed")
	}
	if !f.started {
		f.started = true
		runCtx, cancel := context.WithCancel(context.Background())
		f.cancel = cancel
		f.done = make(chan struct{})
		go f.run(runCtx)
	}
	id := f.nextID
	f.nextID++
	bufSize := f.bufSize
	if bufSize <= 0 {
		bufSize = defaultFanoutBuffer
	}
	ch := make(chan int64, bufSize)
	f.subs[id] = ch
	f.mu.Unlock()

	unsubDone := make(chan struct{})
	var once sync.Once
	unsub := func() {
		once.Do(func() {
			close(unsubDone)
			f.unsubscribe(id)
		})
	}

	go func() {
		select {
		case <-ctx.Done():
			unsub()
		case <-unsubDone:
		}
	}()

	return ch, unsub, nil
}

func (f *pgEventFanout) unsubscribe(id uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ch, ok := f.subs[id]; ok {
		delete(f.subs, id)
		close(ch)
	}
}

func (f *pgEventFanout) broadcast(seq int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ch := range f.subs {
		select {
		case ch <- seq:
		default:
			// Медленный подписчик не должен блокировать брокер и остальных подписчиков.
		}
	}
}

func (f *pgEventFanout) run(ctx context.Context) {
	defer close(f.done)

	backoff := f.backoffInitial
	if backoff <= 0 {
		backoff = defaultFanoutBackoffInitial
	}
	maxBackoff := f.backoffMax
	if maxBackoff < backoff {
		maxBackoff = backoff
	}

	for {
		if ctx.Err() != nil {
			return
		}
		gotEvent := false
		_ = f.listenFn(ctx, func(seq int64) {
			gotEvent = true
			f.broadcast(seq)
		})
		if ctx.Err() != nil {
			return
		}
		if gotEvent {
			backoff = f.backoffInitial
			if backoff <= 0 {
				backoff = defaultFanoutBackoffInitial
			}
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (f *pgEventFanout) Close() {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	cancel := f.cancel
	done := f.done
	for id, ch := range f.subs {
		delete(f.subs, id)
		close(ch)
	}
	f.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
