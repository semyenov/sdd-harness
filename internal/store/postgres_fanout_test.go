package store

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestPGEventFanoutLazyStartAndMultipleSubscribers(t *testing.T) {
	var starts atomic.Int32
	emitCh := make(chan int64, 16)
	startedCh := make(chan struct{}, 1)

	f := newPGEventFanoutWithListener(func(ctx context.Context, emit func(int64)) error {
		starts.Add(1)
		select {
		case startedCh <- struct{}{}:
		default:
		}
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case seq := <-emitCh:
				emit(seq)
			}
		}
	})
	defer f.Close()

	if starts.Load() != 0 {
		t.Fatalf("expected lazy start (0 starts before first subscribe), got %d", starts.Load())
	}

	ch1, unsub1, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe 1: %v", err)
	}
	defer unsub1()

	ch2, unsub2, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe 2: %v", err)
	}
	defer unsub2()

	ch3, unsub3, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe 3: %v", err)
	}
	defer unsub3()

	select {
	case <-startedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not start")
	}

	if got := starts.Load(); got != 1 {
		t.Fatalf("expected exactly 1 listener start for 3 subscribers, got %d", got)
	}

	want := []int64{10, 20, 30}
	for _, seq := range want {
		emitCh <- seq
	}

	for idx, ch := range []<-chan int64{ch1, ch2, ch3} {
		for _, w := range want {
			select {
			case got := <-ch:
				if got != w {
					t.Fatalf("sub %d: got %d, want %d", idx+1, got, w)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("sub %d: timed out waiting for %d", idx+1, w)
			}
		}
	}
}

func TestPGEventFanoutContextCancelAndUnsubscribe(t *testing.T) {
	emitCh := make(chan int64, 16)
	f := newPGEventFanoutWithListener(func(ctx context.Context, emit func(int64)) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case seq := <-emitCh:
				emit(seq)
			}
		}
	})
	defer f.Close()

	ctx1, cancel1 := context.WithCancel(context.Background())
	ch1, _, err := f.Subscribe(ctx1)
	if err != nil {
		t.Fatalf("subscribe 1: %v", err)
	}
	ch2, unsub2, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe 2: %v", err)
	}

	cancel1()
	select {
	case _, ok := <-ch1:
		if ok {
			t.Fatal("expected ch1 to be closed after context cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ch1 close")
	}

	emitCh <- 99
	select {
	case got := <-ch2:
		if got != 99 {
			t.Fatalf("ch2 got %d, want 99", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ch2 event")
	}

	unsub2()
	unsub2() // idempotent
	select {
	case _, ok := <-ch2:
		if ok {
			t.Fatal("expected ch2 to be closed after unsub2")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ch2 close")
	}
}

func TestPGEventFanoutNonBlockingSlowSubscriber(t *testing.T) {
	emitCh := make(chan int64, 32)
	f := newPGEventFanoutWithListener(func(ctx context.Context, emit func(int64)) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case seq := <-emitCh:
				emit(seq)
			}
		}
	})
	f.bufSize = 2
	defer f.Close()

	slowCh, unsubSlow, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe slow: %v", err)
	}
	defer unsubSlow()

	fastCh, unsubFast, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe fast: %v", err)
	}
	defer unsubFast()

	const total = 10
	for i := int64(1); i <= total; i++ {
		emitCh <- i
		select {
		case got := <-fastCh:
			if got != i {
				t.Fatalf("fast subscriber got %d, want %d", got, i)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("fast subscriber blocked/timed out on event %d", i)
		}
	}
	if len(slowCh) != 2 {
		t.Fatalf("expected slow subscriber buffer to hold 2 events, got %d", len(slowCh))
	}
}

func TestPGEventFanoutReconnectBackoff(t *testing.T) {
	var attempts atomic.Int32
	f := newPGEventFanoutWithListener(func(ctx context.Context, emit func(int64)) error {
		n := attempts.Add(1)
		if n < 3 {
			return errors.New("simulated disconnect")
		}
		emit(42)
		<-ctx.Done()
		return ctx.Err()
	})
	f.backoffInitial = 5 * time.Millisecond
	f.backoffMax = 20 * time.Millisecond
	defer f.Close()

	ch, unsub, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer unsub()

	select {
	case got := <-ch:
		if got != 42 {
			t.Fatalf("got %d, want 42", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for event after reconnect (attempts=%d)", attempts.Load())
	}
	if attempts.Load() < 3 {
		t.Fatalf("expected at least 3 attempts, got %d", attempts.Load())
	}
}

func TestPGEventFanoutClose(t *testing.T) {
	f := newPGEventFanoutWithListener(func(ctx context.Context, _ func(int64)) error {
		<-ctx.Done()
		return ctx.Err()
	})

	ch1, _, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe 1: %v", err)
	}
	ch2, _, err := f.Subscribe(context.Background())
	if err != nil {
		t.Fatalf("subscribe 2: %v", err)
	}

	f.Close()
	f.Close() // idempotent

	for idx, ch := range []<-chan int64{ch1, ch2} {
		select {
		case _, ok := <-ch:
			if ok {
				t.Fatalf("expected ch%d closed after broker Close()", idx+1)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for ch%d close", idx+1)
		}
	}

	if _, _, err := f.Subscribe(context.Background()); err == nil {
		t.Fatal("expected error subscribing to closed fanout")
	}
}
