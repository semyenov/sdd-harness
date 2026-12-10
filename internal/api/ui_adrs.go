package api

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

func registerADRUIRoutes(r chi.Router, deps Dependencies) {
	r.Get("/adrs", func(w http.ResponseWriter, req *http.Request) {
		if res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req); err != nil || res == nil || res.Actor == nil {
			renderLoginPage(w, req.Context())
			return
		}
		q := req.URL.Query()
		filter := contracts.ADRFilter{
			ProjectID: strings.TrimSpace(q.Get("project_id")),
			Scope:     contracts.ADRScope(strings.TrimSpace(q.Get("scope"))),
			RepoName:  strings.TrimSpace(q.Get("repo_name")),
			Status:    contracts.ADRStatus(strings.TrimSpace(q.Get("status"))),
			TicketKey: strings.TrimSpace(q.Get("ticket_key")),
			C4Ref:     strings.TrimSpace(q.Get("c4_ref")),
			Query:     strings.TrimSpace(q.Get("q")),
		}
		items, err := deps.Repo.ListADRs(req.Context(), filter)
		if err != nil {
			http.Error(w, "failed to load ADRs", http.StatusInternalServerError)
			return
		}
		var b strings.Builder
		b.WriteString("<!doctype html><html lang=\"ru\"><head><meta charset=\"utf-8\"><title>Решения (ADR) — CTX</title></head><body>")
		b.WriteString("<main><h1>Решения (ADR)</h1>")
		b.WriteString("<p>Навигация: <code>g d</code></p>")
		if len(items) == 0 {
			b.WriteString("<p>ADR не найдены.</p>")
		} else {
			b.WriteString("<ul>")
			for _, a := range items {
				drift := ""
				if a.CurrentSHA256 != "" && a.ApprovedSHA256 != a.CurrentSHA256 {
					drift = " [unapproved]"
				}
				fmt.Fprintf(&b,
					`<li><a href="/adrs/%s">%s</a> <span>[%s]</span> <span>(%s / %s)</span>%s</li>`,
					html.EscapeString(a.ID),
					html.EscapeString(a.Title),
					html.EscapeString(string(a.Status)),
					html.EscapeString(a.ProjectID),
					html.EscapeString(string(a.Scope)),
					html.EscapeString(drift),
				)
			}
			b.WriteString("</ul>")
		}
		b.WriteString("</main></body></html>")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(b.String()))
	})

	r.Get("/adrs/{id}", func(w http.ResponseWriter, req *http.Request) {
		if res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req); err != nil || res == nil || res.Actor == nil {
			renderLoginPage(w, req.Context())
			return
		}
		id := strings.TrimSpace(chi.URLParam(req, "id"))
		rec, err := deps.Repo.GetADR(req.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.Error(w, "ADR not found", http.StatusNotFound)
				return
			}
			http.Error(w, "failed to load ADR", http.StatusInternalServerError)
			return
		}
		var b strings.Builder
		b.WriteString("<!doctype html><html lang=\"ru\"><head><meta charset=\"utf-8\"><title>")
		b.WriteString(html.EscapeString(rec.Title))
		b.WriteString(" — ADR — CTX</title></head><body><main>")
		fmt.Fprintf(&b, "<h1>%s</h1>", html.EscapeString(rec.Title))
		fmt.Fprintf(&b, "<p>Project: %s | Scope: %s | Status: %s | Repo: %s | Path: %s</p>",
			html.EscapeString(rec.ProjectID),
			html.EscapeString(string(rec.Scope)),
			html.EscapeString(string(rec.Status)),
			html.EscapeString(rec.RepoName),
			html.EscapeString(rec.SourcePath),
		)
		if len(rec.AffectsC4) > 0 {
			fmt.Fprintf(&b, "<section><h2>Affects C4</h2><p>%s</p></section>", html.EscapeString(strings.Join(rec.AffectsC4, ", ")))
		}
		if len(rec.DiagramRefs) > 0 {
			fmt.Fprintf(&b, "<section><h2>Diagrams</h2><p>%s</p></section>", html.EscapeString(strings.Join(rec.DiagramRefs, ", ")))
		}
		if len(rec.EvidenceRefs) > 0 {
			b.WriteString("<section><h2>Evidence</h2><ul>")
			for _, e := range rec.EvidenceRefs {
				fmt.Fprintf(&b, "<li>%s: %s</li>", html.EscapeString(e.Kind), html.EscapeString(e.Ref))
			}
			b.WriteString("</ul></section>")
		}
		if len(rec.ParseWarnings) > 0 {
			b.WriteString("<section><h2>Parse Warnings</h2><ul>")
			for _, pw := range rec.ParseWarnings {
				fmt.Fprintf(&b, "<li>%s: %s</li>", html.EscapeString(pw.Code), html.EscapeString(pw.Message))
			}
			b.WriteString("</ul></section>")
		}
		if len(rec.OutgoingLinks) > 0 || len(rec.IncomingLinks) > 0 {
			b.WriteString("<section><h2>Links</h2><ul>")
			for _, l := range rec.OutgoingLinks {
				fmt.Fprintf(&b, `<li>%s -> <a href="/adrs/%s">%s</a></li>`, html.EscapeString(string(l.Kind)), html.EscapeString(l.ToADRID), html.EscapeString(l.ToADRID))
			}
			for _, l := range rec.IncomingLinks {
				fmt.Fprintf(&b, `<li><a href="/adrs/%s">%s</a> -> %s</li>`, html.EscapeString(l.FromADRID), html.EscapeString(l.FromADRID), html.EscapeString(string(l.Kind)))
			}
			b.WriteString("</ul></section>")
		}
		fmt.Fprintf(&b, "<article><pre>%s</pre></article>", html.EscapeString(rec.BodyMD))
		b.WriteString("</main></body></html>")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(b.String()))
	})
}
