package openviking

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnsureDirectoryIndex_Ignores409ResourceBusy(t *testing.T) {
	statusCode := http.StatusConflict
	body := `{"status":"error","error":{"code":"CONFLICT","message":"ResourceBusyError: directory is currently being indexed"}}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "test-key")
	if err := client.EnsureDirectoryIndex(context.Background(), "viking://resources/team/decisions/", "decisions"); err != nil {
		t.Fatalf("expected 409 ResourceBusyError to be treated as benign, got: %v", err)
	}

	statusCode = http.StatusInternalServerError
	body = `{"status":"error","error":{"code":"INTERNAL","message":"boom"}}`
	if err := client.EnsureDirectoryIndex(context.Background(), "viking://resources/team/decisions/", "decisions"); err == nil {
		t.Fatalf("expected 500 error to still fail")
	}
}
