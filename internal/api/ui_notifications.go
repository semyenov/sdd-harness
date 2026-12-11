package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	defaultNotificationReadTTL              = 7 * 24 * time.Hour
	defaultMaxNotificationReadActors        = 10000
	defaultMaxNotificationReadItemsPerActor = 1000
)

// uiNotificationReadStore хранит прочитанные уведомления по actor_id -> item_id
// с ограничением числа акторов, записей на актора и TTL-эвикцией.
type uiNotificationReadStore struct {
	mu               sync.RWMutex
	read             map[string]map[string]time.Time
	actorLastAccess  map[string]time.Time
	ttl              time.Duration
	maxActors        int
	maxItemsPerActor int
	now              func() time.Time
}

func newUINotificationReadStore() *uiNotificationReadStore {
	return newUINotificationReadStoreWithLimits(
		defaultNotificationReadTTL,
		defaultMaxNotificationReadActors,
		defaultMaxNotificationReadItemsPerActor,
		func() time.Time { return time.Now().UTC() },
	)
}

func newUINotificationReadStoreWithLimits(ttl time.Duration, maxActors, maxItemsPerActor int, nowFn func() time.Time) *uiNotificationReadStore {
	if ttl <= 0 {
		ttl = defaultNotificationReadTTL
	}
	if maxActors <= 0 {
		maxActors = defaultMaxNotificationReadActors
	}
	if maxItemsPerActor <= 0 {
		maxItemsPerActor = defaultMaxNotificationReadItemsPerActor
	}
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	return &uiNotificationReadStore{
		read:             make(map[string]map[string]time.Time),
		actorLastAccess:  make(map[string]time.Time),
		ttl:              ttl,
		maxActors:        maxActors,
		maxItemsPerActor: maxItemsPerActor,
		now:              nowFn,
	}
}

func (s *uiNotificationReadStore) IsRead(actorID, itemID string) bool {
	if s == nil || actorID == "" || itemID == "" {
		return false
	}
	now := s.now()
	s.mu.RLock()
	defer s.mu.RUnlock()
	m := s.read[actorID]
	if m == nil {
		return false
	}
	ts, ok := m[itemID]
	if !ok {
		return false
	}
	return now.Sub(ts) <= s.ttl
}

