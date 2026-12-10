package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/security"
)

func TestIngestIssue_SuccessBearerPAT(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")

		resp := Issue{
			ID:  "10001",
			Key: "PROJ-123",
			Fields: IssueFields{
				Summary:     "Implement read-only Jira connector",
				Description: "Need read-only fetch for tickets and comments.",
				Status:      IssueStatus{Name: "In Progress"},
				Comment: CommentList{
					Comments: []Comment{
						{
							ID:      "c1",
							Author:  CommentUser{DisplayName: "Alice"},
							Body:    "Ensure fail-closed secret scanning.",
							Created: "2026-04-01T10:00:00Z",
						},
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		BaseURL: srv.URL,
		Token:   "jira-pat-token-123",
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner failed: %v", err)
	}
	item, err := IngestIssue(context.Background(), client, scanner, "PROJ-123")
	if err != nil {
		t.Fatalf("IngestIssue failed: %v", err)
	}

	if gotMethod != http.MethodGet {
		t.Fatalf("expected GET method, got %q", gotMethod)
	}
	if gotPath != "/rest/api/2/issue/PROJ-123" {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	if gotAuth != "Bearer jira-pat-token-123" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if item.ExternalKey != "jira:PROJ-123" {
		t.Fatalf("unexpected external key: %q", item.ExternalKey)
	}
	if item.TicketKey != "PROJ-123" {
		t.Fatalf("unexpected ticket key: %q", item.TicketKey)
	}
	if item.Provenance["trust_level"] != "external_evidence" {
		t.Fatalf("expected trust_level=external_evidence, got %q", item.Provenance["trust_level"])
	}
	if item.Provenance["ticket_key"] != "PROJ-123" {
		t.Fatalf("expected provenance ticket_key=PROJ-123, got %q", item.Provenance["ticket_key"])
	}
	for _, want := range []string{
		"trust_level: external_evidence",
		"ticket_key: PROJ-123",
		"# PROJ-123: Implement read-only Jira connector",
		"Status: In Progress",
		"Need read-only fetch for tickets and comments.",
		"### Alice (2026-04-01T10:00:00Z)",
		"Ensure fail-closed secret scanning.",
	} {
		if !strings.Contains(item.Markdown, want) {
			t.Errorf("markdown missing %q:\n%s", want, item.Markdown)
		}
	}
}

func TestIngestJQL_SuccessBasicAuth(t *testing.T) {
	var gotMethod, gotPath, gotJQL, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotJQL = r.URL.Query().Get("jql")
		gotAuth = r.Header.Get("Authorization")

		resp := struct {
			Issues []Issue `json:"issues"`
		}{
			Issues: []Issue{
				{
					Key: "PROJ-10",
					Fields: IssueFields{
						Summary:     "First ticket",
						Description: "Desc 1",
						Status:      IssueStatus{Name: "Open"},
					},
				},
				{
					Key: "PROJ-11",
					Fields: IssueFields{
						Summary:     "Second ticket",
						Description: "Desc 2",
						Status:      IssueStatus{Name: "Done"},
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client, err := NewClient(Config{
		BaseURL:    srv.URL,
		Username:   "botuser",
		Password:   "botpass",
		APIVersion: "3",
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner failed: %v", err)
	}
	items, err := IngestJQL(context.Background(), client, scanner, "project = PROJ", 10)
	if err != nil {
		t.Fatalf("IngestJQL failed: %v", err)
	}

	if gotMethod != http.MethodGet {
		t.Fatalf("expected GET method, got %q", gotMethod)
	}
	if gotPath != "/rest/api/3/search" {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	if gotJQL != "project = PROJ" {
		t.Fatalf("unexpected jql: %q", gotJQL)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("botuser:botpass"))
	if gotAuth != wantAuth {
		t.Fatalf("unexpected basic auth header: got %q want %q", gotAuth, wantAuth)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].TicketKey != "PROJ-10" || items[1].TicketKey != "PROJ-11" {
		t.Fatalf("unexpected ticket keys: %q, %q", items[0].TicketKey, items[1].TicketKey)
	}
}

func TestIngestIssue_SecretFailClosed(t *testing.T) {
	leakedSecret := "ghp_" + "1234567890abcdef1234567890abcdef1234"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := Issue{
			Key: "SEC-99",
			Fields: IssueFields{
				Summary:     "Ticket with secret",
				Description: "Do not ingest token: " + leakedSecret,
				Status:      IssueStatus{Name: "Open"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL, Token: "pat"})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	scanner, err := security.NewScanner()
	if err != nil {
		t.Fatalf("NewScanner failed: %v", err)
	}
	item, err := IngestIssue(context.Background(), client, scanner, "SEC-99")
	if !errors.Is(err, ErrSecretBlocked) {
		t.Fatalf("expected ErrSecretBlocked, got item=%v err=%v", item, err)
	}
	if item != nil {
		t.Fatalf("expected nil item on secret block, got %+v", item)
	}
}

func TestClient_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client, err := NewClient(Config{BaseURL: srv.URL, Token: "super-secret-pat"})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	_, err = client.GetIssue(context.Background(), "MISSING-1")
	if err == nil {
		t.Fatal("expected error for HTTP 404, got nil")
	}
	if !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 in error, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "super-secret-pat") {
		t.Fatalf("error leaked credentials: %q", err.Error())
	}
}

func TestServerTriggerIngest_ByTargetIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := Issue{
			Key: "OPS-42",
			Fields: IssueFields{
				Summary:     "Server trigger test",
				Description: "Clean ticket body",
				Status:      IssueStatus{Name: "Open"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	items, err := ServerTriggerIngest(context.Background(), ServerConfig{
		BaseURL: srv.URL,
		Token:   "pat",
	}, ServerTrigger{
		TargetIDs: []string{"OPS-42"},
	})
	if err != nil {
		t.Fatalf("ServerTriggerIngest failed: %v", err)
	}
	if len(items) != 1 || items[0].TicketKey != "OPS-42" {
		t.Fatalf("unexpected items: %+v", items)
	}
}
