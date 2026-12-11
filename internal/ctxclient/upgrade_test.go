package ctxclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeBinaryWindowsExeSuffix(t *testing.T) {
	t.Parallel()
	winBin := []byte("MZ-fake-windows-ctx-binary")
	sum := sha256.Sum256(winBin)
	goodSHA := hex.EncodeToString(sum[:])

	var requestedPaths []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPaths = append(requestedPaths, r.URL.Path)
		switch r.URL.Path {
		case "/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  ctx-windows-amd64.exe\n", goodSHA)
		case "/ctx-windows-amd64.exe":
			_, _ = w.Write(winBin)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()

	target := filepath.Join(t.TempDir(), "ctx.exe")
	if err := os.WriteFile(target, []byte("old-win-bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := UpgradeBinary(context.Background(), UpgradeOptions{
		ReleaseURL: ts.URL,
		TargetPath: target,
		GOOS:       "windows",
		GOARCH:     "amd64",
	})
	if err != nil {
		t.Fatalf("UpgradeBinary windows failed: %v (requested=%v)", err, requestedPaths)
	}
	if !res.Updated || res.AssetName != "ctx-windows-amd64.exe" || res.SHA256 != goodSHA {
		t.Fatalf("unexpected windows upgrade result: %+v", res)
	}
	gotBin, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBin) != string(winBin) {
		t.Fatalf("expected replaced windows binary, got %q", string(gotBin))
	}
}
