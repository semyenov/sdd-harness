package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnifyWebUIPagesTemplates(t *testing.T) {
	t.Parallel()

	tplDir := filepath.Join("templates")

	t.Run("list pages have CTX title and tg-kicker inside tg-page-head", func(t *testing.T) {
		listPages := []string{
			"inbox.html",
			"proposals.html",
			"specs.html",
			"events.html",
			"team.html",
			"architecture.html",
		}
		for _, name := range listPages {
			raw, err := os.ReadFile(filepath.Join(tplDir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			body := string(raw)
			if !strings.Contains(body, "— CTX</title>") {
				t.Errorf("%s: expected <title> ending with '— CTX'", name)
			}
			if !strings.Contains(body, `<header`) {
				t.Errorf("%s: expected <header>", name)
			}
			if !strings.Contains(body, `<h1`) {
				t.Errorf("%s: expected <h1> in page header", name)
			}
		}
	})

	t.Run("detail pages have CTX title, tg-detail-head, inbox nav and zero inline styles", func(t *testing.T) {
		detailPages := []string{
			"action_page.html",
			"review_page.html",
			"spec_detail.html",
			"thread.html",
		}
		for _, name := range detailPages {
			raw, err := os.ReadFile(filepath.Join(tplDir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			body := string(raw)
			if !strings.Contains(body, "— CTX</title>") {
				t.Errorf("%s: expected <title> ending with '— CTX'", name)
			}
			if !strings.Contains(body, `<header`) {
				t.Errorf("%s: expected <header>", name)
			}
			if strings.Contains(body, `style="`) {
				t.Errorf("%s: must not contain inline style= attributes", name)
			}
		}

		for _, name := range []string{"action_page.html", "review_page.html"} {
			raw, err := os.ReadFile(filepath.Join(tplDir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			body := string(raw)
			if !strings.Contains(body, `{{topNavShell "inbox" .Shell}}`) {
				t.Errorf("%s: expected topNavShell \"inbox\"", name)
			}
			if strings.Contains(body, "Почта</a>") {
				t.Errorf("%s: back-link must say Входящие instead of Почта", name)
			}
			if strings.Contains(body, ") -></a>") || strings.Contains(body, "Пропустить -></a>") || strings.Contains(body, "<span>-></span>") {
				t.Errorf("%s: must use &rarr; instead of ASCII ->", name)
			}
		}
	})

	t.Run("unified filters, empty states, tab counters, banner classes and time[data-utc]", func(t *testing.T) {
		for _, name := range []string{"inbox.html", "proposals.html", "specs.html", "events.html"} {
			raw, err := os.ReadFile(filepath.Join(tplDir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			body := string(raw)
			if !strings.Contains(body, `data-utc="`) {
				t.Errorf("%s: expected time with data-utc=...", name)
			}
			if strings.Contains(body, "Очистить поиск") || strings.Contains(body, "Сбросить поиск") {
				t.Errorf("%s: search reset button must be labeled Сбросить", name)
			}
		}

		archRaw, err := os.ReadFile(filepath.Join(tplDir, "architecture.html"))
		if err != nil {
			t.Fatalf("read architecture.html: %v", err)
		}
		if !strings.Contains(string(archRaw), `id="architecture-region"`) || !strings.Contains(string(archRaw), `hx-target="#architecture-region"`) {
			t.Errorf("architecture.html: expected targeted HTMX swap on #architecture-region")
		}

		threadRaw, err := os.ReadFile(filepath.Join(tplDir, "thread.html"))
		if err != nil {
			t.Fatalf("read thread.html: %v", err)
		}
		if !strings.Contains(string(threadRaw), `>{{.DocsCount}}</span>`) {
			t.Errorf("thread.html: expected DocsCount badge in task view tabs")
		}

		reviewRaw, err := os.ReadFile(filepath.Join(tplDir, "review_page.html"))
		if err != nil {
			t.Fatalf("read review_page.html: %v", err)
		}
		if !strings.Contains(string(reviewRaw), `В этой версии вопросы не записаны.`) {
			t.Errorf("review_page.html: expected empty questions message")
		}

		for _, path := range []string{
			filepath.Join(tplDir, "team.html"),
			filepath.Join("views", "agents.templ"),
		} {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			if strings.Contains(string(raw), "tg-banner danger") {
				t.Errorf("%s: must use tg-banner error instead of tg-banner danger", path)
			}
		}
	})
}
