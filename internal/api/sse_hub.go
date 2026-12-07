package api

import (
	"context"
	"sync"
)

// sseActorHub отслеживает активные SSE-потоки GET /api/v1/events по actor_id
// для немедленного разрыва соединений при деактивации актора или ротации токена.
type sseActorHub struct {
	mu    sync.Mutex
	conns map[string]map[uint64]context.CancelFunc
	next  uint64
}

func newSSEActorHub() *sseActorHub {
	return &sseActorHub{
		conns: make(map[string]map[uint64]context.CancelFunc),
	}
}

// Register регистрирует активный SSE-поток актора и возвращает дочерний контекст
// вместе с идемпотентной функцией отписки.
func (h *sseActorHub) Register(actorID string, parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	h.mu.Lock()
	h.next++
	connID := h.next
	bucket := h.conns[actorID]
	if bucket == nil {
		bucket = make(map[uint64]context.CancelFunc)
		h.conns[actorID] = bucket
	}
	bucket[connID] = cancel
	h.mu.Unlock()

	var once sync.Once
	unregister := func() {
		once.Do(func() {
			h.mu.Lock()
			if b := h.conns[actorID]; b != nil {
				delete(b, connID)
				if len(b) == 0 {
					delete(h.conns, actorID)
				}
			}
			h.mu.Unlock()
			cancel()
		})
	}
	return ctx, unregister
}

// DisconnectActor немедленно отменяет контексты всех активных SSE-потоков указанного актора.
func (h *sseActorHub) DisconnectActor(actorID string) int {
	if h == nil || actorID == "" {
		return 0
	}
	h.mu.Lock()
	bucket := h.conns[actorID]
	delete(h.conns, actorID)
	cancels := make([]context.CancelFunc, 0, len(bucket))
	for _, cancel := range bucket {
		cancels = append(cancels, cancel)
	}
	h.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	return len(cancels)
}

// ActiveCount возвращает число активных SSE-подключений для actorID.
func (h *sseActorHub) ActiveCount(actorID string) int {
	if h == nil || actorID == "" {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns[actorID])
}
