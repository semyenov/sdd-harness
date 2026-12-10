package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/contextpack"
)

func TestPackCmdPassesRepoFlag(t *testing.T) {
	var gotReq contextpack.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/context/pack" {
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(contextpack.Response{
			Materials: []contextpack.MaterialItem{},
		})
	}))
	defer srv.Close()

	var stdout bytes.Buffer
	cli := &CLI{
		URL:   srv.URL,
		Token: "test-token",
		out:   &stdout,
	}
	cmd := &PackCmd{
		Query: "auth flow",
		Repo:  "service-a",
		Limit: 8,
	}
	if err := cmd.Run(cli); err != nil {
		t.Fatalf("PackCmd.Run error: %v", err)
	}
	if gotReq.RepoName != "service-a" {
		t.Fatalf("got RepoName=%q, want %q", gotReq.RepoName, "service-a")
	}
	if gotReq.Query != "auth flow" {
		t.Fatalf("got Query=%q, want %q", gotReq.Query, "auth flow")
	}
}
