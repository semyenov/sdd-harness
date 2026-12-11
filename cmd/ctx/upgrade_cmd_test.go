package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

func TestUpgradeCmdUsesEffectiveURL(t *testing.T) {
	ctxHome := t.TempDir()
	home := t.TempDir()
	t.Setenv("CTX_HOME", ctxHome)
	t.Setenv("HOME", home)
	t.Setenv("CONTROL_PLANE_URL", "")
	t.Setenv("SDD_CONFIG_PATH", "")
	t.Setenv("SDD_CREDENTIALS_PATH", "")

	var wrongHits atomic.Int32
	wrongSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wrongHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer wrongSrv.Close()

	var flagHits atomic.Int32
	flagSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flagHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/version" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version":             Version,
				"downloads_available": true,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer flagSrv.Close()

	// 1. config.yaml points to wrongSrv, --url points to flagSrv -> must hit flagSrv only.
	if err := ctxclient.SaveUserConfig(ctxclient.UserConfig{
		ControlPlaneURL: wrongSrv.URL,
	}); err != nil {
		t.Fatalf("SaveUserConfig: %v", err)
	}

	var out, errOut bytes.Buffer
	if err := runCLI([]string{"--url", flagSrv.URL, "upgrade", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx --url ... upgrade --json failed: %v (stderr=%s)", err, errOut.String())
	}
	if wrongHits.Load() != 0 {
		t.Fatalf("expected 0 hits to config.yaml wrongSrv, got %d", wrongHits.Load())
	}
	if flagHits.Load() == 0 {
		t.Fatalf("expected --url flagSrv to be contacted via cli.effectiveURL()")
	}
	var res ctxclient.UpgradeResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal upgrade json: %v (out=%s)", err, out.String())
	}
	if res.Updated || res.TargetVersion != Version {
		t.Fatalf("unexpected upgrade result: %+v", res)
	}

	// 2. Default config URL + active profile in credentials.json -> must hit profile server.
	var profileHits atomic.Int32
	profileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		profileHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/version" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version":             Version,
				"downloads_available": true,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer profileSrv.Close()

	if err := ctxclient.SaveUserConfig(ctxclient.UserConfig{
		ControlPlaneURL: ctxclient.DefaultControlPlaneURL,
	}); err != nil {
		t.Fatalf("SaveUserConfig default: %v", err)
	}
	cs := &ctxclient.CredentialsStore{Profiles: map[string]ctxclient.AuthProfile{}}
	if err := cs.SetProfile(ctxclient.AuthProfile{
		Name:      "prod",
		URL:       profileSrv.URL,
		Token:     "tok-prod",
		UpdatedAt: time.Now().UTC(),
	}, true); err != nil {
		t.Fatalf("SetProfile: %v", err)
	}
	if err := ctxclient.SaveCredentials(cs); err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}

	out.Reset()
	errOut.Reset()
	if err := runCLI([]string{"upgrade", "--json"}, nil, &out, &errOut); err != nil {
		t.Fatalf("ctx upgrade --json with active profile failed: %v (stderr=%s)", err, errOut.String())
	}
	if profileHits.Load() == 0 {
		t.Fatalf("expected active profile server to be contacted via cli.effectiveURL()")
	}
}
