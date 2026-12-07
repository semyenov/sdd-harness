package api

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var safeMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
)

func renderSafeMarkdown(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := safeMarkdown.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

const telegraphBaseCSS = `
:root {
  color-scheme: light dark;
  --bg: #fafafa;
  --card: #ffffff;
  --surface: #f2f3f5;
  --text: #151618;
  --muted: #646770;
  --border: #e3e5e8;
  --accent: #2563eb;
  --accent-hover: #1d4ed8;
  --accent-soft: #eff6ff;
  --accent-text: #ffffff;
  --link: #2563eb;
  --danger: #dc2626;
  --ok-bg: #ecfdf3;
  --ok-border: #abefc6;
  --ok-text: #067647;
  --warn-bg: #fffaeb;
  --warn-border: #fedf89;
  --warn-text: #b54708;
  --code-bg: #f3f4f6;
  --shadow-sm: 0 1px 2px rgba(16, 24, 40, 0.04);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0e0f12;
    --card: #15171c;
    --surface: #1d2027;
    --text: #eef0f4;
    --muted: #9398a4;
    --border: #262a33;
    --accent: #3b82f6;
    --accent-hover: #60a5fa;
    --accent-soft: rgba(59, 130, 246, 0.14);
    --accent-text: #ffffff;
    --link: #7cb3ff;
    --danger: #f87171;
    --ok-bg: rgba(16, 185, 129, 0.11);
    --ok-border: rgba(52, 211, 153, 0.28);
    --ok-text: #6ee7b7;
    --warn-bg: rgba(245, 158, 11, 0.11);
    --warn-border: rgba(251, 191, 36, 0.28);
    --warn-text: #fcd34d;
    --code-bg: #1a1d24;
    --shadow-sm: none;
  }
}
* { box-sizing: border-box; }
body {
  margin: 0;
  background: var(--bg);
  color: var(--text);
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", "Segoe UI", Roboto, sans-serif;
  font-size: 15px;
  line-height: 1.62;
  -webkit-font-smoothing: antialiased;
}
a { color: var(--link); text-decoration: none; }
a:hover { text-decoration: underline; }
main.tg-article {
  max-width: 780px;
  margin: 0 auto;
  padding: 28px 20px 88px;
}
.tg-kicker {
  font-size: 13px;
  color: var(--muted);
  margin-bottom: 10px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.tg-pill {
  display: inline-flex;
  align-items: center;
  padding: 2px 9px;
  border-radius: 6px;
  border: 1px solid var(--border);
  background: var(--surface);
  font-size: 12px;
  font-weight: 500;
  line-height: 1.45;
  color: var(--muted);
}
.tg-pill-accent {
  background: var(--accent-soft);
  border-color: transparent;
  color: var(--link);
  font-weight: 600;
}
.tg-pill-ok, .tg-answered {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok-text);
}
.tg-pill-warn, .tg-stale {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn-text);
}
h1.tg-title {
  font-family: -apple-system, BlinkMacSystemFont, "SF Pro Display", "Inter", "Segoe UI", Roboto, sans-serif;
  font-size: clamp(24px, 3.4vw, 32px);
  line-height: 1.24;
  font-weight: 700;
  margin: 0 0 8px;
  letter-spacing: -0.02em;
}
.tg-subtitle {
  font-size: 15.5px;
  color: var(--muted);
  margin: 0 0 24px;
  line-height: 1.55;
}
.tg-body {
  font-size: 15.5px;
  line-height: 1.7;
  margin-bottom: 28px;
  color: var(--text);
}
.tg-body h2 {
  font-size: 19px;
  font-weight: 650;
  margin: 26px 0 10px;
  line-height: 1.32;
  letter-spacing: -0.01em;
}
.tg-body h3 {
  font-size: 16px;
  font-weight: 600;
  margin: 20px 0 8px;
  line-height: 1.35;
}
.tg-body p { margin: 0 0 12px; }
.tg-body ul, .tg-body ol { margin: 0 0 14px; padding-left: 22px; }
.tg-body li { margin-bottom: 5px; }
.tg-body pre {
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 13px 15px;
  overflow-x: auto;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 13px;
  line-height: 1.55;
}
.tg-body code, code {
  background: var(--code-bg);
  padding: 1px 5px;
  border-radius: 4px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 0.88em;
}
.tg-body pre code { background: transparent; padding: 0; }
.tg-body blockquote {
  margin: 14px 0;
  padding: 4px 14px;
  border-left: 3px solid var(--border);
  color: var(--muted);
}
.tg-body table {
  width: 100%;
  border-collapse: collapse;
  margin: 16px 0;
  font-size: 14px;
}
.tg-body th, .tg-body td {
  border: 1px solid var(--border);
  padding: 8px 10px;
  text-align: left;
}
.tg-section {
  border-top: 1px solid var(--border);
  padding-top: 22px;
  margin-top: 26px;
}
.tg-section-title {
  font-size: 12px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.06em;
  color: var(--muted);
  margin: 0 0 14px;
}
.tg-sources {
  list-style: none;
  padding: 0;
  margin: 0;
  display: grid;
  gap: 10px;
}
.tg-source {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  padding: 12px 14px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--card);
  box-shadow: var(--shadow-sm);
  font-size: 14px;
}
.tg-source code {
  font-size: 12px;
  color: var(--muted);
}
.tg-options {
  display: grid;
  gap: 10px;
  margin-bottom: 18px;
}
label.tg-option {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 14px 16px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--card);
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}
label.tg-option:hover { border-color: var(--accent); background: var(--surface); }
label.tg-option input { margin-top: 4px; transform: scale(1.08); }
.tg-option-label { font-weight: 600; display: block; }
.tg-option-desc { font-size: 13.5px; color: var(--muted); display: block; margin-top: 2px; }
.tg-confirm-grid {
  display: grid;
  gap: 10px;
  margin-top: 12px;
}
.tg-confirm-card {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--card);
}
textarea.tg-comment, input.tg-input, select.tg-select {
  width: 100%;
  padding: 10px 13px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--card);
  color: var(--text);
  font: inherit;
  font-size: 14.5px;
  transition: border-color 0.15s ease;
}
textarea.tg-comment:focus, input.tg-input:focus, select.tg-select:focus {
  outline: none;
  border-color: var(--accent);
}
textarea.tg-comment, input.tg-input { margin-bottom: 14px; }
button.tg-btn {
  appearance: none;
  border: 1px solid var(--accent);
  background: var(--accent);
  color: var(--accent-text);
  font: inherit;
  font-size: 14px;
  font-weight: 600;
  padding: 9px 16px;
  border-radius: 8px;
  cursor: pointer;
  transition: background 0.15s ease, border-color 0.15s ease;
}
button.tg-btn:hover { background: var(--accent-hover); border-color: var(--accent-hover); }
button.tg-btn.secondary {
  background: var(--surface);
  color: var(--text);
  border-color: var(--border);
}
button.tg-btn.danger {
  background: var(--danger);
  border-color: var(--danger);
  color: #ffffff;
}
button.tg-btn:disabled { opacity: 0.55; cursor: not-allowed; }
.tg-banner {
  padding: 14px 16px;
  border-radius: 10px;
  border: 1px solid var(--ok-border);
  background: var(--ok-bg);
  color: var(--ok-text);
  font-size: 14px;
  margin: 16px 0;
}
.tg-banner.neutral {
  border-color: var(--border);
  background: var(--card);
  color: var(--muted);
}
.tg-banner.warn {
  border-color: var(--warn-border);
  background: var(--warn-bg);
  color: var(--warn-text);
}
.tg-banner.error {
  border-color: var(--danger);
  background: var(--card);
  color: var(--danger);
}
.tg-req-list {
  list-style: none;
  padding: 0;
  margin: 0;
  display: grid;
  gap: 10px;
}
.tg-req-item {
  padding: 12px 14px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--card);
}
.tg-req-key {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12.5px;
  color: var(--muted);
  margin-bottom: 4px;
}
.tg-footer {
  margin-top: 40px;
  padding-top: 16px;
  border-top: 1px solid var(--border);
  font-size: 12.5px;
  color: var(--muted);
  word-break: break-all;
}
details.tg-details {
  margin-top: 14px;
  font-size: 14px;
}
details.tg-details pre {
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: 8px;
  padding: 12px;
  overflow-x: auto;
  font-size: 12.5px;
}
.tg-topnav {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px 16px;
  margin: 0 0 28px;
  padding-bottom: 14px;
  border-bottom: 1px solid var(--border);
  font-size: 13.5px;
}
.tg-topnav-links {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
}
.tg-topnav a {
  color: var(--muted);
  text-decoration: none;
  font-weight: 500;
  padding: 5px 10px;
  border-radius: 7px;
  border: 1px solid transparent;
  transition: color 0.15s ease, background 0.15s ease;
}
.tg-topnav a:hover { color: var(--text); background: var(--surface); text-decoration: none; }
.tg-topnav a.active { color: var(--text); background: var(--surface); border-color: var(--border); font-weight: 600; }
.tg-topnav .tg-brand {
  color: var(--text);
  font-weight: 700;
  font-size: 14.5px;
  letter-spacing: -0.01em;
}
.tg-mail-list { list-style: none; padding: 0; margin: 0; display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.tg-mail-item {
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 16px 18px;
  background: var(--card);
  box-shadow: var(--shadow-sm);
  min-width: 0;
  transition: border-color 0.15s ease;
}
.tg-mail-item:hover { border-color: var(--muted); }
.tg-mail-item a.tg-mail-title {
  font-size: 17px;
  font-weight: 650;
  color: var(--text);
  text-decoration: none;
  display: block;
  margin: 8px 0 4px;
  line-height: 1.35;
}
.tg-mail-item a.tg-mail-title:hover { color: var(--link); text-decoration: none; }
.tg-mail-meta {
  font-size: 13px;
  color: var(--muted);
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
`

func hubTopNavHTML(active string) string {
	cls := func(name string) string {
		if active == name {
			return ` class="active"`
		}
		return ""
	}
	return `<nav class="tg-topnav" aria-label="Разделы">` +
		`<span class="tg-brand">SDD Harness</span>` +
		`<span class="tg-topnav-links">` +
		`<a href="/inbox"` + cls("inbox") + `>Входящие</a>` +
		`<a href="/inbox?scope=all"` + cls("archive") + `>Все и архив</a>` +
		`<a href="/tasks"` + cls("tasks") + `>Задачи</a>` +
		`<a href="/specs"` + cls("specs") + `>Спецификации</a>` +
		`</span>` +
		`</nav>`
}

var loginPageTmpl = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Вход — SDD Harness</title>
  <style>` + telegraphBaseCSS + `</style>
</head>
<body>
  <main class="tg-article">
    <div class="tg-kicker"><span class="tg-pill">SDD Harness</span></div>
    <h1 class="tg-title">Подтвердите вход</h1>
    <p class="tg-subtitle">Введите ваш токен участника control-plane, чтобы открыть страницу и записать решение. Токен передается в HttpOnly-сессию и не сохраняется в хранилище браузера.</p>
    <form id="login-form">
      <input id="token-input" class="tg-input" type="password" autocomplete="off" placeholder="Токен участника" required>
      <button id="login-btn" class="tg-btn" type="submit">Войти и открыть страницу</button>
    </form>
    <p id="login-error" class="tg-banner error" style="display:none" role="alert"></p>
  </main>
  <script>
    const form = document.getElementById("login-form");
    const input = document.getElementById("token-input");
    const btn = document.getElementById("login-btn");
    const errBox = document.getElementById("login-error");
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      errBox.style.display = "none";
      btn.disabled = true;
      try {
        const res = await fetch("/api/v1/auth/session", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          credentials: "same-origin",
          body: JSON.stringify({ token: input.value.trim() }),
        });
        if (!res.ok) {
          throw new Error("Неверный токен или неактивная учетная запись.");
        }
        window.location.reload();
      } catch (e) {
        errBox.textContent = e instanceof Error ? e.message : "Ошибка входа.";
        errBox.style.display = "block";
        btn.disabled = false;
      }
    });
  </script>
