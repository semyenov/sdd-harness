package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type adrLookupFailureStore struct {
	*store.MemoryStore
}

const unavailableADR = "00000000-0000-4000-8000-000000000001"

func (s adrLookupFailureStore) GetADR(ctx context.Context, id string) (*contracts.ADR, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, err
	}
	if id == unavailableADR {
		return nil, errors.New("internal ADR storage error")
	}
	return s.MemoryStore.GetADR(ctx, id)
}

func TestADRs_APIAndSSRRoutes(t *testing.T) {
	mem := store.NewMemoryStore()
	const tok = "adr-test-token"
	if err := mem.UpsertActor(t.Context(), store.Actor{
		ID:        "adr-tester",
		Name:      "ADR Tester",
		Role:      contracts.RoleAdmin,
		TokenHash: store.HashToken(tok),
		Active:    true,
	}); err != nil {
		t.Fatalf("UpsertActor: %v", err)
	}
	srv, _ := NewRouter(Dependencies{Repo: adrLookupFailureStore{mem}})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	doAuth := func(method, url string, body []byte) *http.Response {
		t.Helper()
		var rdr *bytes.Reader
		if body != nil {
			rdr = bytes.NewReader(body)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, err := http.NewRequest(method, url, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Create platform ADRs in two projects
	adrNumber := 1
	payloadA, _ := json.Marshal(contracts.ADRUpsertInput{
		ProjectID:     "project-a",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "repo-a",
		SourcePath:    "docs/adr/0001-a.md",
		ADRNumber:     &adrNumber,
		Title:         "Decision A & B",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "---\r\ntitle: Decision A & B\r\nstatus: accepted\r\n--- \r\n\r\n[reference]: https://example.com/details\r\n\r\n# ADR_01: Decision A &amp; B\r\n\r\n## Context\r\n\r\n- [First point][reference]\r\n\r\n```go\r\npackage main\r\n```\r\n",
		AffectsC4:     []string{"billing-api"},
		CurrentSHA256: "sha-a",
	})
	resp := doAuth(http.MethodPost, ts.URL+"/api/v1/adrs", payloadA)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/adrs A: status=%d", resp.StatusCode)
	}
	var createdA contracts.ADR
	_ = json.NewDecoder(resp.Body).Decode(&createdA)
	resp.Body.Close()

	payloadB, _ := json.Marshal(contracts.ADRUpsertInput{
		ProjectID:     "project-b",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "repo-b",
		SourcePath:    "docs/adr/0001-b.md",
		Title:         "Decision B",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "Decision without sections.",
		CurrentSHA256: "sha-b",
	})
	respB := doAuth(http.MethodPost, ts.URL+"/api/v1/adrs", payloadB)
	if respB.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/adrs B: status=%d", respB.StatusCode)
	}
	var createdB contracts.ADR
	if err := json.NewDecoder(respB.Body).Decode(&createdB); err != nil {
		t.Fatal(err)
	}
	respB.Body.Close()

	// List filtered by project_id=project-a must not leak project-b
	listResp := doAuth(http.MethodGet, ts.URL+"/api/v1/adrs?project_id=project-a&status=accepted", nil)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/adrs: status=%d", listResp.StatusCode)
	}
	var listBody struct {
		Items []contracts.ADR `json:"items"`
	}
	_ = json.NewDecoder(listResp.Body).Decode(&listBody)
	listResp.Body.Close()
	if len(listBody.Items) != 1 || listBody.Items[0].ProjectID != "project-a" {
		t.Fatalf("expected 1 ADR for project-a, got %+v", listBody.Items)
	}

	// Approve ADR A
	appResp := doAuth(http.MethodPost, ts.URL+"/api/v1/adrs/"+createdA.ID+"/approve", nil)
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("POST approve: status=%d", appResp.StatusCode)
	}
	var approved contracts.ADR
	_ = json.NewDecoder(appResp.Body).Decode(&approved)
	appResp.Body.Close()
	if approved.ApprovedSHA256 != "sha-a" {
		t.Fatalf("approved_sha256 = %q, want sha-a", approved.ApprovedSHA256)
	}

	// Check SSR /adrs and /adrs/{id}
	uiList := doAuth(http.MethodGet, ts.URL+"/adrs?project_id=project-a", nil)
	if uiList.StatusCode != http.StatusOK {
		t.Fatalf("GET /adrs: status=%d", uiList.StatusCode)
	}
	uiList.Body.Close()
	readDetail := func(id string) (int, http.Header, string) {
		t.Helper()
		resp := doAuth(http.MethodGet, ts.URL+"/adrs/"+id, nil)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header, string(body)
	}
	t.Run("editorial", func(t *testing.T) {
		code, _, body := readDetail(createdA.ID)
		if code != http.StatusOK {
			t.Fatalf("GET ADR detail: status=%d", code)
		}
		for _, want := range []string{
			`id="sec-context"`, `href="#sec-context"`, `<li><a href="https://example.com/details">First point</a></li>`, `<pre class="chroma">`,
			`class="ctx-body`, `aria-label="Паспорт ADR"`, `lg:sticky`, `billing-api`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("ADR detail missing %q", want)
			}
		}
		if strings.Count(body, "<h1") != 1 {
			t.Error("ADR detail must have a single H1")
		}
		if strings.Contains(body, "title: Decision A") || strings.Contains(body, "status: accepted") {
			t.Error("ADR detail exposed the document frontmatter as article text")
		}
	})

	t.Run("without_headings", func(t *testing.T) {
		code, _, body := readDetail(createdB.ID)
		if code != http.StatusOK || !strings.Contains(body, "<p>Decision without sections.</p>") {
			t.Fatalf("GET ADR without headings: status=%d or missing rendered paragraph", code)
		}
		if !strings.Contains(body, `aria-label="Паспорт ADR"`) || strings.Contains(body, `aria-label="Оглавление"`) {
			t.Fatal("ADR without headings must have a passport and omit the TOC")
		}
	})

	for _, tc := range []struct {
		id      string
		status  int
		heading string
	}{
		{"00000000-0000-4000-8000-000000000002", http.StatusNotFound, "Страница не найдена"},
		{"malformed-id", http.StatusNotFound, "Страница не найдена"},
		{unavailableADR, http.StatusInternalServerError, "Внутренняя ошибка сервера"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			code, hdr, body := readDetail(tc.id)
			if code != tc.status || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") || !strings.Contains(body, tc.heading) {
				t.Fatalf("GET ADR %s: expected styled error %d, got status %d and content type %q", tc.id, tc.status, code, hdr.Get("Content-Type"))
			}
			if strings.Contains(body, "internal ADR storage error") {
				t.Fatal("ADR error response reveals the storage error")
			}
		})
	}

	// Check UI JS contains g d shortcut
	jsResp, err := http.Get(ts.URL + "/static/ui_enhance.js")
	if err == nil && jsResp.StatusCode == http.StatusOK {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(jsResp.Body)
		jsResp.Body.Close()
		if !strings.Contains(buf.String(), `KeyD: "/adrs"`) {
			t.Fatalf("ui_enhance.js missing KeyD: \"/adrs\" shortcut")
		}
	}
}
