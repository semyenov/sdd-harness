package store

import (
	"context"
	"sort"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func actorWithoutSecret(a Actor) Actor {
	a.TokenHash = ""
	return a
}

func (m *MemoryStore) countActiveAdminsLocked() int {
	count := 0
	for _, a := range m.actors {
		if a.Active && a.Role == contracts.RoleAdmin {
			count++
		}
	}
	return count
}

func (m *MemoryStore) deleteWebSessionsForActorLocked(actorID string) int64 {
	var deleted int64
	for sessID, ws := range m.webSessions {
		if ws.session.ActorID == actorID {
			delete(m.webSessions, sessID)
			deleted++
		}
	}
	return deleted
}

// ListAllActors возвращает всех акторов (активных и деактивированных) без token_hash.
func (m *MemoryStore) ListAllActors(_ context.Context) ([]Actor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Actor, 0, len(m.actors))
	for _, a := range m.actors {
		out = append(out, actorWithoutSecret(a))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// CreateActor создает нового активного актора в MemoryStore с проверкой уникальности ID и token_hash.
func (m *MemoryStore) CreateActor(_ context.Context, rawID, rawName string, role contracts.Role, rawTokenHash string) (*Actor, error) {
	id, err := ValidateActorID(rawID)
	if err != nil {
		return nil, err
	}
	name, err := ValidateActorName(rawName)
	if err != nil {
		return nil, err
	}
	if !IsValidActorRole(role) {
		return nil, ErrInvalidActor
	}
	tokenHash, err := ValidateTokenHash(rawTokenHash)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.actors[id]; exists {
		return nil, ErrActorAlreadyExists
	}
	for _, existing := range m.actors {
		if existing.TokenHash == tokenHash {
			return nil, ErrActorAlreadyExists
		}
	}
	a := Actor{
		ID:        id,
		Name:      name,
		Role:      role,
		TokenHash: tokenHash,
		Active:    true,
		CreatedAt: m.nowUTC(),
	}
	m.actors[id] = a
	pub := actorWithoutSecret(a)
	return &pub, nil
}

// UpdateActorRole изменяет роль актора с защитой последнего активного администратора.
func (m *MemoryStore) UpdateActorRole(_ context.Context, rawID string, role contracts.Role) (*Actor, error) {
	id := strings.TrimSpace(rawID)
	if id == "" || !IsValidActorRole(role) {
		return nil, ErrInvalidActor
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.actors[id]
	if !ok {
		return nil, ErrNotFound
	}
	if a.Active && a.Role == contracts.RoleAdmin && role != contracts.RoleAdmin && m.countActiveAdminsLocked() <= 1 {
		return nil, ErrLastActiveAdmin
	}
	a.Role = role
	m.actors[id] = a
	pub := actorWithoutSecret(a)
	return &pub, nil
}

// SetActorActive активирует или деактивирует актора; при деактивации защищает последнего
// активного администратора и атомарно удаляет web_sessions актора.
func (m *MemoryStore) SetActorActive(_ context.Context, rawID string, active bool) (*Actor, int64, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return nil, 0, ErrInvalidActor
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.actors[id]
	if !ok {
		return nil, 0, ErrNotFound
	}
	if !active && a.Active && a.Role == contracts.RoleAdmin && m.countActiveAdminsLocked() <= 1 {
		return nil, 0, ErrLastActiveAdmin
	}
	a.Active = active
	m.actors[id] = a

	var revoked int64
	if !active {
		revoked = m.deleteWebSessionsForActorLocked(id)
	}
	pub := actorWithoutSecret(a)
	return &pub, revoked, nil
}

// RotateActorToken атомарно заменяет token_hash актора и удаляет все его web_sessions.
func (m *MemoryStore) RotateActorToken(_ context.Context, rawID, rawTokenHash string) (*Actor, int64, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return nil, 0, ErrInvalidActor
	}
	tokenHash, err := ValidateTokenHash(rawTokenHash)
	if err != nil {
		return nil, 0, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.actors[id]
	if !ok {
		return nil, 0, ErrNotFound
	}
	for otherID, other := range m.actors {
		if otherID != id && other.TokenHash == tokenHash {
			return nil, 0, ErrConflict
		}
	}
	a.TokenHash = tokenHash
	m.actors[id] = a
	revoked := m.deleteWebSessionsForActorLocked(id)
	pub := actorWithoutSecret(a)
	return &pub, revoked, nil
}
