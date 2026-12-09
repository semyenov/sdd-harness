package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/api/views"
)

func wantsJSONResponse(req *http.Request) bool {
	if req == nil {
		return false
	}
	path := ""
	if req.URL != nil {
		path = req.URL.Path
	}
	if strings.HasPrefix(path, "/api/") ||
		path == "/mcp" || strings.HasPrefix(path, "/mcp/") ||
		strings.HasPrefix(path, "/schemas/") ||
		strings.HasPrefix(path, "/openapi") ||
		path == "/docs" || strings.HasPrefix(path, "/docs/") {
		return true
	}
	accept := strings.ToLower(req.Header.Get("Accept"))
	if (strings.Contains(accept, "application/json") || strings.Contains(accept, "application/problem+json")) &&
		!strings.Contains(accept, "text/html") {
		return true
	}
	return false
}

func errorPageCopy(status int) (heading string, description string) {
	switch status {
	case http.StatusBadRequest:
		return "Некорректный запрос", "Запрос содержит неверные параметры или повреждённые данные."
	case http.StatusUnauthorized:
		return "Требуется авторизация", "Сессия истекла или не найдена. Войдите с персональным токеном доступа."
	case http.StatusForbidden:
		return "Доступ запрещён", "У вашей учётной записи недостаточно прав для этого действия или истёк CSRF-токен."
	case http.StatusNotFound:
		return "Страница не найдена", "Запрошенная страница или ресурс не существует, был удалён или недоступен."
	case http.StatusMethodNotAllowed:
		return "Метод не поддерживается", "Этот HTTP-метод не разрешён для данного адреса."
	case http.StatusUnprocessableEntity:
		return "Невозможно обработать запрос", "Проверьте корректность введённых данных и попробуйте снова."
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "Сервис временно недоступен", "Повторите попытку через несколько секунд."
	default:
		if status >= 500 {
			return "Внутренняя ошибка сервера", "Произошла непредвиденная ошибка при обработке запроса. Попробуйте обновить страницу позже."
		}
		return "Ошибка запроса", "Не удалось выполнить запрос. Проверьте адрес и попробуйте снова."
	}
}

func sanitizeErrorPath(req *http.Request) string {
	if req == nil || req.URL == nil {
		return ""
	}
	p := strings.TrimSpace(req.URL.Path)
	if p == "" {
		return ""
	}
	runes := []rune(p)
	if len(runes) > 120 {
		return string(runes[:120]) + "..."
	}
	return p
}

func renderErrorPage(w http.ResponseWriter, req *http.Request, deps Dependencies, status int, detail string) {
	if status < 400 || status > 599 {
		status = http.StatusInternalServerError
	}
	if wantsJSONResponse(req) {
		msg := strings.TrimSpace(detail)
		if msg == "" || status >= 500 {
			msg = http.StatusText(status)
		}
		w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status,
			"title":  http.StatusText(status),
			"detail": msg,
		})
		return
	}

	heading, description := errorPageCopy(status)
	if trimmed := strings.TrimSpace(detail); trimmed != "" && status < 500 {
		description = trimmed
	}

	ctx := context.Background()
	if req != nil {
		ctx = req.Context()
	}

	var shellPtr *views.NavShell
	if status < 500 && deps.Repo != nil && req != nil {
		if res, err := authenticateWithHeaders(
			ctx,
			deps.Repo,
			req.Header.Get("Authorization"),
			req.Header.Get("X-Workspace-Token"),
			req.Header.Get("Cookie"),
		); err == nil && res != nil && res.Actor != nil && res.Actor.Active {
			s := toViewNavShell(buildNavShellForAuth(ctx, deps.Repo, res))
			shellPtr = &s
		}
	}

	data := views.ErrorPageData{
		Status:      status,
		Heading:     heading,
		Description: description,
		Path:        sanitizeErrorPath(req),
		Shell:       shellPtr,
		Assets:      uiAssets.viewPaths(),
	}
	renderTempl(w, ctx, status, views.ErrorPage(data))
}
