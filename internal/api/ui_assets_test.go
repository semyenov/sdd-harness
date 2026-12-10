package api

import (
	"bytes"
	"strings"
	"testing"
)

func TestUIEnhanceJSBundleAssembly(t *testing.T) {
	t.Parallel()

	raw1, err := buildUIEnhanceJS(templateFS)
	if err != nil {
		t.Fatalf("buildUIEnhanceJS(1): %v", err)
	}
	raw2, err := buildUIEnhanceJS(templateFS)
	if err != nil {
		t.Fatalf("buildUIEnhanceJS(2): %v", err)
	}
	if !bytes.Equal(raw1, raw2) {
		t.Fatalf("buildUIEnhanceJS is not deterministic")
	}
	if string(raw1) != uiEnhanceJS {
		t.Fatalf("uiEnhanceJS does not match buildUIEnhanceJS output")
	}
	if !bytes.Equal(uiAssets.uiEnhance.body, raw1) {
		t.Fatalf("uiAssets.uiEnhance.body does not match buildUIEnhanceJS output")
	}
	if !strings.HasPrefix(uiAssets.uiEnhance.path, "/assets/ui_enhance.") || !strings.HasSuffix(uiAssets.uiEnhance.path, ".js") {
		t.Fatalf("unexpected ui_enhance asset path: %q", uiAssets.uiEnhance.path)
	}
	if strings.Contains(uiEnhanceJS, "innerHTML") {
		t.Fatalf("ui_enhance bundle must not use innerHTML")
	}
	if !strings.HasPrefix(uiEnhanceJS, "(function() {") {
		t.Fatalf("ui_enhance bundle must start with IIFE")
	}
	if !strings.HasSuffix(strings.TrimSpace(uiEnhanceJS), "})();") {
		t.Fatalf("ui_enhance bundle must end with IIFE closure")
	}
	for _, mod := range uiEnhanceModuleFiles {
		part, err := templateFS.ReadFile(mod)
		if err != nil {
			t.Fatalf("read module %s: %v", mod, err)
		}
		lines := bytes.Count(part, []byte{'\n'})
		if lines >= 1000 {
			t.Errorf("module %s has %d lines, want < 1000", mod, lines)
		}
	}
}
