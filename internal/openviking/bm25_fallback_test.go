package openviking

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func TestBM25IndexRankingAndFilters(t *testing.T) {
	idx := NewBM25Index()
	idx.UpsertBatch([]BM25Document{
		{
			URI:      "viking://resources/specs/auth/oauth.md",
			Title:    "OAuth2 Token Rotation",
			Abstract: "Automatic refresh token rotation and revocation policy for API clients.",
			Overview: "Covers PKCE, refresh token reuse detection, and audit logging.",
			Tags:     []string{"zone=confirmed", "domain=security"},
			Level:    1,
		},
		{
			URI:      "viking://resources/specs/billing/invoices.md",
			Title:    "Billing Invoices",
			Abstract: "Monthly invoice generation and payment retries.",
			Overview: "Uses idempotency token for payment gateway calls.",
			Tags:     []string{"zone=confirmed", "domain=billing"},
			Level:    1,
		},
		{
			URI:      "viking://resources/team/runbooks/openviking.md",
			Title:    "Переиндексация OpenViking",
			Abstract: "Процедура восстановления и переиндексации при деградации поиска.",
			Overview: "Описывает локальный BM25 fallback и проверку очереди задач.",
			Tags:     []string{"zone=confirmed", "domain=ops"},
			Level:    0,
		},
	})

	// 1. Ранжирование: документ с совпадением в Title и редкими терминами выше.
	hits := idx.Search("oauth2 token rotation", FindOptions{Limit: 5})
	if len(hits) < 2 {
		t.Fatalf("expected at least 2 hits, got %+v", hits)
	}
	if hits[0].URI != "viking://resources/specs/auth/oauth.md" {
		t.Fatalf("expected auth spec first, got %s", hits[0].URI)
	}
	if hits[0].Score <= hits[1].Score {
		t.Fatalf("expected strictly higher score for top hit: %f <= %f", hits[0].Score, hits[1].Score)
	}
	for _, h := range hits {
		if !h.Degraded {
			t.Fatalf("expected Degraded=true on BM25 hit %+v", h)
		}
	}

	// 2. Кириллица и фильтр по TargetURIs + Tags + Level.
	ruHits := idx.Search("переиндексация поиск", FindOptions{
		TargetURIs: []string{"viking://resources/team"},
		Tags:       []string{"domain=ops"},
		Level:      []int{0},
		Limit:      5,
	})
	if len(ruHits) != 1 || ruHits[0].URI != "viking://resources/team/runbooks/openviking.md" {
		t.Fatalf("unexpected cyrillic filtered hits: %+v", ruHits)
	}

	// 3. DeletePrefix удаляет поддерево.
	idx.DeletePrefix("viking://resources/specs")
	if idx.Len() != 1 {
		t.Fatalf("expected 1 doc after DeletePrefix, got %d", idx.Len())
	}
}

func TestBM25IndexConcurrentAccess(t *testing.T) {
	idx := NewBM25Index()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			uri := "viking://resources/specs/doc-" + string(rune('a'+id)) + ".md"
			idx.Upsert(BM25Document{
				URI:      uri,
				Title:    "Concurrent Spec",
				Abstract: "Resilience and circuit breaker fallback testing",
			})
			_ = idx.Search("resilience fallback", FindOptions{Limit: 5})
		}(i)
	}
	wg.Wait()
	if idx.Len() != 8 {
		t.Fatalf("expected 8 docs, got %d", idx.Len())
	}
}

