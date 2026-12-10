package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/api"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/jobs"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type spyPublisher struct {
	mu      sync.Mutex
	docs    map[string]string
	putCnt  int
	failErr error
}

func (p *spyPublisher) PutResource(_ context.Context, uri, _, md string, _ map[string]any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.putCnt++
	if p.failErr != nil {
		return p.failErr
	}
	if p.docs == nil {
		p.docs = make(map[string]string)
	}
	p.docs[uri] = md
	return nil
}

func (p *spyPublisher) DeleteResource(_ context.Context, uri string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.docs, uri)
	return nil
}

func (p *spyPublisher) Health(context.Context) error { return nil }

func (p *spyPublisher) get(uri string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.docs[uri]
}

func (p *spyPublisher) hasOverview() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k := range p.docs {
		if strings.HasSuffix(k, "/.overview.md") || strings.HasSuffix(k, "/.abstract.md") {
			return true
		}
	}
	return false
}

func TestRepublishOpenVikingFailClosedScanner(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})

	// 1. Без сканера (nil) republish_openviking должен вернуть 503 fail-closed.
	ov := &spyPublisher{}
	rNoScan, _ := api.NewRouter(api.Dependencies{Repo: repo, OV: ov, Scanner: nil})
	tsNoScan := httptest.NewServer(rNoScan)
	defer tsNoScan.Close()

	req, _ := http.NewRequest(http.MethodPost, tsNoScan.URL+"/api/v1/sources/sync", strings.NewReader(`{"republish_openviking":true}`))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when scanner is nil, got %d", resp.StatusCode)
	}

	// 2. При наличии секрета в активном материале republish_openviking возвращает 422 и НЕ вызывает PutResource.
	_, _, err = repo.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:repo:docs/leak.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/repo/docs/leak.md",
		Title:       "Leak doc",
		BodyText:    "Authorization: Bearer abcdefghijklmnopqrstuvwxyz1234",
	})
	if err != nil {
		t.Fatal(err)
	}
	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	rScan, _ := api.NewRouter(api.Dependencies{Repo: repo, OV: ov, Scanner: scanner})
	tsScan := httptest.NewServer(rScan)
	defer tsScan.Close()

	req2, _ := http.NewRequest(http.MethodPost, tsScan.URL+"/api/v1/sources/sync", strings.NewReader(`{"republish_openviking":true}`))
	req2.Header.Set("Authorization", "Bearer tok-admin")
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on secret during republish_openviking, got %d", resp2.StatusCode)
	}
	if strings.Contains(string(raw2), "abcdefghijklmnopqrstuvwxyz1234") {
		t.Fatalf("secret leaked in 422 response body: %s", string(raw2))
	}
	if ov.putCnt != 0 {
		t.Fatalf("secret must block PutResource completely, got putCnt=%d", ov.putCnt)
	}

	// 3. Секрет в Title также блокируется fail-closed.
	repo2 := store.NewMemoryStore()
	_ = repo2.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})
	_, _, _ = repo2.UpsertMaterial(ctx, store.UpsertMaterialInput{
		ExternalKey: "git:repo:docs/title-leak.md",
		Zone:        contracts.ZoneConfirmed,
		VikingURI:   "viking://resources/git/repo/docs/title-leak.md",
		Title:       "Token Bearer abcdefghijklmnopqrstuvwxyz1234",
		BodyText:    "Clean body",
	})
	ovTitle := &spyPublisher{}
	rTitle, _ := api.NewRouter(api.Dependencies{Repo: repo2, OV: ovTitle, Scanner: scanner})
	tsTitle := httptest.NewServer(rTitle)
	defer tsTitle.Close()
	req3, _ := http.NewRequest(http.MethodPost, tsTitle.URL+"/api/v1/sources/sync", strings.NewReader(`{"republish_openviking":true}`))
	req3.Header.Set("Authorization", "Bearer tok-admin")
	req3.Header.Set("Content-Type", "application/json")
	resp3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusUnprocessableEntity || ovTitle.putCnt != 0 {
		t.Fatalf("expected 422 and 0 puts for secret in title, got code=%d puts=%d", resp3.StatusCode, ovTitle.putCnt)
	}
}

func TestApprovedProposalRegistersURIOwnershipAndReconcilesWithOverviews(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertActor(ctx, store.Actor{ID: "admin-1", Name: "Admin", Role: contracts.RoleAdmin, TokenHash: store.HashToken("tok-admin"), Active: true})

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatal(err)
	}
	ov := &spyPublisher{}
	router, _ := api.NewRouter(api.Dependencies{Repo: repo, OV: ov, Scanner: scanner})
	ts := httptest.NewServer(router)
	defer ts.Close()

	pr, err := repo.CreateProposal(ctx, "spec-pg", "admin-1", contracts.ProposalDecision, "Use PG17", "Team decision body")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"expected_sha256": pr.BlobSHA256})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/proposals/"+pr.ID+"/approve", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok-admin")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on approve-proposal, got %d", resp.StatusCode)
	}

	owners, err := repo.ListURIOwnership(ctx)
	if err != nil || len(owners) != 1 || owners[0].PublicationStatus != store.PublicationConfirmed {
		t.Fatalf("expected confirmed uri_ownership entry for approved proposal, got %+v err=%v", owners, err)
	}
	uri := owners[0].VikingURI

	// Проверяем сохранение SpecID и material_id в событии EventContextUpdated.
	evs, _ := repo.ListEventsSince(ctx, 0, 50)
	if len(evs) == 0 || evs[len(evs)-1].SpecID != "spec-pg" || evs[len(evs)-1].Payload["material_id"] == "" {
		t.Fatalf("expected EventContextUpdated to preserve SpecID and material_id, got %+v", evs)
	}

	// Симулируем потерю/дрейф проекции в OpenViking -> реконсилятор восстанавливает документ и строит овервью.
	ov.mu.Lock()
	ov.docs = make(map[string]string)
	ov.mu.Unlock()
	if _, err := jobs.ReconcileAuthoritativeProjectionsWithOptions(ctx, repo, ov, scanner, jobs.ReconcileOptions{FullSweep: true}); err != nil {
		t.Fatalf("ReconcileAuthoritativeProjectionsWithOptions: %v", err)
	}
	if ov.get(uri) != "Team decision body" {
		t.Fatalf("expected reconciler to restore approved proposal %s, got %q", uri, ov.get(uri))
	}
	if !ov.hasOverview() {
		t.Fatalf("expected reconciler to rebuild directory overviews")
	}

	// Отозванный (revoked) материал НЕ должен повторно публиковаться реконсилятором.
	if err := repo.RevokeMaterial(ctx, owners[0].MaterialID); err != nil {
		t.Fatal(err)
	}
	ov.mu.Lock()
	ov.docs = make(map[string]string)
	ov.mu.Unlock()
	if _, err := jobs.ReconcileAuthoritativeProjections(ctx, repo, ov, scanner); err != nil {
		t.Fatalf("ReconcileAuthoritativeProjections after revoke: %v", err)
	}
	if ov.get(uri) != "" {
		t.Fatalf("revoked material %s must NOT be republished by reconciler", uri)
	}
}
