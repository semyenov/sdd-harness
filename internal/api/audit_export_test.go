package api_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

func TestAuditExportCSV_RBAC(t *testing.T) {
	srv, _, _, _ := setupTestServer(t)
	defer srv.Close()

	// 1. Unauthenticated -> 401 Unauthorized.
	resp, err := http.Get(srv.URL + "/api/v1/audit/export.csv")
	if err != nil {
		t.Fatalf("GET unauth: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp.StatusCode)
	}

	// 2. Non-admin roles (member, viewer) -> 403 Forbidden.
	for _, tok := range []string{"tok-member", "tok-viewer"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit/export.csv", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", tok, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s status = %d, want 403 (body=%s)", tok, resp.StatusCode, string(body))
		}
		if strings.Contains(string(body), "occurred_at,actor_id") {
			t.Fatalf("%s unexpectedly received CSV header", tok)
		}
	}
}

func TestAuditExportCSV_StreamingMultiBatchAndFilters(t *testing.T) {
	srv, repo, _, _ := setupTestServer(t)
	defer srv.Close()

	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	const totalEvents = 620
	events := make([]contracts.AuditEvent, 0, totalEvents)
	for i := range totalEvents {
		sid := "sess-a"
		dec := "allow"
		if i%2 == 1 {
			sid = "sess-b"
			dec = "deny"
		}
		events = append(events, contracts.AuditEvent{
			OccurredAt: base.Add(time.Duration(i) * time.Second),
			ActorID:    "dev-1",
			AgentKind:  "codex",
			SessionID:  sid,
			Phase:      contracts.PhaseImplement,
			HookEvent:  "PreToolUse",
			ToolName:   "edit_file",
			Decision:   dec,
			Audience:   "team",
			Reason:     fmt.Sprintf("event-%03d", i),
		})
	}
	if err := repo.InsertAuditEvents(context.Background(), events); err != nil {
		t.Fatalf("InsertAuditEvents: %v", err)
	}

	// Full streaming export (>1 batch of 500).
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit/export.csv", nil)
	req.Header.Set("Authorization", "Bearer tok-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET export: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/csv; charset=utf-8", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="audit-export.csv"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}

	rows, err := csv.NewReader(resp.Body).ReadAll()
	if err != nil {
		t.Fatalf("csv.ReadAll: %v", err)
	}
	if len(rows) != totalEvents+1 {
		t.Fatalf("got %d CSV rows (including header), want %d", len(rows), totalEvents+1)
	}
	if rows[0][0] != "occurred_at" || rows[0][9] != "reason" {
		t.Fatalf("unexpected header: %v", rows[0])
	}
	// Newest first: event-619 first, event-000 last.
	if rows[1][9] != "event-619" {
		t.Fatalf("first data row reason = %q, want event-619", rows[1][9])
	}
	if rows[totalEvents][9] != "event-000" {
		t.Fatalf("last data row reason = %q, want event-000", rows[totalEvents][9])
	}

	// Filtered export: session_id=sess-b&decision=deny&from=...&to=...
	fromQ := base.Add(10 * time.Second).Format(time.RFC3339)
	toQ := base.Add(19 * time.Second).Format(time.RFC3339)
	fReq, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/audit/export.csv?session_id=sess-b&decision=deny&from=%s&to=%s", srv.URL, fromQ, toQ), nil)
	fReq.Header.Set("Authorization", "Bearer tok-admin")
	fResp, err := http.DefaultClient.Do(fReq)
	if err != nil {
		t.Fatalf("GET filtered: %v", err)
	}
	defer func() { _ = fResp.Body.Close() }()
	if fResp.StatusCode != http.StatusOK {
		t.Fatalf("filtered status = %d, want 200", fResp.StatusCode)
	}
	fRows, err := csv.NewReader(fResp.Body).ReadAll()
	if err != nil {
		t.Fatalf("csv.ReadAll filtered: %v", err)
	}
	// Indices 11, 13, 15, 17, 19 => 5 rows + header = 6.
	if len(fRows) != 6 {
		t.Fatalf("filtered rows = %d, want 6", len(fRows))
	}
}

