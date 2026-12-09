package api

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
)

type teamActorRowView struct {
	ID                string
	Name              string
	Initials          string
	Role              string
	RoleLabel         string
	Active            bool
	CreatedAt         string
	CreatedDate       string
	IsSelf            bool
	IsLastActiveAdmin bool
	RoleAction        string
	DeactAction       string
	ActivateAction    string
	RotateAction      string
}

type teamPageView struct {
	Shell              navShellView
	ActorID            string
	ActorName          string
	IsAdmin            bool
	CSRFToken          string
	Filter             string
	AllCount           int
	ActiveCount        int
	InactiveCount      int
	AdminCount         int
	OpenCreateForm     bool
	OneTimeToken       string
	OneTimeActorID     string
	OneTimeActorName   string
	OneTimeActionLabel string
	OnboardingCommand  string
	SelfRotated        bool
	ErrorMessage       string
	NoticeMessage      string
	Actors             []teamActorRowView
}

type teamPageFlash struct {
	OpenCreateForm     bool
	OneTimeToken       string
	OneTimeActorID     string
	OneTimeActorName   string
	OneTimeActionLabel string
	OnboardingCommand  string
	SelfRotated        bool
	ErrorMessage       string
	NoticeMessage      string
}

func registerTeamPageRoutes(r chi.Router, deps Dependencies, sseHub *sseActorHub) {
	registerArchitecturePageRoutes(r, deps)
	r.Get("/team", func(w http.ResponseWriter, req *http.Request) {
		handleGetTeamHTML(w, req, deps)
	})
	r.Post("/team/actors", func(w http.ResponseWriter, req *http.Request) {
		handlePostTeamCreateActorHTML(w, req, deps)
	})
	r.Post("/team/actors/{id}/role", func(w http.ResponseWriter, req *http.Request) {
		handlePostTeamUpdateRoleHTML(w, req, deps)
	})
	r.Post("/team/actors/{id}/deactivate", func(w http.ResponseWriter, req *http.Request) {
		handlePostTeamSetActiveHTML(w, req, deps, sseHub, false)
	})
	r.Post("/team/actors/{id}/activate", func(w http.ResponseWriter, req *http.Request) {
		handlePostTeamSetActiveHTML(w, req, deps, sseHub, true)
	})
	r.Post("/team/actors/{id}/rotate-token", func(w http.ResponseWriter, req *http.Request) {
		handlePostTeamRotateTokenHTML(w, req, deps, sseHub)
	})
}

func handleGetTeamHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	// Аутентификация строго ДО чтения таблицы actors.
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		renderLoginPage(w, req.Context())
		return
	}
	renderTeamPage(w, req, deps, res, http.StatusOK, teamPageFlash{})
}

func requireTeamAdminFormAuth(w http.ResponseWriter, req *http.Request, deps Dependencies) (context.Context, *authResult, bool) {
	res, err := authenticateHTTPRequest(req.Context(), deps.Repo, req)
	if err != nil || res == nil || res.Actor == nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, nil, false
	}
	if res.AuthMode != "cookie" || res.Session == nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "cookie session required", http.StatusForbidden)
		return nil, nil, false
	}
	req.Body = http.MaxBytesReader(w, req.Body, maxActionPageBodyBytes)
	if err := req.ParseForm(); err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "invalid form", http.StatusBadRequest)
		return nil, nil, false
	}
	if !constantTimeEqual(strings.TrimSpace(req.PostFormValue("csrf_token")), res.Session.CSRFToken) {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "invalid csrf token", http.StatusForbidden)
		return nil, nil, false
	}
	if res.Actor.Role != contracts.RoleAdmin {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "admin role required", http.StatusForbidden)
		return nil, nil, false
	}
	webCtx := context.WithValue(req.Context(), executorCtxKey{}, resolveExecutorFromRequest(res.AuthMode, res.Session, "", "", "", false))
	return webCtx, res, true
}

func teamPathActorID(req *http.Request) string {
	raw := chi.URLParam(req, "id")
	if req.URL.RawPath != "" {
		if unescaped, err := url.PathUnescape(raw); err == nil {
			raw = unescaped
		}
	}
	return strings.TrimSpace(raw)
}

func handlePostTeamCreateActorHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	webCtx, res, ok := requireTeamAdminFormAuth(w, req, deps)
	if !ok {
		return
	}
	id := strings.TrimSpace(req.PostFormValue("id"))
	name := strings.TrimSpace(req.PostFormValue("name"))
	role := contracts.Role(strings.TrimSpace(req.PostFormValue("role")))

	created, rawToken, status, msg := createActorCore(webCtx, deps, res.Actor, id, name, role)
	if status != http.StatusCreated {
		renderTeamPage(w, req, deps, res, status, teamPageFlash{
			OpenCreateForm: true,
			ErrorMessage:   localizeActorLifecycleError(status, msg),
		})
		return
	}
	// Рендерим одноразовый токен строго в немедленном POST-ответе без редиректа и кэширования.
	renderTeamPage(w, req, deps, res, http.StatusOK, teamPageFlash{
		OneTimeToken:       rawToken,
		OneTimeActorID:     created.ID,
		OneTimeActorName:   created.Name,
		OneTimeActionLabel: "Создан новый участник",
	})
}

func handlePostTeamUpdateRoleHTML(w http.ResponseWriter, req *http.Request, deps Dependencies) {
	webCtx, res, ok := requireTeamAdminFormAuth(w, req, deps)
	if !ok {
		return
	}
	targetID := teamPathActorID(req)
	role := contracts.Role(strings.TrimSpace(req.PostFormValue("role")))
	_, status, msg := updateActorRoleCore(webCtx, deps, res.Actor, targetID, role)
	if status != http.StatusOK {
		renderTeamPage(w, req, deps, res, status, teamPageFlash{ErrorMessage: localizeActorLifecycleError(status, msg)})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, "/team", http.StatusSeeOther)
}

func handlePostTeamSetActiveHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, sseHub *sseActorHub, active bool) {
	webCtx, res, ok := requireTeamAdminFormAuth(w, req, deps)
	if !ok {
		return
	}
	targetID := teamPathActorID(req)
	_, _, _, status, msg := setActorActiveCore(webCtx, deps, sseHub, res.Actor, targetID, active)
	if status != http.StatusOK {
		renderTeamPage(w, req, deps, res, status, teamPageFlash{ErrorMessage: localizeActorLifecycleError(status, msg)})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, req, "/team", http.StatusSeeOther)
}

func handlePostTeamRotateTokenHTML(w http.ResponseWriter, req *http.Request, deps Dependencies, sseHub *sseActorHub) {
	webCtx, res, ok := requireTeamAdminFormAuth(w, req, deps)
	if !ok {
		return
	}
	targetID := teamPathActorID(req)
	updated, rawToken, _, _, status, msg := rotateActorTokenCore(webCtx, deps, sseHub, res.Actor, targetID)
	if status != http.StatusOK {
		renderTeamPage(w, req, deps, res, status, teamPageFlash{ErrorMessage: localizeActorLifecycleError(status, msg)})
		return
	}
	// Рендерим одноразовый токен строго в немедленном POST-ответе без редиректа и кэширования.
	renderTeamPage(w, req, deps, res, http.StatusOK, teamPageFlash{
		OneTimeToken:       rawToken,
		OneTimeActorID:     updated.ID,
		OneTimeActorName:   updated.Name,
		OneTimeActionLabel: "Токен ротирован",
		SelfRotated:        updated.ID == res.Actor.ID,
	})
}

func localizeActorLifecycleError(status int, fallback string) string {
	switch status {
	case http.StatusConflict:
		if strings.Contains(fallback, "last active admin") {
			return "Нельзя понизить или деактивировать последнего активного администратора."
		}
		if strings.Contains(fallback, "already exists") {
			return "Участник с таким ID уже существует."
		}
	case http.StatusUnprocessableEntity:
		return "Проверьте корректность полей: ID (a-z, 0-9, ., _, -), имя и роль (admin, member, viewer)."
	case http.StatusNotFound:
		return "Участник не найден."
	}
	return fallback
}

