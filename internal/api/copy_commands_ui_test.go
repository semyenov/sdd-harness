package api

import (
	"strings"
	"testing"

	"github.com/sdd-harness/sdd-harness/internal/web"
)

func TestUIEnhanceCopyButtonsContract(t *testing.T) {
	t.Parallel()

	js := UIEnhanceJS()
	if strings.Contains(js, "innerHTML") {
		t.Fatal("ui_enhance.js must never use innerHTML")
	}
	requiredSnippets := []string{
		`replace(/\r?\n$/, "")`,
		`pre.closest(".ctx-codeblock")`,
		`codeblock.querySelector("[data-copy-code]")`,
		`copyText(text, btn)`,
		`ctx-inline-copy-btn`,
		`data-copy-text`,
		`fallbackCopy`,
	}
	for _, want := range requiredSnippets {
		if !strings.Contains(js, want) {
			t.Errorf("ui_enhance.js missing required copy behavior snippet %q", want)
		}
	}
}

func TestMarkdownFencedCodeBlockAndInlineCommandMarkup(t *testing.T) {
	t.Parallel()

	md := "Запустите `ctx apply --bundle` или блок:\n\n```sh\nctx apply --bundle\n```\n"
	rendered, err := web.RenderMarkdown(md)
	if err != nil {
		t.Fatalf("RenderMarkdown: %v", err)
	}
	html := string(rendered)
	if !strings.Contains(html, `<code>ctx apply --bundle</code>`) {
		t.Fatalf("expected inline command <code> markup, got:\n%s", html)
	}
	if strings.Count(html, `data-copy-code`) != 1 {
		t.Fatalf("expected exactly 1 data-copy-code button in fenced codeblock, got:\n%s", html)
	}
	if !strings.Contains(html, `class="ctx-codeblock"`) {
		t.Fatalf("expected .ctx-codeblock wrapper, got:\n%s", html)
	}
}