func (s *uiNotificationReadStore) MarkRead(actorID string, itemIDs ...string) {
	if s == nil || actorID == "" || len(itemIDs) == 0 {
		return
	}
	cleanIDs := make([]string, 0, len(itemIDs))
	for _, id := range itemIDs {
		if id = strings.TrimSpace(id); id != "" {
			cleanIDs = append(cleanIDs, id)
		}
	}
	if len(cleanIDs) == 0 {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	m := s.read[actorID]
	if m == nil {
		if len(s.read) >= s.maxActors {
			s.evictActorsLocked(now)
		}
		m = make(map[string]time.Time, min(len(cleanIDs), s.maxItemsPerActor))
		s.read[actorID] = m
	} else {
		for id, ts := range m {
			if now.Sub(ts) > s.ttl {
				delete(m, id)
			}
		}
	}
	for _, id := range cleanIDs {
		m[id] = now
	}
	s.actorLastAccess[actorID] = now

	for len(m) > s.maxItemsPerActor {
		oldestID := ""
		var oldestTS time.Time
		for id, ts := range m {
			if oldestID == "" || ts.Before(oldestTS) || (ts.Equal(oldestTS) && id < oldestID) {
				oldestID = id
				oldestTS = ts
			}
		}
		if oldestID == "" {
			break
		}
		delete(m, oldestID)
	}
}

func (s *uiNotificationReadStore) evictActorsLocked(now time.Time) {
	// Сначала удаляем акторов, у которых все записи истекли по TTL.
	for aid, m := range s.read {
		for id, ts := range m {
			if now.Sub(ts) > s.ttl {
				delete(m, id)
			}
		}
		if len(m) == 0 {
			delete(s.read, aid)
			delete(s.actorLastAccess, aid)
		}
	}
	// Если лимит все еще достигнут, вытесняем наименее активных акторов.
	for len(s.read) >= s.maxActors {
		oldestActor := ""
		var oldestTS time.Time
		for aid := range s.read {
			ts := s.actorLastAccess[aid]
			if oldestActor == "" || ts.Before(oldestTS) || (ts.Equal(oldestTS) && aid < oldestActor) {
				oldestActor = aid
				oldestTS = ts
			}
		}
		if oldestActor == "" {
			break
		}
		delete(s.read, oldestActor)
		delete(s.actorLastAccess, oldestActor)
	}
}

// UINotificationsInput описывает параметры запроса GET /api/v1/ui/notifications.
type UINotificationsInput struct {
	Unread bool   `query:"unread" default:"true" doc:"Показывать только непрочитанные уведомления (по умолчанию true)"`
	Limit  int    `query:"limit" default:"20" doc:"Максимум элементов в ответе (1..50, по умолчанию 20)"`
	Repo   string `query:"repo" doc:"Фильтр активного репозитория или проекта (org/repo или project:<ns>)"`
}

// UINotificationItem представляет один элемент в центре уведомлений в шапке.
type UINotificationItem struct {
	ID        string    `json:"id"`
	ItemType  string    `json:"item_type"`
	Tier      string    `json:"tier"`
	TierLabel string    `json:"tier_label"`
	Title     string    `json:"title"`
	Subtitle  string    `json:"subtitle,omitempty"`
	Href      string    `json:"href"`
	TaskLabel string    `json:"task_label,omitempty"`
	Read      bool      `json:"read"`
	UpdatedAt time.Time `json:"updated_at"`
}

// UINotificationsBody содержит счетчик непрочитанных и список уведомлений.
type UINotificationsBody struct {
	UnreadCount int                  `json:"unread_count"`
	Items       []UINotificationItem `json:"items"`
}

// UINotificationsOutput описывает HTTP-ответ GET /api/v1/ui/notifications.
type UINotificationsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         UINotificationsBody
}

// UINotificationMarkReadInput описывает параметры POST /api/v1/ui/notifications/{id}/read.
type UINotificationMarkReadInput struct {
	ID string `path:"id" minLength:"1" maxLength:"256"`
}

// UINotificationActionBody содержит результат отметки о прочтении.
type UINotificationActionBody struct {
	OK          bool `json:"ok"`
	UnreadCount int  `json:"unread_count"`
}

// UINotificationActionOutput описывает HTTP-ответ POST /api/v1/ui/notifications/{id}/read и read-all.
type UINotificationActionOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         UINotificationActionBody
}

func normalizeNotificationTier(gate string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(gate)) {
	case store.GateLevelL3:
		return store.GateLevelL3, true
	case store.GateLevelL2:
		return store.GateLevelL2, true
	case store.GateLevelL1:
		return store.GateLevelL1, true
	case store.GateLevelL0:
		return "", false
	default:
		// Элементы без явного уровня (например, открытые handoff/review) относим к L1.
		return store.GateLevelL1, true
	}
}

func buildUINotifications(
	ctx context.Context,
	repo store.Repository,
	actor *store.Actor,
	readStore *uiNotificationReadStore,
	unreadOnly bool,
	limit int,
	activeScopeOpt ...string,
) (UINotificationsBody, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	inboxItems, err := buildUnifiedInbox(ctx, repo, actor, "mine", "", "", "", 100)
	if err != nil {
		return UINotificationsBody{}, err
	}
	activeScope := ""
	if len(activeScopeOpt) > 0 {
		activeScope = normalizeRepoFilter(activeScopeOpt[0])
	}
	var scopeResolver *repoScopeResolver
	if activeScope != "" {
		scopeResolver = newRepoScopeResolver(ctx, repo)
	}
	out := UINotificationsBody{
		Items: make([]UINotificationItem, 0, min(limit, len(inboxItems))),
	}
	for _, it := range inboxItems {
		if scopeResolver != nil && !scopeResolver.MatchesInboxItem(it, activeScope) {
			continue
		}
		tier, ok := normalizeNotificationTier(it.GateLevel)
		if !ok {
			continue
		}
		isRead := readStore.IsRead(actor.ID, it.ID)
		if !isRead {
			out.UnreadCount++
		}
		if unreadOnly && isRead {
			continue
		}
		if len(out.Items) >= limit {
			continue
		}
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = it.ID
		}
		href := strings.TrimSpace(it.URLPath)
		if href == "" {
			href = "/inbox"
		}
		out.Items = append(out.Items, UINotificationItem{
			ID:        it.ID,
			ItemType:  it.ItemType,
			Tier:      tier,
			TierLabel: gateLevelLabel(tier),
			Title:     title,
			Subtitle:  strings.TrimSpace(it.Subtitle),
			Href:      href,
			TaskLabel: strings.TrimSpace(it.TaskLabel),
			Read:      isRead,
			UpdatedAt: it.UpdatedAt,
		})
	}
	return out, nil
}

