package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCmdkOpenAndMobileTOCHiddenOnDesktop(t *testing.T) {
	t.Parallel()

	jsRaw, err := os.ReadFile(filepath.Join("templates", "ui_enhance.js"))
	if err != nil {
		t.Fatalf("read ui_enhance.js: %v", err)
	}
	js := string(jsRaw)
	if !strings.Contains(js, "const { cmdk, cmdkInput, cmdkList } = getCmdkEls();") {
		t.Errorf("openCmdk() must destructure cmdkList from getCmdkEls() to avoid ReferenceError")
	}

	cssRaw, err := os.ReadFile(filepath.Join("templates", "styles.css"))
	if err != nil {
		t.Fatalf("read styles.css: %v", err)
	}
	css := string(cssRaw)
	if strings.Contains(css, ".tg-toc-mobile {\n  list-style: none;\n  padding: 8px 0 0;\n  margin: 0;\n  display: grid;") {
		t.Errorf("styles.css must not override .tg-toc-mobile with display: grid on desktop")
	}
}