func TestClientFindFailoverOnUnavailableAndPathBusy(t *testing.T) {
	var statusCode atomic.Int32
	statusCode.Store(http.StatusServiceUnavailable)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := int(statusCode.Load())
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if code == http.StatusConflict {
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"CONFLICT","message":"path_busy reindexing"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"error","error":{"code":"UNAVAILABLE","message":"backend down"}}`))
	}))
	defer srv.Close()

	c := NewClientWithConfig(ClientConfig{
		BaseURL:          srv.URL,
		APIKey:           "ov-secret",
		BreakerThreshold: 2,
	})

	// 1. При пустом fallback-индексе возвращается ErrUnavailable.
	if _, err := c.Find(context.Background(), "gateway", 5); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable with empty fallback, got %v", err)
	}

	// 2. Предзаполняем локальный BM25 индекс и проверяем failover на HTTP 503.
	c.SeedFallback(
		BM25Document{
			URI:      "viking://resources/specs/gateway/rate-limit.md",
			Title:    "API Gateway Rate Limiting",
			Abstract: "Token bucket limits per tenant and burst handling.",
			Level:    1,
		},
		BM25Document{
			URI:      "viking://resources/specs/storage/pg.md",
			Title:    "PostgreSQL Pooling",
			Abstract: "Connection pool tuning for pgx.",
			Level:    1,
		},
	)

	hits, err := c.Find(context.Background(), "gateway rate limit", 5)
	if err != nil {
		t.Fatalf("expected degraded fallback without error, got %v", err)
	}
	if len(hits) != 1 || hits[0].URI != "viking://resources/specs/gateway/rate-limit.md" || !hits[0].Degraded {
		t.Fatalf("unexpected fallback hits on 503: %+v", hits)
	}

	// 3. Failover при 409 path_busy (переиндексация).
	cBusy := NewClient(srv.URL, "ov-secret")
	cBusy.SeedFallback(BM25Document{
		URI:      "viking://resources/specs/search/bm25.md",
		Title:    "BM25 Local Search",
		Abstract: "Degraded fallback during OpenViking reindex.",
	})
	statusCode.Store(http.StatusConflict)
	busyHits, err := cBusy.FindScoped(context.Background(), "bm25 reindex", FindOptions{
		TargetURIs: []string{"viking://resources/specs"},
		Limit:      5,
	})
	if err != nil {
		t.Fatalf("expected degraded fallback on path_busy, got %v", err)
	}
	if len(busyHits) != 1 || !busyHits[0].Degraded {
		t.Fatalf("unexpected fallback hits on 409 path_busy: %+v", busyHits)
	}

	// 4. Невалидный TargetURI по-прежнему возвращает ErrInvalidURI.
	if _, err := cBusy.FindScoped(context.Background(), "bm25", FindOptions{
		TargetURIs: []string{"viking://agent/skills"},
	}); !errors.Is(err, ErrInvalidURI) {
		t.Fatalf("expected ErrInvalidURI, got %v", err)
	}
}

func TestClientFindWarmsCacheAndFailsOverOnSubsequentOutage(t *testing.T) {
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"error","error":{"code":"UNAVAILABLE","message":"restarting"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","result":{"resources":[{"uri":"viking://resources/specs/auth/session.md","score":0.91,"abstract":"Session cookies and CSRF protection","overview":"Strict SameSite cookies","level":1}]}}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "ov-secret")

	// Первый вызов успешен и прогревает локальный BM25 индекс.
	liveHits, err := c.Find(context.Background(), "session csrf", 5)
	if err != nil {
		t.Fatalf("healthy Find failed: %v", err)
	}
	if len(liveHits) != 1 || liveHits[0].Degraded {
		t.Fatalf("expected non-degraded live hit, got %+v", liveHits)
	}

	// OpenViking падает -- последующий Find отдает кэшированный результат с Degraded=true.
	down.Store(true)
	fallbackHits, err := c.Find(context.Background(), "session csrf", 5)
	if err != nil {
		t.Fatalf("fallback Find failed: %v", err)
	}
	if len(fallbackHits) != 1 || fallbackHits[0].URI != "viking://resources/specs/auth/session.md" || !fallbackHits[0].Degraded {
		t.Fatalf("expected degraded cached hit, got %+v", fallbackHits)
	}
}

func TestBM25SearchIgnoresCosineScoreThresholdAndSummarizeIsUTF8Safe(t *testing.T) {
	// 1. Small corpus where a common term yields Okapi BM25 score < 0.35 (cosine threshold).
	idx := NewBM25Index()
	idx.Upsert(BM25Document{
		URI:      "viking://resources/specs/single/doc.md",
		Title:    "Auth Service",
		Abstract: strings.Repeat("padding ", 40) + "oauth",
	})
	hits := idx.Search("oauth", FindOptions{
		Limit:          5,
		ScoreThreshold: 0.35,
	})
	if len(hits) != 1 || !hits[0].Degraded {
		t.Fatalf("expected degraded BM25 hit even when BM25 score < cosine threshold 0.35, got %+v", hits)
	}
	if hits[0].Score <= 0 {
		t.Fatalf("expected positive BM25 score, got %f", hits[0].Score)
	}

	// 2. summarizeForBM25 must preserve valid UTF-8 on multi-byte Cyrillic boundary.
	// Prefix with 1 ASCII byte so 2-byte Cyrillic runes straddle maxBM25SummaryBytes (2048).
	raw := "a" + strings.Repeat("Ж", maxBM25SummaryBytes)
	sum := summarizeForBM25(raw)
	if len(sum) > maxBM25SummaryBytes {
		t.Fatalf("summary length %d exceeds maxBM25SummaryBytes %d", len(sum), maxBM25SummaryBytes)
	}
	if !utf8.ValidString(sum) {
		t.Fatalf("summarizeForBM25 produced invalid UTF-8 string (len=%d)", len(sum))
	}
}
