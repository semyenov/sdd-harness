package store

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestMemoryStoreActionPagesLifecycle(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	page := ActionPage{
		IdempotencyKey: "choice-1",
		CreatedBy:      "dev-1",
		Title:          "Выбор стратегии релиза",
		Subtitle:       "Этап 1",
		BodyMarkdown:   "Выберите подход для выпуска `action-pages`.",
		Mode:           ActionPageModeSingle,
		Options: []ActionPageOption{
			{ID: " opt-a ", Label: " Поэтапно ", Style: "primary"},
			{ID: "opt-b", Label: "Сразу все", Style: "secondary"},
		},
		AllowComment: true,
	}

	created, isNew, err := st.CreateActionPage(ctx, page)
	if err != nil {
		t.Fatalf("CreateActionPage: %v", err)
	}
	if !isNew || created.ID == "" || created.ContentSHA256 == "" || created.Status != ActionPageStatusOpen {
		t.Fatalf("unexpected created page: isNew=%v %+v", isNew, created)
	}
	if created.Options[0].ID != "opt-a" || created.Options[0].Label != "Поэтапно" {
		t.Fatalf("expected trimmed option fields, got %+v", created.Options[0])
	}

	// Идемпотентный повтор с тем же содержимым возвращает ту же страницу с isNew=false.
	replayed, isNewReplay, err := st.CreateActionPage(ctx, page)
	if err != nil {
		t.Fatalf("idempotent CreateActionPage: %v", err)
	}
	if isNewReplay || replayed.ID != created.ID || replayed.ContentSHA256 != created.ContentSHA256 {
		t.Fatalf("expected same page on replay, isNew=%v %+v vs %+v", isNewReplay, replayed, created)
	}

	// Конфликт при том же idempotency_key и другом содержимом (или task_id).
	modified := page
	modified.Title = "Другой заголовок"
	if _, _, err := st.CreateActionPage(ctx, modified); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on mismatched idempotent content, got %v", err)
	}

	// Неверный SHA при записи ответа дает ErrConflict.
	if _, err := st.RecordActionPageResponse(ctx, created.ID, "wrong-sha", ActionPageResponse{
		ActorID:     "admin-1",
		SelectedIDs: []string{"opt-a"},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on wrong SHA, got %v", err)
	}

	// Несколько опций в режиме single дают ErrActionPageInput.
	if _, err := st.RecordActionPageResponse(ctx, created.ID, created.ContentSHA256, ActionPageResponse{
		ActorID:     "admin-1",
		SelectedIDs: []string{"opt-a", "opt-b"},
	}); !errors.Is(err, ErrActionPageInput) {
		t.Fatalf("expected ErrActionPageInput on multi-select in single mode, got %v", err)
	}

	// Конкурентная запись ответа: ровно одна горутина выигрывает, остальные получают ErrConflict.
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
		conflicts int
	)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, recErr := st.RecordActionPageResponse(ctx, created.ID, created.ContentSHA256, ActionPageResponse{
				ActorID:     "admin-1",
				ActorName:   "Lead",
				SelectedIDs: []string{"opt-a"},
				Comment:     "Идем поэтапно",
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case recErr == nil:
				succeeded++
			case errors.Is(recErr, ErrConflict):
				conflicts++
			default:
				t.Errorf("unexpected error in concurrent respond: %v", recErr)
			}
		}()
	}
	wg.Wait()
	if succeeded != 1 || conflicts != 7 {
		t.Fatalf("expected 1 success and 7 conflicts, got succeeded=%d conflicts=%d", succeeded, conflicts)
	}

	// Фильтрация списка по статусу и проверка non-nil пустого среза.
	list, err := st.ListActionPages(ctx, ActionPageFilter{Status: ActionPageStatusAnswered})
	if err != nil {
		t.Fatalf("ListActionPages: %v", err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("unexpected list: %+v", list)
	}

	empty, err := st.ListActionPages(ctx, ActionPageFilter{Status: ActionPageStatusOpen})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v err=%v", empty, err)
	}
}

func TestMemoryStoreActionPagesModesAndInvariants(t *testing.T) {
	ctx := context.Background()
	st := NewMemoryStore()

	// Multi mode с allow_comment=false.
	p, _, err := st.CreateActionPage(ctx, ActionPage{
		CreatedBy:    "dev-1",
		Title:        "Мультивыбор",
		BodyMarkdown: "Отметьте пункты",
		Mode:         ActionPageModeMulti,
		Options: []ActionPageOption{
			{ID: "a", Label: "A"},
			{ID: "b", Label: "B"},
		},
		AllowComment: false,
	})
	if err != nil {
		t.Fatalf("create multi page: %v", err)
	}
	if _, err := st.RecordActionPageResponse(ctx, p.ID, p.ContentSHA256, ActionPageResponse{
		ActorID:     "admin-1",
		SelectedIDs: []string{"a", "b"},
		Comment:     "нельзя",
	}); !errors.Is(err, ErrActionPageInput) {
		t.Fatalf("expected ErrActionPageInput when comment disallowed, got %v", err)
	}
	answered, err := st.RecordActionPageResponse(ctx, p.ID, p.ContentSHA256, ActionPageResponse{
		ActorID:     "admin-1",
		SelectedIDs: []string{"a", "b", "a"},
	})
	if err != nil {
		t.Fatalf("valid multi respond: %v", err)
	}
	if len(answered.Response.SelectedIDs) != 2 {
		t.Fatalf("expected deduplicated 2 selections, got %+v", answered.Response.SelectedIDs)
	}
}