func TestAuditExportCSV_PIIRedactionAndFormulaInjection(t *testing.T) {
	srv, repo, _, _ := setupTestServer(t)
	defer srv.Close()

	base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)
	events := []contracts.AuditEvent{
		{
			OccurredAt: base.Add(1 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-pii",
			Decision:   "deny",
			Reason:     "contact alice@example.com or +7 999 123-45-67",
			FilePath:   "/tmp/alice@example.com.txt",
		},
		{
			OccurredAt: base.Add(2 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-fi",
			Decision:   "deny",
			Reason:     "=CMD|' /C calc'!A0",
		},
		{
			OccurredAt: base.Add(3 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-fi",
			Decision:   "deny",
			Reason:     "+1+1",
		},
		{
			OccurredAt: base.Add(4 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-fi",
			Decision:   "deny",
			Reason:     "-2+3",
		},
		{
			OccurredAt: base.Add(5 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-fi",
			Decision:   "deny",
			Reason:     "@SUM(1+1)",
		},
		{
			OccurredAt: base.Add(6 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-fi",
			Decision:   "deny",
			Reason:     "  =HYPERLINK(\"http://evil\")",
		},
		{
			OccurredAt: base.Add(7 * time.Second),
			ActorID:    "dev-1",
			SessionID:  "s-ok",
			Decision:   "allow",
			Reason:     "normal reason",
		},
	}
	if err := repo.InsertAuditEvents(context.Background(), events); err != nil {
		t.Fatalf("InsertAuditEvents: %v", err)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit/export.csv", nil)
	req.Header.Set("Authorization", "Bearer tok-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET export: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	rawBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	raw := string(rawBytes)
	if strings.Contains(raw, "alice@example.com") || strings.Contains(raw, "123-45-67") {
		t.Fatalf("raw PII leaked into CSV export: %s", raw)
	}

	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil {
		t.Fatalf("csv.ReadAll: %v", err)
	}
	// Ordered newest-first: rows[1] is event 7 ("normal reason"), ..., rows[7] is event 1 (PII).
	if rows[1][9] != "normal reason" {
		t.Fatalf("normal reason mutated: %q", rows[1][9])
	}
	wantFormulas := []string{
		`'  =HYPERLINK("http://evil")`,
		`'@SUM(1+1)`,
		`'-2+3`,
		`'+1+1`,
		`'=CMD|' /C calc'!A0`,
	}
	for i, want := range wantFormulas {
		got := rows[2+i][9]
		if got != want {
			t.Fatalf("formula row %d: got %q, want %q", i, got, want)
		}
	}
	piiRow := rows[7]
	if !strings.Contains(piiRow[9], "[REDACTED:EMAIL]") || !strings.Contains(piiRow[9], "[REDACTED:PHONE]") {
		t.Fatalf("PII not redacted in reason: %q", piiRow[9])
	}
	if !strings.Contains(piiRow[10], "[REDACTED:EMAIL]") {
		t.Fatalf("PII not redacted in file_path: %q", piiRow[10])
	}
}

func TestAuditExportCSV_EdgeCasesValidationAndEmpty(t *testing.T) {
	srv, repo, _, _ := setupTestServer(t)
	defer srv.Close()

	// 1. Empty DB -> 200 OK with header row only.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit/export.csv", nil)
	req.Header.Set("Authorization", "Bearer tok-admin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET empty: %v", err)
	}
	rows, err := csv.NewReader(resp.Body).ReadAll()
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("csv.ReadAll empty: %v", err)
	}
	if resp.StatusCode != http.StatusOK || len(rows) != 1 {
		t.Fatalf("empty export: status=%d rows=%d, want 200 and 1 header row", resp.StatusCode, len(rows))
	}

	// 2. Invalid from/to and from > to -> 400 Bad Request.
	for _, query := range []string{
		"?from=not-a-date",
		"?to=not-a-date",
		"?from=2026-06-02T12:00:00Z&to=2026-06-01T12:00:00Z",
	} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit/export.csv"+query, nil)
		req.Header.Set("Authorization", "Bearer tok-admin")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", query, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("query %s: status=%d, want 400", query, resp.StatusCode)
		}
	}

	// 3. Leading spaces + tab/CR and UTF-8/Cyrillic/newlines/quotes.
	base := time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC)
	_ = repo.InsertAuditEvents(context.Background(), []contracts.AuditEvent{
		{OccurredAt: base.Add(1 * time.Second), ActorID: "a1", SessionID: "s1", Decision: "allow", Reason: " \tpayload"},
		{OccurredAt: base.Add(2 * time.Second), ActorID: "a1", SessionID: "s1", Decision: "allow", Reason: "\rpayload"},
		{OccurredAt: base.Add(3 * time.Second), ActorID: "a1", SessionID: "s1", Decision: "allow", Reason: "Кириллица, \"кавычки\"\nновая строка"},
	})
	req, _ = http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit/export.csv", nil)
	req.Header.Set("Authorization", "Bearer tok-admin")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET edge: %v", err)
	}
	edgeRows, err := csv.NewReader(resp.Body).ReadAll()
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("csv.ReadAll edge: %v", err)
	}
	if len(edgeRows) != 4 {
		t.Fatalf("edgeRows=%d, want 4", len(edgeRows))
	}
	if edgeRows[1][9] != "Кириллица, \"кавычки\"\nновая строка" {
		t.Fatalf("cyrillic/multiline mismatch: %q", edgeRows[1][9])
	}
	if edgeRows[2][9] != "'\rpayload" {
		t.Fatalf("CR prefix not escaped: %q", edgeRows[2][9])
	}
	if edgeRows[3][9] != "' \tpayload" {
		t.Fatalf("space+tab prefix not escaped: %q", edgeRows[3][9])
	}
}
