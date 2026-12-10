package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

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
	srv, _ := NewRouter(Dependencies{Repo: mem})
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
	payloadA, _ := json.Marshal(contracts.ADRUpsertInput{
		ProjectID:     "project-a",
		Scope:         contracts.ADRScopePlatform,
		RepoName:      "repo-a",
		SourcePath:    "docs/adr/0001-a.md",
		Title:         "Decision A",
		Status:        contracts.ADRStatusAccepted,
		BodyMD:        "# Decision A",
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
		BodyMD:        "# Decision B",
		CurrentSHA256: "sha-b",
	})
	respB := doAuth(http.MethodPost, ts.URL+"/api/v1/adrs", payloadB)
	if respB.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/adrs B: status=%d", respB.StatusCode)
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
	uiDetail := doAuth(http.MethodGet, ts.URL+"/adrs/"+createdA.ID, nil)
	if uiDetail.StatusCode != http.StatusOK {
		t.Fatalf("GET /adrs/{id}: status=%d", uiDetail.StatusCode)
	}
	uiDetail.Body.Close()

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