</body>
</html>`))

type actionPageSourceView struct {
	Title      string
	URI        string
	MaterialID string
	ShortSHA   string
	Status     string
}

type actionPageOptionView struct {
	ID          string
	Label       string
	Description string
	Style       string
}

type actionPageView struct {
	ID               string
	Title            string
	Subtitle         string
	CreatedBy        string
	RecipientActorID string
	AudienceLabel    string
	IsRestricted     bool
	RefLabel         string
	VersionRef       string
	LatestVersion    string
	StaleVersion     bool
	InboxPath        string
	ThreadPath       string
	ReviewPath       string
	ParentSummary    string
	ParentPath       string
	CreatedAt        string
	TaskLabel        string
	BodyHTML         template.HTML
	Mode             string
	Options          []actionPageOptionView
	Sources          []actionPageSourceView
	AllowComment     bool
	ContentSHA256    string
	ShortSHA         string
	Status           string
	CSRFToken        string
	CanRespond       bool
	ReadOnlyReason   string
	SelectedLabels   []string
	ResponseActor    string
	ResponseComment  string
	ResponseTime     string
	ResponseSHA      string
	ClosedBy         string
	CloseReason      string
	ClosedAt         string
	ErrorMessage     string
}

var actionPageTmpl = template.Must(template.New("action_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} — SDD Harness</title>
  <style>` + telegraphBaseCSS + `</style>
</head>
<body>
  <main class="tg-article">
    ` + hubTopNavHTML("") + `
    <div class="tg-kicker">
      <a href="{{.InboxPath}}" style="color:inherit;text-decoration:none">&larr; Входящие</a>
      <span>·</span>
      <span class="tg-pill {{if eq .Status "answered"}}tg-pill-ok{{else if eq .Status "closed"}}{{else}}tg-pill-warn{{end}}">{{if eq .Status "answered"}}Ответ записан{{else if eq .Status "closed"}}Закрыт{{else}}Ожидает решения{{end}}</span>
      {{if .TaskLabel}}<span class="tg-pill tg-pill-accent">{{.TaskLabel}}</span>{{end}}
      {{if .RefLabel}}<span class="tg-pill">{{.RefLabel}}</span>{{end}}
      {{if .AudienceLabel}}<span class="tg-pill">{{.AudienceLabel}}</span>{{end}}
      <span>Автор: {{.CreatedBy}}</span>
      {{if .RecipientActorID}}<span>· Кому: {{.RecipientActorID}}</span>{{end}}
      <span>·</span>
      <span>{{.CreatedAt}}</span>
    </div>
    {{if .StaleVersion}}
    <div class="tg-banner warn" role="status">Вопрос относится к версии <code>{{.VersionRef}}</code>, но уже существует более новая версия <code>{{.LatestVersion}}</code>.</div>
    {{end}}
    {{if or .ThreadPath .ReviewPath .ParentPath}}
    <div class="tg-kicker" style="margin-bottom:14px">
      {{if .ThreadPath}}<a href="{{.ThreadPath}}">Тред задачи</a>{{end}}
      {{if .ReviewPath}}<span>·</span><a href="{{.ReviewPath}}">Формальное согласование (/review)</a>{{end}}
      {{if .ParentPath}}<span>·</span><a href="{{.ParentPath}}">В ответ на: {{.ParentSummary}}</a>{{end}}
    </div>
    {{end}}
    <h1 class="tg-title">{{.Title}}</h1>
    {{if .Subtitle}}<p class="tg-subtitle">{{.Subtitle}}</p>{{end}}

    <div class="tg-body">{{.BodyHTML}}</div>

    {{if .Sources}}
    <section class="tg-section">
      <h2 class="tg-section-title">Источники контекста</h2>
      <ul class="tg-sources">
        {{range .Sources}}
        <li class="tg-source">
          <div>
            <strong>{{.Title}}</strong>
            {{if .URI}}<div><code>{{.URI}}</code></div>{{end}}
          </div>
          <div>
            <span class="tg-pill">{{.Status}}</span>
            <code>{{.ShortSHA}}</code>
          </div>
        </li>
        {{end}}
      </ul>
    </section>
    {{end}}

    <section class="tg-section">
      <h2 class="tg-section-title">{{if eq .Status "answered"}}Квитанция решения{{else if eq .Status "closed"}}Статус запроса{{else}}Ваш выбор{{end}}</h2>
      {{if .ErrorMessage}}
      <div class="tg-banner error" role="alert">{{.ErrorMessage}}</div>
      {{end}}

      {{if eq .Status "answered"}}
      <div class="tg-banner" role="status">
        <div><strong>Выбрано:</strong> {{range $i, $lbl := .SelectedLabels}}{{if $i}}, {{end}}{{$lbl}}{{end}}</div>
        {{if .ResponseComment}}<div style="margin-top:6px"><strong>Комментарий:</strong> {{.ResponseComment}}</div>{{end}}
        <div style="margin-top:8px;font-size:13px">Ответил: {{.ResponseActor}} · {{.ResponseTime}} · можно вернуться в чат</div>
      </div>
      {{else if eq .Status "closed"}}
      <div class="tg-banner neutral" role="status">
        <div><strong>Запрос закрыт и больше не требует ответа.</strong></div>
        {{if .CloseReason}}<div style="margin-top:6px">Причина: {{.CloseReason}}</div>{{end}}
        <div style="margin-top:8px;font-size:13px">{{if .ClosedBy}}Закрыл: {{.ClosedBy}}{{end}}{{if .ClosedAt}} · {{.ClosedAt}}{{end}}</div>
      </div>
      {{else if not .CanRespond}}
      <div class="tg-banner warn">{{.ReadOnlyReason}}</div>
      {{else}}
      <form method="POST" action="/p/{{.ID}}/respond">
        <input type="hidden" name="_csrf" value="{{.CSRFToken}}">
        <input type="hidden" name="page_sha256" value="{{.ContentSHA256}}">

        {{if eq .Mode "confirm"}}
          {{if .AllowComment}}
          <textarea class="tg-comment" name="comment" rows="3" placeholder="Комментарий (опционально)"></textarea>
          {{end}}
          <div class="tg-confirm-grid">
            {{range .Options}}
            <div class="tg-confirm-card">
              <div>
                <span class="tg-option-label">{{.Label}}</span>
                {{if .Description}}<span class="tg-option-desc">{{.Description}}</span>{{end}}
              </div>
              <button class="tg-btn {{.Style}}" type="submit" name="option_id" value="{{.ID}}">{{.Label}}</button>
            </div>
            {{end}}
          </div>
        {{else}}
          <div class="tg-options">
            {{range .Options}}
            <label class="tg-option">
              <input type="{{if eq $.Mode "multi"}}checkbox{{else}}radio{{end}}" name="option_id" value="{{.ID}}"{{if eq $.Mode "single"}} required{{end}}>
              <span>
                <span class="tg-option-label">{{.Label}}</span>
                {{if .Description}}<span class="tg-option-desc">{{.Description}}</span>{{end}}
              </span>
            </label>
            {{end}}
          </div>
          {{if .AllowComment}}
          <textarea class="tg-comment" name="comment" rows="3" placeholder="Комментарий (опционально)"></textarea>
          {{end}}
          <button class="tg-btn" type="submit">Подтвердить выбор</button>
        {{end}}
      </form>
      {{end}}
    </section>

    <footer class="tg-footer">
      Снимок страницы: <code>{{.ContentSHA256}}</code>
    </footer>
  </main>
</body>
</html>`))