func registerUINotificationRoutes(api huma.API, deps Dependencies, readStore *uiNotificationReadStore) {
	if readStore == nil {
		readStore = newUINotificationReadStore()
	}

	huma.Register(api, huma.Operation{
		OperationID: "ui-list-notifications",
		Method:      http.MethodGet,
		Path:        "/api/v1/ui/notifications",
		Summary:     "List unread L1/L2/L3 notifications for the header Notification Center",
	}, func(ctx context.Context, in *UINotificationsInput) (*UINotificationsOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		activeScope := activeRepoFromCtx(ctx)
		if strings.TrimSpace(in.Repo) != "" {
			activeScope = normalizeRepoFilter(in.Repo)
		}
		body, err := buildUINotifications(ctx, deps.Repo, actor, readStore, in.Unread, in.Limit, activeScope)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to load notifications")
		}
		return &UINotificationsOutput{
			CacheControl: "no-store",
			Body:         body,
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "ui-mark-notification-read",
		Method:      http.MethodPost,
		Path:        "/api/v1/ui/notifications/{id}/read",
		Summary:     "Mark a single notification as read for the current actor",
	}, func(ctx context.Context, in *UINotificationMarkReadInput) (*UINotificationActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		readStore.MarkRead(actor.ID, in.ID)
		body, err := buildUINotifications(ctx, deps.Repo, actor, readStore, true, 1, activeRepoFromCtx(ctx))
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to compute unread count")
		}
		return &UINotificationActionOutput{
			CacheControl: "no-store",
			Body: UINotificationActionBody{
				OK:          true,
				UnreadCount: body.UnreadCount,
			},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "ui-mark-all-notifications-read",
		Method:      http.MethodPost,
		Path:        "/api/v1/ui/notifications/read-all",
		Summary:     "Mark all currently open L1/L2/L3 notifications as read for the current actor",
	}, func(ctx context.Context, _ *struct{}) (*UINotificationActionOutput, error) {
		actor := actorFromCtx(ctx)
		if actor == nil || !actor.Active {
			return nil, huma.Error401Unauthorized("unauthorized")
		}
		inboxItems, err := buildUnifiedInbox(ctx, deps.Repo, actor, "mine", "", "", "", 100)
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to load notifications")
		}
		activeScope := activeRepoFromCtx(ctx)
		var scopeResolver *repoScopeResolver
		if activeScope != "" {
			scopeResolver = newRepoScopeResolver(ctx, deps.Repo)
		}
		ids := make([]string, 0, len(inboxItems))
		for _, it := range inboxItems {
			if scopeResolver != nil && !scopeResolver.MatchesInboxItem(it, activeScope) {
				continue
			}
			if _, ok := normalizeNotificationTier(it.GateLevel); ok {
				ids = append(ids, it.ID)
			}
		}
		readStore.MarkRead(actor.ID, ids...)
		return &UINotificationActionOutput{
			CacheControl: "no-store",
			Body: UINotificationActionBody{
				OK:          true,
				UnreadCount: 0,
			},
		}, nil
	})
}
