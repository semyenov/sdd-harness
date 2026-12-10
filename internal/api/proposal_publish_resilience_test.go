package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type stubOVPublisher struct {
	mu    sync.Mutex
	putFn func(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error
	calls int
}

func (s *stubOVPublisher) Health(context.Context) error { return nil }

func (s *stubOVPublisher) PutResource(ctx context.Context, vikingURI, title, markdown string, meta map[string]any) error {
	s.mu.Lock()
	s.calls++
	fn := s.putFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, vikingURI, title, markdown, meta)
	}
	return nil
}

func setupProposalPublishTest(t *testing.T, ov openviking.Publisher) (*httptest.Server, *store.MemoryStore, *store.ProposalRecord) {
	t.Helper()
	repo := store.NewMemoryStore()
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("security.NewScanner: %v", err)
	}
	ctx := context.Background()
	if err := repo.UpsertActor(ctx, store.Actor{
		ID:        "admin-1",
		Name:      "Admin",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken("tok-admin"),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}

	pr, err := repo.CreateProposal(ctx, "", "admin-1", contracts.ProposalDecision, "Publish Resilience Decision", "Sensitive proposal body marker-xyz contact user.secret@example.com")
	if err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	router, _ := api.NewRouter(api.Dependencies{
		Repo:    repo,
		OV:      ov,
		Scanner: scanner,
	})
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)
	return ts, repo, pr
}

func callApproveProposal(t *testing.T, baseURL, proposalID, expectedSHA string) (*http.Response, string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"expected_sha256": expectedSHA})
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/v1/proposals/"+proposalID+"/approve", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(raw)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureDefaultSlog(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() {
		slog.SetDefault(prev)
	})
	return buf
}

func TestApproveProposalMapsPathBusyAndUnavailableTo503WithZeroPIILog(t *testing.T) {
	cases := []struct {
		name           string
		putErr         error
		wantStatus     int
		wantBodySubstr string
	}{
		{
			name:           "ErrPathBusy maps to 503",
			putErr:         fmt.Errorf("openviking put viking://resources/team/decisions/x.md: %w (HTTP 409 CONFLICT)", openviking.ErrPathBusy),
			wantStatus:     http.StatusServiceUnavailable,
			wantBodySubstr: "openviking resource busy; retry the reviewed revision",
		},
		{
			name:           "ErrUnavailable maps to 503",
			putErr:         fmt.Errorf("openviking put viking://resources/team/decisions/x.md: %w (HTTP 503 unavailable)", openviking.ErrUnavailable),
			wantStatus:     http.StatusServiceUnavailable,
			wantBodySubstr: "openviking unavailable; retry the reviewed revision",
		},
		{
			name:           "other error maps to 502",
			putErr:         errors.New("openviking put viking://resources/team/decisions/x.md: HTTP 400 INVALID_ARGUMENT"),
			wantStatus:     http.StatusBadGateway,
			wantBodySubstr: "publish to openviking failed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logBuf := captureDefaultSlog(t)
			ov := &stubOVPublisher{
				putFn: func(context.Context, string, string, string, map[string]any) error {
					return tc.putErr
				},
			}
			ts, repo, pr := setupProposalPublishTest(t, ov)

			resp, body := callApproveProposal(t, ts.URL, pr.ID, pr.BlobSHA256)
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", resp.StatusCode, tc.wantStatus, body)
			}
			if !strings.Contains(body, tc.wantBodySubstr) {
				t.Fatalf("body = %q, want substring %q", body, tc.wantBodySubstr)
			}

			// Проверяем, что активный материал не записался в Postgres, а предложение осталось в ProposalPublishing.
			mats, err := repo.ListActiveMaterials(context.Background(), []contracts.ContextZone{contracts.ZoneTeam})
			if err != nil {
				t.Fatalf("ListActiveMaterials: %v", err)
			}
			if len(mats) != 0 {
				t.Fatalf("expected 0 active team materials on publish failure, got %d", len(mats))
			}
			cur, err := repo.GetProposal(context.Background(), pr.ID)
			if err != nil {
				t.Fatalf("GetProposal: %v", err)
			}
			if cur.Status != contracts.ProposalPublishing {
				t.Fatalf("proposal status = %q, want %q", cur.Status, contracts.ProposalPublishing)
			}

			// Проверяем zero-PII структурированный лог.
			logged := logBuf.String()
			if !strings.Contains(logged, "proposal_id="+pr.ID) {
				t.Fatalf("expected proposal_id in slog output, got: %s", logged)
			}
			if !strings.Contains(logged, "viking_uri=viking://resources/team/decisions/") {
				t.Fatalf("expected viking_uri in slog output, got: %s", logged)
			}
			for _, forbidden := range []string{"marker-xyz", "user.secret@example.com", "Sensitive proposal body"} {
				if strings.Contains(logged, forbidden) {
					t.Fatalf("slog output leaked raw proposal text/PII %q: %s", forbidden, logged)
				}
			}
		})
	}
}