type reviewReqDiffView struct {
	Key       string
	Text      string
	Status    string
	Editorial bool
	Prev      string
}

type reviewQuestionView struct {
	Text         string
	Requirements string
	StatusText   string
}

type reviewSourceView struct {
	MaterialID string
	Version    string
	Status     string
}

type reviewPageView struct {
	TaskID             string
	Snapshot           string
	Title              string
	Description        string
	StatusBadge        string
	Revision           int64
	ActionLabel        string
	EffectText         string
	VersionSHA         string
	ReviewerID         string
	ReviewerName       string
	ReviewerPublicKey  string
	CanSign            bool
	CSRFToken          string
	ClosedReceipt      string
	ClosedNotice       string
	ErrorMessage       string
	Requirements       []reviewReqDiffView
	Questions          []reviewQuestionView
	Sources            []reviewSourceView
	HasSpec            bool
	SubmissionID       string
	SubmissionActor    string
	SubmissionCoverage string
	AssignmentID       string
	AssignmentAssignee string
	AssignmentReqs     string
	AssignmentOutcome  string
	AssignmentCrit     string
	SubmissionResult   string
	SubmissionCheck    string
	ReturnReason       string
	RawSnapshotText    string
}

var reviewPageTmpl = template.Must(template.New("review_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} — Согласование</title>
  <style>` + telegraphBaseCSS + `</style>
</head>
<body>
  <main class="tg-article">
    ` + hubTopNavHTML("") + `
    <div class="tg-kicker">
      <span class="tg-pill">{{.StatusBadge}}</span>
      {{if .Revision}}<span class="tg-pill">Ревизия {{.Revision}}</span>{{end}}
      {{if .ReviewerName}}<span>Принимающий: {{.ReviewerName}}</span>{{end}}
    </div>
    <h1 class="tg-title">{{.Title}}</h1>
    {{if .Description}}<p class="tg-subtitle">{{.Description}}</p>{{end}}

    {{if .ErrorMessage}}
    <div class="tg-banner error" role="alert">{{.ErrorMessage}}</div>
    {{end}}

    {{if .ClosedReceipt}}
    <div class="tg-banner" role="status">{{.ClosedReceipt}}</div>
    {{end}}

    {{if .ClosedNotice}}
    <div class="tg-banner warn">{{.ClosedNotice}}</div>
    {{end}}

    {{if .ActionLabel}}
    <section class="tg-section">
      <h2 class="tg-section-title">Предмет решения: {{.ActionLabel}}</h2>
      {{if .EffectText}}<p>{{.EffectText}}</p>{{end}}
      {{if .Requirements}}
      <ul class="tg-req-list">
        {{range .Requirements}}
        <li class="tg-req-item">
          <div class="tg-req-key">{{.Key}} · {{.Status}}{{if .Editorial}} · редакторская правка{{end}}</div>
          <div>{{.Text}}</div>
          {{if .Prev}}<div style="margin-top:6px;font-size:13px;color:var(--muted)">Ранее: {{.Prev}}</div>{{end}}
        </li>
        {{end}}
      </ul>
      {{end}}
      {{if .HasSpec}}
      <div class="tg-section">
        <h3 class="tg-section-title">Открытые вопросы</h3>
        {{if .Questions}}
        <ul class="tg-req-list">
          {{range .Questions}}
          <li class="tg-req-item">
            <div>{{.Text}}</div>
            <div class="tg-req-key" style="margin-top:4px">{{.Requirements}} · {{.StatusText}}</div>
          </li>
          {{end}}
        </ul>
        {{else}}
        <p style="color:var(--muted);font-size:14px">В этой версии вопросы не записаны.</p>
        {{end}}
      </div>
      <div class="tg-section">
        <h3 class="tg-section-title">Основание решения (источники)</h3>
        {{if .Sources}}
        <ul class="tg-sources">
          {{range .Sources}}
          <li class="tg-source">
            <code>{{.MaterialID}}</code>
            <div><span class="tg-pill">{{.Status}}</span> <code>{{.Version}}</code></div>
          </li>
          {{end}}
        </ul>
        {{else}}
        <p style="color:var(--muted);font-size:14px">К этой версии не приложены источники. Происхождение правила не подтверждено.</p>
        {{end}}
      </div>
      {{end}}
      {{if .AssignmentID}}
      <div class="tg-req-item">
        <div class="tg-req-key">Поручение {{.AssignmentID}}{{if .AssignmentAssignee}} · Исполнитель: {{.AssignmentAssignee}}{{end}}{{if .SubmissionID}} · Сдача {{.SubmissionID}}{{end}}</div>
        {{if .AssignmentReqs}}<div style="font-size:13px;color:var(--muted);margin-bottom:6px">Требования: {{.AssignmentReqs}}</div>{{end}}
        {{if .AssignmentOutcome}}<div><strong>Ожидаемый результат:</strong> {{.AssignmentOutcome}}</div>{{end}}
        {{if .AssignmentCrit}}<div><strong>Критерий приемки:</strong> {{.AssignmentCrit}}</div>{{end}}
        {{if .SubmissionResult}}<div style="margin-top:6px"><strong>Сдано:</strong> {{.SubmissionResult}}</div>{{end}}
        {{if .SubmissionActor}}<div style="font-size:13px;color:var(--muted)">Автор сдачи: {{.SubmissionActor}}</div>{{end}}
        {{if .SubmissionCoverage}}<div style="font-size:13px;color:var(--muted)">Проверенные редакции: {{.SubmissionCoverage}}</div>{{end}}
        {{if .SubmissionCheck}}<div style="margin-top:6px"><strong>Проверка:</strong> {{.SubmissionCheck}}</div>{{end}}
        {{if .ReturnReason}}<div style="margin-top:6px"><strong>Причина возврата:</strong> {{.ReturnReason}}</div>{{end}}
      </div>
      {{end}}
    </section>
    {{end}}

    {{if .CanSign}}
    <section class="tg-section" id="sign-section">
      <div id="key-reg-box" class="tg-banner warn" style="display:none"></div>
      <div id="sign-error" class="tg-banner error" style="display:none" role="alert"></div>
      <div id="sign-receipt" class="tg-banner" style="display:none" role="status"></div>
      <button id="confirm-btn" class="tg-btn" type="button" disabled>Проверка ключа браузера…</button>
    </section>
    {{end}}

    {{if .RawSnapshotText}}
    <details class="tg-details">
      <summary>Данные снимка версии</summary>
      {{if .VersionSHA}}<p>Версия: <code>{{.VersionSHA}}</code></p>{{end}}
      <pre>{{.RawSnapshotText}}</pre>
    </details>
    {{end}}

    <footer class="tg-footer">
      Снимок решения: <code>{{.Snapshot}}</code>
    </footer>
  </main>

  {{if .CanSign}}
  <script>
    (function() {
      const taskID = {{.TaskID}};
      const snapshot = {{.Snapshot}};
      const actorID = {{.ReviewerID}};
      const expectedPub = {{.ReviewerPublicKey}};
      const csrfToken = {{.CSRFToken}};
      const utf8 = new TextEncoder();

      const btn = document.getElementById("confirm-btn");
      const regBox = document.getElementById("key-reg-box");
      const errBox = document.getElementById("sign-error");
      const receiptBox = document.getElementById("sign-receipt");

      function asBase64(bytes) {
        return btoa(String.fromCharCode(...new Uint8Array(bytes)));
      }
      async function reviewerKey(actor) {
        const db = await new Promise((resolve, reject) => {
          const req = indexedDB.open("sdd-reviewer-keys", 1);
          req.onupgradeneeded = () => req.result.createObjectStore("keys");
          req.onsuccess = () => resolve(req.result);
          req.onerror = () => reject(req.error);
        });
        try {
          const existing = await new Promise((resolve, reject) => {
            const req = db.transaction("keys").objectStore("keys").get(actor);
            req.onsuccess = () => resolve(req.result);
            req.onerror = () => reject(req.error);
          });
          if (existing) return existing;
          const candidate = await crypto.subtle.generateKey("Ed25519", false, ["sign", "verify"]);
          return await new Promise((resolve, reject) => {
            const tx = db.transaction("keys", "readwrite");
            const st = tx.objectStore("keys");
            const req = st.get(actor);
            let pair = candidate;
            req.onsuccess = () => {
              if (req.result) pair = req.result;
              else st.add(candidate, actor);
            };
            tx.oncomplete = () => resolve(pair);
            tx.onabort = () => reject(tx.error || new Error("Не удалось сохранить ключ браузера"));
          });
        } finally {
          db.close();
        }
      }

      let activePrivateKey = null;
      (async () => {
        try {
          const pair = await reviewerKey(actorID);
          const pub = asBase64(await crypto.subtle.exportKey("raw", pair.publicKey));
          if (pub !== expectedPub) {
            btn.style.display = "none";
            regBox.textContent = "Для первого подтверждения администратор должен привязать открытый ключ этого браузера к учетной записи " + actorID + ". Открытый ключ: " + pub;
            regBox.style.display = "block";
            return;
          }
          activePrivateKey = pair.privateKey;
          btn.textContent = "Подтвердить показанное решение";
          btn.disabled = false;
        } catch (e) {
          btn.style.display = "none";
          errBox.textContent = e instanceof Error ? e.message : "Ошибка инициализации ключа браузера.";
          errBox.style.display = "block";
        }
      })();

      btn.addEventListener("click", async () => {
        if (!activePrivateKey) return;
        btn.disabled = true;
        errBox.style.display = "none";
        try {
          const message = utf8.encode(["sdd-harness/chat-confirmation/v1", taskID, snapshot].join("\n"));
          const sig = await crypto.subtle.sign("Ed25519", activePrivateKey, message);
          const res = await fetch("/api/v1/tasks/" + encodeURIComponent(taskID) + "/workflow/decision/confirm", {
            method: "POST",
            credentials: "same-origin",
            headers: {
              "Content-Type": "application/json",
              "X-CSRF-Token": csrfToken,
            },
            body: JSON.stringify({ snapshot, signature: asBase64(sig) }),
          });
          const data = await res.json().catch(() => ({}));
          if (!res.ok) {
            throw new Error(data.detail || "Не удалось записать решение.");
          }
          btn.style.display = "none";
          receiptBox.textContent = "Решение записано. Ревизия " + data.revision + ". Можно вернуться в чат.";
          receiptBox.style.display = "block";
        } catch (e) {
          errBox.textContent = e instanceof Error ? e.message : "Не удалось записать решение.";
          errBox.style.display = "block";
          btn.disabled = false;
        }
      });
    })();
  </script>
  {{end}}
</body>
</html>`))

func shortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func truncateSnippet(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

type inboxItemView struct {
	TypeLabel        string
	ItemType         string
	StatusLabel      string
	IsAnswered       bool
	IsClosed         bool
	ResponseSummary  string
	TaskLabel        string
	Title            string
	Subtitle         string
	URLPath          string
	AuthorActorID    string
	RecipientActorID string
	AudienceLabel    string
	IsRestricted     bool
	RefLabel         string
	LatestVersion    string
	StaleVersion     bool
	MessageCount     int
	UpdatedAt        string
}

type inboxPageView struct {
	ActorID         string
	ActorName       string
	Scope           string
	FilterTaskID    string
	FilterTaskLabel string
	Items           []inboxItemView
}

var inboxPageTmpl = template.Must(template.New("inbox_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Входящие — SDD Harness</title>
  <style>` + telegraphBaseCSS + `
.tg-tabs { display: flex; gap: 6px; margin: 0 0 22px; border-bottom: 1px solid var(--border); padding-bottom: 12px; }
.tg-tab { text-decoration: none; color: var(--muted); font-weight: 500; font-size: 13.5px; padding: 6px 12px; border-radius: 8px; border: 1px solid transparent; }
.tg-tab:hover { color: var(--text); background: var(--surface); text-decoration: none; }
.tg-tab.active { color: var(--text); background: var(--surface); border-color: var(--border); font-weight: 600; }
</style>
</head>
<body>
  <main class="tg-article">
    <nav class="tg-topnav" aria-label="Разделы">
      <span class="tg-brand">SDD Harness</span>
      <span class="tg-topnav-links">
        <a href="/inbox"{{if ne .Scope "all"}} class="active"{{end}}>Входящие</a>
        <a href="/inbox?scope=all"{{if eq .Scope "all"}} class="active"{{end}}>Все и архив</a>
        <a href="/tasks">Задачи</a>
        <a href="/specs">Спецификации</a>
      </span>
    </nav>
    <div class="tg-kicker">
      <span class="tg-pill">{{if eq .Scope "all"}}Все и архив{{else}}Входящие{{end}}</span>
      <span>{{.ActorName}} (<code>{{.ActorID}}</code>)</span>
    </div>
    <h1 class="tg-title">Почта задач и согласований</h1>
    <p class="tg-subtitle">Единый список вопросов (/p), формальных согласований (/review), отчетов и тредов переписки (/t).</p>

    <nav class="tg-tabs">
      <a class="tg-tab {{if eq .Scope "mine"}}active{{end}}" href="/inbox?scope=mine{{if .FilterTaskID}}&amp;task_id={{.FilterTaskID}}{{end}}">Мне</a>
      <a class="tg-tab {{if eq .Scope "waiting"}}active{{end}}" href="/inbox?scope=waiting{{if .FilterTaskID}}&amp;task_id={{.FilterTaskID}}{{end}}">Жду ответа</a>
      <a class="tg-tab {{if eq .Scope "all"}}active{{end}}" href="/inbox?scope=all{{if .FilterTaskID}}&amp;task_id={{.FilterTaskID}}{{end}}">Все и архив</a>
    </nav>

    {{if .FilterTaskID}}
    <div class="tg-kicker" style="margin-bottom:16px">
      <span class="tg-pill">Фильтр по задаче: {{.FilterTaskLabel}}</span>
      <a href="/inbox?scope={{.Scope}}">Сбросить фильтр</a>
    </div>
    {{end}}

    {{if not .Items}}
    <div class="tg-banner neutral">В этом разделе пока нет вопросов, согласований или тредов.</div>
    {{else}}
    <ul class="tg-mail-list">
      {{range .Items}}
      <li class="tg-mail-item">
        <div class="tg-mail-meta">
          <span class="tg-pill">{{.TypeLabel}}</span>
          {{if .StatusLabel}}<span class="tg-pill {{if .IsAnswered}}tg-answered{{end}}">{{.StatusLabel}}</span>{{end}}
          {{if .TaskLabel}}<span class="tg-pill">{{.TaskLabel}}</span>{{end}}
          {{if .RefLabel}}<span class="tg-pill">{{.RefLabel}}</span>{{end}}
          {{if .StaleVersion}}<span class="tg-pill tg-stale">Устарело: уже есть {{.LatestVersion}}</span>{{end}}
          <span class="tg-pill">{{.AudienceLabel}}</span>
          {{if .MessageCount}}<span>Реплик: {{.MessageCount}}</span>{{end}}
        </div>
        <a class="tg-mail-title" href="{{.URLPath}}">{{.Title}}</a>
        {{if .Subtitle}}<div style="font-size:14px;color:var(--muted);margin-bottom:6px">{{.Subtitle}}</div>{{end}}
        {{if .ResponseSummary}}<div style="font-size:13.5px;color:{{if .IsClosed}}var(--muted){{else}}var(--ok-text){{end}};margin-bottom:6px">{{.ResponseSummary}}</div>{{end}}
        <div class="tg-mail-meta">
          {{if .AuthorActorID}}<span>От: {{.AuthorActorID}}</span>{{end}}
          {{if .RecipientActorID}}<span>Кому: {{.RecipientActorID}}</span>{{end}}
          <span>{{.UpdatedAt}}</span>
        </div>
      </li>
      {{end}}
    </ul>
    {{end}}
  </main>
</body>
</html>`))