func renderTeamPage(w http.ResponseWriter, req *http.Request, deps Dependencies, res *authResult, status int, flash teamPageFlash) {
	ctx := req.Context()
	actors, err := deps.Repo.ListAllActors(ctx)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "failed to load team actors", http.StatusInternalServerError)
		return
	}
	sort.Slice(actors, func(i, j int) bool {
		if actors[i].Active != actors[j].Active {
			return actors[i].Active
		}
		return actors[i].ID < actors[j].ID
	})

	rows := make([]teamActorRowView, 0, len(actors))
	activeCount := 0
	inactiveCount := 0
	adminCount := 0
	for _, a := range actors {
		if a.Active {
			activeCount++
			if a.Role == contracts.RoleAdmin {
				adminCount++
			}
		} else {
			inactiveCount++
		}
	}
	filter := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("filter")))
	if filter != "active" && filter != "admin" && filter != "inactive" {
		filter = "all"
	}
	for _, a := range actors {
		if filter == "active" && !a.Active {
			continue
		}
		if filter == "admin" && (!a.Active || a.Role != contracts.RoleAdmin) {
			continue
		}
		if filter == "inactive" && a.Active {
			continue
		}
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = a.ID
		}
		createdAt := ""
		createdDate := ""
		if !a.CreatedAt.IsZero() {
			utc := a.CreatedAt.UTC()
			createdAt = utc.Format("2006-01-02 15:04 UTC")
			createdDate = utc.Format("2006-01-02")
		}
		escapedID := url.PathEscape(a.ID)
		rows = append(rows, teamActorRowView{
			ID:                a.ID,
			Name:              name,
			Initials:          teamActorInitials(name, a.ID),
			Role:              string(a.Role),
			RoleLabel:         teamRoleLabel(a.Role),
			Active:            a.Active,
			CreatedAt:         createdAt,
			CreatedDate:       createdDate,
			IsSelf:            a.ID == res.Actor.ID,
			IsLastActiveAdmin: a.Active && a.Role == contracts.RoleAdmin && adminCount == 1,
			RoleAction:        "/team/actors/" + escapedID + "/role",
			DeactAction:       "/team/actors/" + escapedID + "/deactivate",
			ActivateAction:    "/team/actors/" + escapedID + "/activate",
			RotateAction:      "/team/actors/" + escapedID + "/rotate-token",
		})
	}

	actorName := strings.TrimSpace(res.Actor.Name)
	if actorName == "" {
		actorName = res.Actor.ID
	}
	csrf := ""
	if res.Session != nil {
		csrf = res.Session.CSRFToken
	}
	isAdmin := res.Actor.Role == contracts.RoleAdmin && res.AuthMode == "cookie" && res.Session != nil

	onboardingCmd := ""
	if flash.OneTimeToken != "" {
		scheme := "http"
		if req.TLS != nil || strings.EqualFold(req.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		origin := scheme + "://" + req.Host
		onboardingCmd = "curl -fsSL " + origin + "/install.sh | sh && printf '%s\\n' '" + flash.OneTimeToken + "' | ~/.local/bin/ctx setup --url " + origin + " --token-stdin"
	}

	renderHTML(w, status, func(buf *bytes.Buffer) error {
		return teamPageTmpl.Execute(buf, teamPageView{
			Shell:              buildNavShellForAuth(ctx, deps.Repo, res),
			ActorID:            res.Actor.ID,
			ActorName:          actorName,
			IsAdmin:            isAdmin,
			CSRFToken:          csrf,
			Filter:             filter,
			AllCount:           len(actors),
			ActiveCount:        activeCount,
			InactiveCount:      inactiveCount,
			AdminCount:         adminCount,
			OpenCreateForm:     flash.OpenCreateForm,
			OneTimeToken:       flash.OneTimeToken,
			OneTimeActorID:     flash.OneTimeActorID,
			OneTimeActorName:   flash.OneTimeActorName,
			OneTimeActionLabel: flash.OneTimeActionLabel,
			OnboardingCommand:  onboardingCmd,
			SelfRotated:        flash.SelfRotated,
			ErrorMessage:       flash.ErrorMessage,
			NoticeMessage:      flash.NoticeMessage,
			Actors:             rows,
		})
	})
}

func teamRoleLabel(role contracts.Role) string {
	switch role {
	case contracts.RoleAdmin:
		return "Админ"
	case contracts.RoleMember:
		return "Участник"
	case contracts.RoleViewer:
		return "Наблюдатель"
	default:
		return string(role)
	}
}

func teamActorInitials(name, id string) string {
	src := strings.TrimSpace(name)
	if src == "" {
		src = strings.TrimSpace(id)
	}
	parts := strings.FieldsFunc(src, func(r rune) bool {
		return unicode.IsSpace(r) || r == '-' || r == '_' || r == '.'
	})
	var letters []rune
	for _, p := range parts {
		for _, r := range p {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				letters = append(letters, unicode.ToUpper(r))
				break
			}
		}
		if len(letters) == 2 {
			break
		}
	}
	if len(letters) == 0 {
		return "?"
	}
	return string(letters)
}
