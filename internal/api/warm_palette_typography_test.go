package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWarmTerracottaPaletteAndTypography(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("templates", "styles.css"))
	if err != nil {
		t.Fatalf("read styles.css: %v", err)
	}
	css := string(raw)

	for _, want := range []string{
		"--accent: #b5522d;",
		"--ok-text: #3d6342;",
		"--accent: #e08a64;",
		"--ok-text: #9ec4a3;",
		"letter-spacing: -0.025em;",
		".tg-page-head .tg-subtitle",
		"border: 1px solid var(--border);",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing expected token/rule %q", want)
		}
	}

	for _, forbid := range []string{
		"#096b60",
		"#8bdac8",
		"#1f9d63",
		"#34d399",
	} {
		if strings.Contains(css, forbid) {
			t.Errorf("styles.css still contains legacy teal/emerald color %q", forbid)
		}
	}
}