type threadTaskPageView struct {
	ID              string
	AnchorMsgID     string
	Title           string
	Subtitle        string
	Path            string
	CreatedByName   string
	RecipientName   string
	AudienceLabel   string
	IsRestricted    bool
	RefLabel        string
	VersionRef      string
	LatestVersion   string
	StaleVersion    bool
	StatusLabel     string
	IsAnswered      bool
	IsClosed        bool
	OpenByDefault   bool
	BodyHTML        template.HTML
	ResponseSummary string
	ResponseComment string
	ResponseTime    string
	CreatedAt       string
}

type threadRecipientOptionView struct {
	ID    string
	Label string
}

type threadMessageView struct {
	ID               string
	ShortID          string
	ParentID         string
	Depth            int
	AuthorActorID    string
	AuthorName       string
	AuthorKind       string
	AuthorKindLabel  string
	RecipientActorID string
	RecipientName    string
	AudienceLabel    string
	IsRestricted     bool
	Kind             string
	KindLabel        string
	RefLabel         string
	VersionRef       string
	LatestVersion    string
	StaleVersion     bool
	ActionPagePath   string
	DecisionID       string
	BodyHTML         template.HTML
	QuoteText        string
	CreatedAt        string
}

type threadPageView struct {
	TaskID              string
	TaskLabel           string
	TaskTitle           string
	TaskDescriptionHTML template.HTML
	TaskStatusLabel     string
	TaskCreatedByName   string
	TaskAssigneeName    string
	LatestVersion       string
	ReviewPath          string
	AudienceLabel       string
	TaskPages           []threadTaskPageView
	Messages            []threadMessageView
	RecipientOptions    []threadRecipientOptionView
	CurrentActorID      string
	CanReply            bool
	CSRFToken           string
	ErrorMessage        string
}