func TestApproveProposalIdempotentRetryAfter503Succeeds(t *testing.T) {
	var failFirst = true
	ov := &stubOVPublisher{
		putFn: func(context.Context, string, string, string, map[string]any) error {
			if failFirst {
				failFirst = false
				return fmt.Errorf("openviking put: %w (HTTP 409 CONFLICT)", openviking.ErrPathBusy)
			}
			return nil
		},
	}
	ts, repo, pr := setupProposalPublishTest(t, ov)

	// Первая попытка: 503 Service Unavailable, предложение остается в ProposalPublishing.
	resp1, body1 := callApproveProposal(t, ts.URL, pr.ID, pr.BlobSHA256)
	if resp1.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("first approve status = %d, want 503; body=%s", resp1.StatusCode, body1)
	}

	// Повторная попытка с тем же expected_sha256: 200 OK, материал создан, предложение approved.
	resp2, body2 := callApproveProposal(t, ts.URL, pr.ID, pr.BlobSHA256)
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("retry approve status = %d, want 200; body=%s", resp2.StatusCode, body2)
	}
	cur, err := repo.GetProposal(context.Background(), pr.ID)
	if err != nil {
		t.Fatalf("GetProposal: %v", err)
	}
	if cur.Status != contracts.ProposalApproved {
		t.Fatalf("proposal status after retry = %q, want %q", cur.Status, contracts.ProposalApproved)
	}
	mats, err := repo.ListActiveMaterials(context.Background(), []contracts.ContextZone{contracts.ZoneTeam})
	if err != nil {
		t.Fatalf("ListActiveMaterials: %v", err)
	}
	if len(mats) != 1 {
		t.Fatalf("expected 1 active team material after retry, got %d", len(mats))
	}
}

func TestApproveProposalSanitizesSecretAndPIIInPublisherErrorLog(t *testing.T) {
	t.Run("secret in custom publisher error is replaced by classified reason", func(t *testing.T) {
		logBuf := captureDefaultSlog(t)
		leakedSecret := "ghp_A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8"
		ov := &stubOVPublisher{
			putFn: func(context.Context, string, string, string, map[string]any) error {
				return fmt.Errorf("%w: upstream header token=%s", openviking.ErrUnavailable, leakedSecret)
			},
		}
		ts, _, pr := setupProposalPublishTest(t, ov)

		resp, _ := callApproveProposal(t, ts.URL, pr.ID, pr.BlobSHA256)
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", resp.StatusCode)
		}
		logged := logBuf.String()
		if strings.Contains(logged, leakedSecret) {
			t.Fatalf("slog output leaked secret from publisher error: %s", logged)
		}
		if !strings.Contains(logged, "err=unavailable") {
			t.Fatalf("expected classified fallback err=unavailable in slog output, got: %s", logged)
		}
	})

	t.Run("PII in custom publisher error is masked before logging", func(t *testing.T) {
		logBuf := captureDefaultSlog(t)
		leakedEmail := "leaked.admin@example.com"
		ov := &stubOVPublisher{
			putFn: func(context.Context, string, string, string, map[string]any) error {
				return fmt.Errorf("openviking put failed for %s", leakedEmail)
			},
		}
		ts, _, pr := setupProposalPublishTest(t, ov)

		resp, _ := callApproveProposal(t, ts.URL, pr.ID, pr.BlobSHA256)
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502", resp.StatusCode)
		}
		logged := logBuf.String()
		if strings.Contains(logged, leakedEmail) {
			t.Fatalf("slog output leaked PII email from publisher error: %s", logged)
		}
	})
}

type blockingIndexerOV struct {
	stubOVPublisher
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingIndexerOV) EnsureDirectoryIndex(ctx context.Context, dirURI, abstract string) error {
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestApproveProposalDoesNotBlockOnDirectoryOverviewIndexing(t *testing.T) {
	ov := &blockingIndexerOV{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	t.Cleanup(func() { close(ov.release) })

	ts, _, pr := setupProposalPublishTest(t, ov)

	start := time.Now()
	resp, body := callApproveProposal(t, ts.URL, pr.ID, pr.BlobSHA256)
	elapsed := time.Since(start)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("approve blocked on directory overview indexing: elapsed=%v", elapsed)
	}
	select {
	case <-ov.started:
	case <-time.After(2 * time.Second):
		t.Fatal("expected background PublishDirectoryOverviews to start")
	}
}