var threadPageTmpl = template.Must(template.New("thread_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.TaskLabel}} · {{.TaskTitle}} — SDD Harness</title>
  <style>` + telegraphBaseCSS + `
.tg-cover {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 18px 20px;
  margin: 16px 0 24px;
  box-shadow: var(--shadow-sm);
}
.tg-cover-desc { font-size: 15px; line-height: 1.65; color: var(--text); }
.tg-cover-desc p:last-child { margin-bottom: 0; }
.tg-cover-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  font-size: 13px;
  color: var(--muted);
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid var(--border);
}
.tg-doc-list { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; }
.tg-doc-card {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 16px 18px;
  box-shadow: var(--shadow-sm);
  min-width: 0;
}
.tg-doc-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: 6px;
}
.tg-doc-title {
  font-size: 17px;
  font-weight: 650;
  color: var(--text);
  margin: 6px 0 2px;
  line-height: 1.35;
}
.tg-doc-subtitle {
  font-size: 14px;
  color: var(--muted);
  margin: 0 0 10px;
}
.tg-doc-details {
  margin-top: 10px;
  border-top: 1px solid var(--border);
  padding-top: 10px;
}
.tg-doc-details summary {
  cursor: pointer;
  font-size: 13.5px;
  font-weight: 600;
  color: var(--link);
  list-style: none;
}
.tg-doc-details summary::-webkit-details-marker { display: none; }
.tg-doc-details[open] summary { margin-bottom: 12px; }
.tg-doc-details[open] .tg-doc-closed-lbl { display: none; }
.tg-doc-details:not([open]) .tg-doc-open-lbl { display: none; }
.tg-doc-body { font-size: 14.5px; line-height: 1.65; }
.tg-doc-body p:last-child { margin-bottom: 0; }
.tg-doc-answer {
  margin-top: 12px;
  padding: 10px 14px;
  border-radius: 8px;
  border: 1px solid var(--ok-border);
  background: var(--ok-bg);
  color: var(--ok-text);
  font-size: 13.5px;
}
.tg-doc-closed {
  margin-top: 12px;
  padding: 10px 14px;
  border-radius: 8px;
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--muted);
  font-size: 13.5px;
}
.tg-doc-answer-comment { margin-top: 4px; color: var(--text); }
.tg-msg {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 14px 16px;
  margin-bottom: 12px;
  box-shadow: var(--shadow-sm);
}
.tg-msg.depth-1 { margin-left: 20px; border-left: 3px solid var(--accent); }
.tg-msg.depth-2 { margin-left: 40px; border-left: 3px solid var(--accent); }
.tg-msg.depth-3 { margin-left: 60px; border-left: 3px solid var(--accent); }
.tg-msg.depth-4 { margin-left: 80px; border-left: 3px solid var(--accent); }
.tg-msg-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 13px;
  color: var(--muted);
}
.tg-msg-who { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.tg-msg-who strong { color: var(--text); font-weight: 600; }
.tg-msg-actions { display: flex; align-items: center; gap: 10px; }
.tg-msg-body { font-size: 15px; line-height: 1.65; }
.tg-msg-body p:last-child { margin-bottom: 0; }
.tg-quote-btn {
  background: transparent;
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 3px 9px;
  font-size: 12px;
  cursor: pointer;
  color: var(--muted);
}
.tg-quote-btn:hover { color: var(--text); border-color: var(--muted); }
.tg-composer {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 18px 20px;
  box-shadow: var(--shadow-sm);
}
.tg-composer-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}
.tg-field-label {
  display: block;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--muted);
  margin-bottom: 5px;
}
.tg-composer-foot {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.tg-composer-hint {
  font-size: 12.5px;
  color: var(--muted);
  flex: 1;
  min-width: 200px;
}
</style>
</head>
<body>
  <main class="tg-article">
    ` + hubTopNavHTML("tasks") + `
    <div class="tg-kicker">
      {{if .TaskLabel}}<span class="tg-pill tg-pill-accent">{{.TaskLabel}}</span>{{end}}
      {{if .TaskStatusLabel}}<span class="tg-pill">{{.TaskStatusLabel}}</span>{{end}}
      {{if .LatestVersion}}<span class="tg-pill">Версия: {{.LatestVersion}}</span>{{end}}
      <span class="tg-pill">{{.AudienceLabel}}</span>
    </div>
    <h1 class="tg-title">{{.TaskTitle}}</h1>

    <section class="tg-cover">
      {{if .TaskDescriptionHTML}}
      <div class="tg-cover-desc tg-body" style="margin-bottom:0">{{.TaskDescriptionHTML}}</div>
      {{else}}
      <div class="tg-cover-desc" style="color:var(--muted)">Описание задачи не указано. Все документы, отчеты и обсуждение по задаче собраны ниже.</div>
      {{end}}
      <div class="tg-cover-meta">
        {{if .TaskCreatedByName}}<span>Автор: <strong>{{.TaskCreatedByName}}</strong></span>{{end}}
        {{if .TaskAssigneeName}}<span>Исполнитель: <strong>{{.TaskAssigneeName}}</strong></span>{{end}}
        <span>Документов: {{len .TaskPages}}</span>
        <span>Сообщений: {{len .Messages}}</span>
        <a href="/inbox?scope=all&amp;task_id={{.TaskID}}">Вся лента задачи</a>
      </div>
    </section>

    {{if .ReviewPath}}
    <div class="tg-banner warn">По задаче ожидается формальное решение: <a href="{{.ReviewPath}}"><strong>открыть страницу согласования /review</strong></a>. Сообщения в треде не меняют статус согласования.</div>
    {{end}}

    {{if .TaskPages}}
    <section class="tg-section">
      <h2 class="tg-section-title">Документы, чекпоинты и отчеты</h2>
      <div class="tg-doc-list">
        {{range .TaskPages}}
        <article class="tg-doc-card"{{if .AnchorMsgID}} id="msg-{{.AnchorMsgID}}"{{end}}>
          <div class="tg-doc-head">
            <div class="tg-mail-meta">
              <span class="tg-pill {{if .IsAnswered}}tg-pill-ok{{else if .IsClosed}}{{else}}tg-pill-warn{{end}}">{{.StatusLabel}}</span>
              {{if .RefLabel}}<span class="tg-pill">{{.RefLabel}}</span>{{end}}
              {{if .StaleVersion}}<span class="tg-pill tg-pill-warn">Устарело: уже есть {{.LatestVersion}}</span>{{end}}
              {{if .IsRestricted}}<span class="tg-pill">{{.AudienceLabel}}</span>{{end}}
            </div>
            <a href="{{.Path}}" style="font-size:13px;font-weight:600">Открыть полностью &rarr;</a>
          </div>
          <div class="tg-doc-title"><a href="{{.Path}}" style="color:inherit">{{.Title}}</a></div>
          {{if .Subtitle}}<div class="tg-doc-subtitle">{{.Subtitle}}</div>{{end}}
          <div class="tg-mail-meta">
            {{if .CreatedByName}}<span>От: {{.CreatedByName}}</span>{{end}}
            {{if .RecipientName}}<span>&rarr; {{.RecipientName}}</span>{{end}}
            <span>{{.CreatedAt}}</span>
          </div>

          <details class="tg-doc-details"{{if .OpenByDefault}} open{{end}}>
            <summary><span class="tg-doc-closed-lbl">&#9656; Показать содержание документа</span><span class="tg-doc-open-lbl">&#9662; Свернуть содержание документа</span></summary>
            <div class="tg-doc-body tg-body" style="margin-bottom:0">{{.BodyHTML}}</div>
          </details>

          {{if .IsAnswered}}
          <div class="tg-doc-answer">
            <div><strong>{{.ResponseSummary}}</strong>{{if .ResponseTime}} <span style="opacity:.8">· {{.ResponseTime}}</span>{{end}}</div>
            {{if .ResponseComment}}<div class="tg-doc-answer-comment">{{.ResponseComment}}</div>{{end}}
          </div>
          {{else if .IsClosed}}
          <div class="tg-doc-closed">
            <div><strong>{{.ResponseSummary}}</strong>{{if .ResponseTime}} <span style="opacity:.8">· {{.ResponseTime}}</span>{{end}}</div>
          </div>
          {{end}}
        </article>
        {{end}}
      </div>
    </section>
    {{end}}

    <section class="tg-section">
      <h2 class="tg-section-title">Переписка по задаче</h2>
      {{if .ErrorMessage}}
      <div class="tg-banner error" role="alert">{{.ErrorMessage}}</div>
      {{end}}
      {{if not .Messages}}
      <div class="tg-banner neutral">Отдельных писем в переписке пока нет.{{if .CanReply}} Вы можете задать вопрос участнику или оставить заметку ниже.{{end}}</div>
      {{else}}
      {{range .Messages}}
      <article id="msg-{{.ID}}" class="tg-msg depth-{{.Depth}}">
        <div class="tg-msg-head">
          <div class="tg-msg-who">
            <strong>{{.AuthorName}}</strong>
            <span class="tg-pill">{{.AuthorKindLabel}}</span>
            <span class="tg-pill {{if or (eq .Kind "question") (eq .Kind "handoff")}}tg-pill-accent{{else if eq .Kind "decision_note"}}tg-pill-ok{{end}}">{{.KindLabel}}</span>
            {{if .RecipientName}}<span>&rarr; <strong>{{.RecipientName}}</strong></span>{{end}}
            {{if .RefLabel}}<span class="tg-pill">{{.RefLabel}}</span>{{end}}
            {{if .StaleVersion}}<span class="tg-pill tg-pill-warn">Обсуждалось на {{.VersionRef}}, уже есть {{.LatestVersion}}</span>{{end}}
            {{if .IsRestricted}}<span class="tg-pill">{{.AudienceLabel}}</span>{{end}}
          </div>
          <div class="tg-msg-actions">
            <a href="#msg-{{.ID}}" style="color:var(--muted)" title="Постоянная ссылка">{{.CreatedAt}}</a>
            {{if .ActionPagePath}}<a href="{{.ActionPagePath}}">Открыть документ</a>{{end}}
            {{if and $.CanReply (ne .AuthorKind "system")}}
            <button type="button" class="tg-quote-btn" data-parent="{{.ID}}" data-quote="{{.QuoteText}}" data-author="{{.AuthorActorID}}" data-author-name="{{.AuthorName}}">Цитировать</button>
            {{end}}
          </div>
        </div>
        <div class="tg-msg-body tg-body" style="margin-bottom:0">{{.BodyHTML}}</div>
      </article>
      {{end}}
      {{end}}
    </section>

    {{if .CanReply}}
    <section class="tg-section" id="reply-box">
      <h2 class="tg-section-title">Написать в тред задачи</h2>
      <form class="tg-composer" method="POST" action="/t/{{.TaskID}}/reply">
        <input type="hidden" name="_csrf" value="{{.CSRFToken}}">
        <input type="hidden" id="reply-parent-id" name="parent_id" value="">
        <div id="reply-parent-banner" style="display:none;font-size:13px;color:var(--link);margin-bottom:10px;align-items:center;gap:10px">
          <span id="reply-parent-text"></span>
          <button type="button" id="reply-parent-clear" class="tg-quote-btn">Отменить</button>
        </div>
        <div class="tg-composer-row">
          <div>
            <label class="tg-field-label" for="reply-recipient">Кому</label>
            <select id="reply-recipient" class="tg-select" name="recipient_actor_id">
              <option value="">Всей команде (в общий тред задачи)</option>
              {{range .RecipientOptions}}
              <option value="{{.ID}}">{{.Label}}</option>
              {{end}}
            </select>
          </div>
          <div>
            <label class="tg-field-label" for="reply-kind">Режим отправки</label>
            <select id="reply-kind" class="tg-select" name="kind">
              <option value="question">Вопрос / поручение — уведомить адресата</option>
              <option value="reply">Заметка / ответ — только в тред, без уведомления</option>
            </select>
          </div>
        </div>
        <textarea id="reply-body" class="tg-comment" name="body_markdown" rows="5" required placeholder="Напишите вопрос, поручение или комментарий (поддерживается Markdown и цитирование > ...)"></textarea>
        <div class="tg-composer-foot">
          <button class="tg-btn" type="submit">Отправить сообщение</button>
          <span id="reply-delivery-hint" class="tg-composer-hint">Сообщение сохранится в треде задачи и отправит уведомление адресату (и его агенту через control-plane).</span>
        </div>
      </form>
      <script>
      (function () {
        var currentActor = {{.CurrentActorID}};
        var recipientEl = document.getElementById('reply-recipient');
        var kindEl = document.getElementById('reply-kind');
        var hintEl = document.getElementById('reply-delivery-hint');
        function updateHint() {
          if (!kindEl || !hintEl) return;
          var targetLabel = recipientEl && recipientEl.value
            ? recipientEl.options[recipientEl.selectedIndex].text
            : 'участникам задачи';
          if (kindEl.value === 'question') {
            hintEl.textContent = 'Сохранится в треде задачи и отправит уведомление ' + targetLabel + ' (включая агентскую сессию через control-plane).';
          } else {
            hintEl.textContent = 'Сохранится в истории треда задачи без push-уведомления.';
          }
        }
        if (recipientEl) recipientEl.addEventListener('change', updateHint);
        if (kindEl) kindEl.addEventListener('change', updateHint);
        updateHint();

        var clearParentBtn = document.getElementById('reply-parent-clear');
        if (clearParentBtn) {
          clearParentBtn.addEventListener('click', function () {
            var parentInput = document.getElementById('reply-parent-id');
            var banner = document.getElementById('reply-parent-banner');
            if (parentInput) parentInput.value = '';
            if (banner) banner.style.display = 'none';
          });
        }

        document.querySelectorAll('.tg-quote-btn[data-parent]').forEach(function (btn) {
          btn.addEventListener('click', function () {
            var parentInput = document.getElementById('reply-parent-id');
            var banner = document.getElementById('reply-parent-banner');
            var bannerText = document.getElementById('reply-parent-text');
            var body = document.getElementById('reply-body');
            var authorID = btn.getAttribute('data-author') || '';
            var authorName = btn.getAttribute('data-author-name') || authorID;
            parentInput.value = btn.getAttribute('data-parent') || '';
            if (recipientEl) {
              var hasOption = false;
              if (authorID && authorID !== currentActor) {
                for (var i = 0; i < recipientEl.options.length; i++) {
                  if (recipientEl.options[i].value === authorID) {
                    hasOption = true;
                    break;
                  }
                }
              }
              recipientEl.value = hasOption ? authorID : '';
              updateHint();
            }
            if (bannerText) {
              bannerText.textContent = 'Ответ на сообщение от ' + authorName + ' (#' + (parentInput.value || '').slice(0, 8) + ')';
            }
            if (banner) banner.style.display = 'flex';
            var q = btn.getAttribute('data-quote') || '';
            if (q && body.value.indexOf(q) === -1) {
              body.value = q + body.value;
            }
            body.focus();
            document.getElementById('reply-box').scrollIntoView({ behavior: 'smooth' });
          });
        });
      })();
      </script>
    </section>
    {{end}}
  </main>
</body>
</html>`))

type taskOverviewItemView struct {
	ID              string
	TicketKey       string
	Title           string
	Description     string
	Status          string
	AssigneeActorID string
	CreatedBy       string
	LatestVersion   string
	ThreadPath      string
	ArchivePath     string
	ReviewPath      string
	OpenPageCount   int
	TotalPageCount  int
	MessageCount    int
	UpdatedAt       string
}

type tasksOverviewPageView struct {
	ActorID   string
	ActorName string
	Items     []taskOverviewItemView
}

var tasksPageTmpl = template.Must(template.New("tasks_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Задачи — SDD Harness</title>
  <style>` + telegraphBaseCSS + `
.tg-task-links { font-size: 13.5px; margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--border); display: flex; flex-wrap: wrap; gap: 14px; }
</style>
</head>
<body>
  <main class="tg-article">
    ` + hubTopNavHTML("tasks") + `
    <div class="tg-kicker">
      <span class="tg-pill tg-pill-accent">Задачи</span>
      <span>{{.ActorName}} (<code>{{.ActorID}}</code>)</span>
    </div>
    <h1 class="tg-title">Командные задачи</h1>
    <p class="tg-subtitle">Полный обзор задач проекта, их документов, отчетов, переписки и согласований.</p>

    {{if not .Items}}
    <div class="tg-banner neutral">Задачи еще не созданы.</div>
    {{else}}
    <ul class="tg-mail-list">
      {{range .Items}}
      <li class="tg-mail-item">
        <div class="tg-mail-meta">
          {{if .TicketKey}}<span class="tg-pill tg-pill-accent">{{.TicketKey}}</span>{{end}}
          <span class="tg-pill">{{.Status}}</span>
          {{if .LatestVersion}}<span class="tg-pill">Версия: {{.LatestVersion}}</span>{{end}}
          {{if .OpenPageCount}}<span class="tg-pill tg-pill-warn">Открытых страниц: {{.OpenPageCount}}</span>{{end}}
          <span>Страниц: {{.TotalPageCount}}</span>
          <span>Сообщений: {{.MessageCount}}</span>
        </div>
        <a class="tg-mail-title" href="{{.ThreadPath}}">{{.Title}}</a>
        {{if .Description}}<div style="font-size:14px;color:var(--muted);margin-bottom:6px">{{.Description}}</div>{{end}}
        <div class="tg-mail-meta">
          {{if .CreatedBy}}<span>Автор: {{.CreatedBy}}</span>{{end}}
          {{if .AssigneeActorID}}<span>Исполнитель: {{.AssigneeActorID}}</span>{{end}}
          <span>{{.UpdatedAt}}</span>
        </div>
        <div class="tg-task-links">
          <a href="{{.ThreadPath}}">Тред (/t)</a>
          <a href="{{.ArchivePath}}">Все страницы и события задачи</a>
          {{if .ReviewPath}}<a href="{{.ReviewPath}}">Открыть согласование (/review)</a>{{end}}
        </div>
      </li>
      {{end}}
    </ul>
    {{end}}
  </main>
</body>
</html>`))

type specOverviewItemView struct {
	Slug       string
	Title      string
	Status     string
	Revision   int64
	ShortSHA   string
	ApprovedBy string
	URLPath    string
	UpdatedAt  string
}

type specsOverviewPageView struct {
	ActorID   string
	ActorName string
	Items     []specOverviewItemView
}

var specsPageTmpl = template.Must(template.New("specs_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Спецификации — SDD Harness</title>
  <style>` + telegraphBaseCSS + `</style>
</head>
<body>
  <main class="tg-article">
    ` + hubTopNavHTML("specs") + `
    <div class="tg-kicker">
      <span class="tg-pill tg-pill-accent">Спецификации</span>
      <span>{{.ActorName}} (<code>{{.ActorID}}</code>)</span>
    </div>
    <h1 class="tg-title">Спецификации OpenSpec</h1>
    <p class="tg-subtitle">Актуальные спецификации возможностей, зарегистрированные в control-plane.</p>

    {{if not .Items}}
    <div class="tg-banner neutral">Спецификации еще не синхронизированы.</div>
    {{else}}
    <ul class="tg-mail-list">
      {{range .Items}}
      <li class="tg-mail-item">
        <div class="tg-mail-meta">
          <span class="tg-pill tg-pill-accent">{{.Slug}}</span>
          <span class="tg-pill">{{.Status}}</span>
          <span class="tg-pill">rev {{.Revision}}</span>
          {{if .ShortSHA}}<code>{{.ShortSHA}}</code>{{end}}
        </div>
        <a class="tg-mail-title" href="{{.URLPath}}">{{.Title}}</a>
        <div class="tg-mail-meta">
          {{if .ApprovedBy}}<span>Утвердил: {{.ApprovedBy}}</span>{{end}}
          <span>{{.UpdatedAt}}</span>
        </div>
      </li>
      {{end}}
    </ul>
    {{end}}
  </main>
</body>
</html>`))

type specDetailPageView struct {
	Slug           string
	Title          string
	Status         string
	Revision       int64
	CurrentSHA256  string
	ShortSHA       string
	ApprovedBy     string
	ApprovedSHA256 string
	UpdatedAt      string
	BodyHTML       template.HTML
}

var specDetailPageTmpl = template.Must(template.New("spec_detail_page").Parse(`<!doctype html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} — Спецификация</title>
  <style>` + telegraphBaseCSS + `</style>
</head>
<body>
  <main class="tg-article">
    ` + hubTopNavHTML("specs") + `
    <div class="tg-kicker">
      <a href="/specs" style="color:inherit;text-decoration:none">&larr; Все спецификации</a>
      <span>·</span>
      <span class="tg-pill">{{.Slug}}</span>
      <span class="tg-pill">{{.Status}}</span>
      <span class="tg-pill">rev {{.Revision}}</span>
      {{if .ApprovedBy}}<span>Утвердил: {{.ApprovedBy}}</span>{{end}}
      <span>·</span>
      <span>{{.UpdatedAt}}</span>
    </div>
    <h1 class="tg-title">{{.Title}}</h1>
    {{if .BodyHTML}}
    <div class="tg-body">{{.BodyHTML}}</div>
    {{else}}
    <div class="tg-banner neutral">Текст спецификации пока пуст.</div>
    {{end}}
    <footer class="tg-footer">
      SHA-256 спецификации: <code>{{.CurrentSHA256}}</code>
    </footer>
  </main>
</body>
</html>`))
