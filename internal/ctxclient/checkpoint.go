package ctxclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sdd-harness/sdd-harness/internal/openspec"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	CheckpointStagePlan   = "plan"
	CheckpointStageReview = "review"
)

// CheckpointBuildOptions задает параметры сборки и публикации страницы чекпоинта OpenSpec.
type CheckpointBuildOptions struct {
	WorktreeDir      string
	Change           string
	Stage            string // "plan" | "review"
	Title            string
	Subtitle         string
	RecipientActorID string
	GateLevel        string // default "L2"
	Audience         string // default "team"
	TaskID           string
	ChecksSummary    string
	IdempotencyKey   string
	Client           *Client
}

// CheckpointPageRequest соответствует контракту тела POST /api/v1/pages.
type CheckpointPageRequest struct {
	IdempotencyKey   string                   `json:"idempotency_key,omitempty"`
	TaskID           string                   `json:"task_id,omitempty"`
	RecipientActorID string                   `json:"recipient_actor_id,omitempty"`
	Audience         string                   `json:"audience,omitempty"`
	Kind             string                   `json:"kind,omitempty"`
	GateLevel        string                   `json:"gate_level,omitempty"`
	Title            string                   `json:"title"`
	Subtitle         string                   `json:"subtitle,omitempty"`
	BodyMarkdown     string                   `json:"body_markdown"`
	Mode             string                   `json:"mode"`
	Options          []store.ActionPageOption `json:"options"`
	AllowComment     *bool                    `json:"allow_comment,omitempty"`
}

// CheckpointDocument содержит собранный Markdown чекпоинта, контрольные суммы и готовый запрос POST /api/v1/pages.
type CheckpointDocument struct {
	Change         string                `json:"change"`
	Stage          string                `json:"stage"`
	Title          string                `json:"title"`
	Subtitle       string                `json:"subtitle,omitempty"`
	BodyMarkdown   string                `json:"body_markdown"`
	ContentSHA256  string                `json:"content_sha256"`
	IdempotencyKey string                `json:"idempotency_key"`
	IncludedFiles  []string              `json:"included_files"`
	SnapshotSHA256 string                `json:"snapshot_sha256,omitempty"`
	DiffReport     *ReviewDiffReport     `json:"diff_report,omitempty"`
	Request        CheckpointPageRequest `json:"request"`
}

// CheckpointPublishResult описывает опубликованную страницу чекпоинта (/pages/{id}).
type CheckpointPublishResult struct {
	ID             string           `json:"id"`
	Change         string           `json:"change"`
	Stage          string           `json:"stage"`
	GateLevel      string           `json:"gate_level"`
	Status         string           `json:"status"`
	ContentSHA256  string           `json:"content_sha256"`
	IdempotencyKey string           `json:"idempotency_key"`
	PagePath       string           `json:"page_path"`
	PageURL        string           `json:"page_url"`
	IncludedFiles  []string         `json:"included_files"`
	SnapshotSHA256 string           `json:"snapshot_sha256,omitempty"`
	Page           store.ActionPage `json:"page"`
}

type checkpointDocFile struct {
	relPath string
	content string
}

// BuildCheckpointDocument собирает полный, неусеченный Markdown-документ для CHECKPOINT 1 (plan)
// или CHECKPOINT 2 (review), включая все файлы активного изменения OpenSpec и (для review) сводку diff/проверок.
func BuildCheckpointDocument(ctx context.Context, opts CheckpointBuildOptions) (*CheckpointDocument, error) {
	stage := strings.ToLower(strings.TrimSpace(opts.Stage))
	if stage != CheckpointStagePlan && stage != CheckpointStageReview {
		return nil, fmt.Errorf("некорректный stage чекпоинта %q: допустимы plan или review", opts.Stage)
	}

	gate := strings.ToUpper(strings.TrimSpace(opts.GateLevel))
	if gate == "" {
		gate = store.GateLevelL2
	}
	if gate != store.GateLevelL1 && gate != store.GateLevelL2 && gate != store.GateLevelL3 {
		return nil, fmt.Errorf("некорректный gate_level %q: допустимы L1, L2 или L3", opts.GateLevel)
	}

	audience := strings.ToLower(strings.TrimSpace(opts.Audience))
	if audience == "" {
		audience = "team"
	}
	if audience != "team" && audience != "restricted" {
		return nil, fmt.Errorf("некорректная аудитория %q: допустимы team или restricted", opts.Audience)
	}

	explicitTaskID := ""
	if opts.TaskID != "" {
		trimmed := strings.TrimSpace(opts.TaskID)
		parsed, pErr := uuid.Parse(trimmed)
		if pErr != nil {
			return nil, fmt.Errorf("некорректный task_id %q: %w", opts.TaskID, pErr)
		}
		explicitTaskID = parsed.String()
	}

	dir := strings.TrimSpace(opts.WorktreeDir)
	if dir == "" {
		dir = "."
	}
	absDir := canonicalPath(dir)

	ch, err := resolveCheckpointChange(ctx, absDir, opts.Change)
	if err != nil {
		return nil, err
	}

	docs, err := readCompleteOpenSpecDocs(ch.Dir)
	if err != nil {
		return nil, fmt.Errorf("сборка документов OpenSpec для %q: %w", ch.Name, err)
	}

	includedFiles := make([]string, 0, len(docs))
	for _, d := range docs {
		includedFiles = append(includedFiles, d.relPath)
	}

	var diffReport *ReviewDiffReport
	var snapshotSHA string
	if stage == CheckpointStageReview {
		diffReport, err = BuildReviewDiffReport(ctx, absDir, "")
		if err != nil {
			return nil, fmt.Errorf("сборка сводки diff для чекпоинта review %q: %w", ch.Name, err)
		}
		if diffReport != nil {
			snapshotSHA = diffReport.SnapshotSHA256
		}
	}

	var body strings.Builder
	if stage == CheckpointStagePlan {
		fmt.Fprintf(&body, "# CHECKPOINT 1 (План): %s\n\n", ch.Name)
	} else {
		fmt.Fprintf(&body, "# CHECKPOINT 2 (Обзор): %s\n\n", ch.Name)
	}
	body.WriteString("Включенные документы OpenSpec (полный текст без обрезки):\n")
	for _, rel := range includedFiles {
		fmt.Fprintf(&body, "- `%s`\n", rel)
	}
	body.WriteByte('\n')

	if stage == CheckpointStageReview && diffReport != nil {
		body.WriteString("## Сводка изменений и верификации\n\n")
		fmt.Fprintf(&body, "- Ветка: `%s`\n", diffReport.Branch)
		fmt.Fprintf(&body, "- HEAD: `%s`\n", shortHexPrefix(diffReport.HeadSHA))
		if diffReport.BaseRef != "" {
			fmt.Fprintf(&body, "- Базовый ref: `%s`\n", FormatRefDisplay(diffReport.BaseRef))
		}
		if diffReport.SnapshotSHA256 != "" {
			fmt.Fprintf(&body, "- ReviewSnapshot SHA-256: `%s` (`%s`)\n", diffReport.SnapshotSHA256, diffReport.ShortSnapshotSHA)
		} else {
			body.WriteString("- ReviewSnapshot SHA-256: изменений не обнаружено\n")
		}
		fmt.Fprintf(&body, "- Изменено файлов: %d\n", diffReport.ChangedCount)
		if len(diffReport.Files) > 0 {
			body.WriteString("\n### Измененные файлы\n\n")
			for _, f := range diffReport.Files {
				fmt.Fprintf(&body, "- `%s` `%s`\n", f.Status, f.Path)
			}
		}
		if summary := strings.TrimSpace(opts.ChecksSummary); summary != "" {
			safeSummary := closeUnclosedMarkdownFence(summary)
			body.WriteString("\n### Верификация\n\n")
			body.WriteString(safeSummary)
			if !strings.HasSuffix(safeSummary, "\n") {
				body.WriteByte('\n')
			}
		}
		body.WriteByte('\n')
	}

	if blastSection := buildCheckpointBlastRadiusMarkdown(ctx, absDir, ch.Name, docs, opts.Client); blastSection != "" {
		body.WriteString(blastSection)
	}

	for _, d := range docs {
		rendered := formatCheckpointDocMarkdown(d.relPath, d.content)
		body.WriteString("---\n\n")
		fmt.Fprintf(&body, "## Документ: %s\n\n", d.relPath)
		body.WriteString(rendered)
		if !strings.HasSuffix(rendered, "\n") {
			body.WriteByte('\n')
		}
		body.WriteByte('\n')
	}

	bodyMarkdown := body.String()

	title := strings.TrimSpace(opts.Title)
	if title == "" {
		if stage == CheckpointStagePlan {
			title = fmt.Sprintf("CHECKPOINT 1 (План): %s", ch.Name)
		} else {
			title = fmt.Sprintf("CHECKPOINT 2 (Обзор): %s", ch.Name)
		}
	}

	subtitle := strings.TrimSpace(opts.Subtitle)
	if subtitle == "" {
		if stage == CheckpointStagePlan {
			subtitle = fmt.Sprintf("Полный пакет спецификации OpenSpec (%d док.)", len(includedFiles))
		} else if snapshotSHA != "" {
			subtitle = fmt.Sprintf("Обзор реализации и спецификации (%d док., snapshot %s)", len(includedFiles), shortHexPrefix(snapshotSHA))
		} else {
			subtitle = fmt.Sprintf("Обзор реализации и спецификации (%d док.)", len(includedFiles))
		}
	}

	taskID := resolveCheckpointTaskID(absDir, ch.Name, explicitTaskID)
	recipientActorID := strings.TrimSpace(opts.RecipientActorID)
	allowComment := true
	options := checkpointOptionsForStage(stage)

	contentSHA := store.ActionPage{
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        gate,
		TaskID:           taskID,
		RecipientActorID: recipientActorID,
		Audience:         audience,
		Title:            title,
		Subtitle:         subtitle,
		BodyMarkdown:     bodyMarkdown,
		Mode:             store.ActionPageModeSingle,
		Options:          options,
		AllowComment:     allowComment,
	}.ComputeContentSHA256()

	idempotencyKey := strings.TrimSpace(opts.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = buildCheckpointIdempotencyKey(stage, ch.Name, contentSHA)
	}

	req := CheckpointPageRequest{
		IdempotencyKey:   idempotencyKey,
		TaskID:           taskID,
		RecipientActorID: recipientActorID,
		Audience:         audience,
		Kind:             store.ActionPageKindCheckpoint,
		GateLevel:        gate,
		Title:            title,
		Subtitle:         subtitle,
		BodyMarkdown:     bodyMarkdown,
		Mode:             store.ActionPageModeSingle,
		Options:          options,
		AllowComment:     &allowComment,
	}

	return &CheckpointDocument{
		Change:         ch.Name,
		Stage:          stage,
		Title:          title,
		Subtitle:       subtitle,
		BodyMarkdown:   bodyMarkdown,
		ContentSHA256:  contentSHA,
		IdempotencyKey: idempotencyKey,
		IncludedFiles:  includedFiles,
		SnapshotSHA256: snapshotSHA,
		DiffReport:     diffReport,
		Request:        req,
	}, nil
}

// PublishCheckpoint собирает документы чекпоинта и публикует идемпотентную ActionPage через POST /api/v1/pages.
func PublishCheckpoint(ctx context.Context, client *Client, opts CheckpointBuildOptions) (*CheckpointPublishResult, error) {
	if client == nil || strings.TrimSpace(client.BaseURL) == "" {
		return nil, errors.New("control-plane client is required")
	}
	if opts.Client == nil {
		opts.Client = client
	}
	doc, err := BuildCheckpointDocument(ctx, opts)
	if err != nil {
		return nil, err
	}
	raw, err := client.DoJSON(ctx, http.MethodPost, "/api/v1/pages", doc.Request)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Page     store.ActionPage `json:"page"`
		PagePath string           `json:"page_path"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("разобрать ответ POST /api/v1/pages: %w", err)
	}
	pageURL, err := joinControlPlaneURL(client.BaseURL, resp.PagePath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(doc.Request.TaskID) != "" {
		syncTaskSummaryFromProposalBestEffort(ctx, client, opts.WorktreeDir, doc.Change, doc.Request.TaskID)
	}
	return &CheckpointPublishResult{
		ID:             resp.Page.ID,
		Change:         doc.Change,
		Stage:          doc.Stage,
		GateLevel:      resp.Page.GateLevel,
		Status:         resp.Page.Status,
		ContentSHA256:  resp.Page.ContentSHA256,
		IdempotencyKey: doc.IdempotencyKey,
		PagePath:       resp.PagePath,
		PageURL:        pageURL,
		IncludedFiles:  doc.IncludedFiles,
		SnapshotSHA256: doc.SnapshotSHA256,
		Page:           resp.Page,
	}, nil
}

func readCompleteOpenSpecDocs(changeDir string) ([]checkpointDocFile, error) {
	required := []string{"proposal.md", "design.md", "tasks.md"}
	docs := make([]checkpointDocFile, 0, len(required)+2)
	for _, rel := range required {
		raw, err := os.ReadFile(filepath.Join(changeDir, rel))
		if err != nil {
			return nil, fmt.Errorf("не удалось прочитать обязательный документ %s: %w", rel, err)
		}
		docs = append(docs, checkpointDocFile{
			relPath: rel,
			content: string(raw),
		})
	}

	specsDir := filepath.Join(changeDir, "specs")
	entries, err := os.ReadDir(specsDir)
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать каталог specs/: %w", err)
	}
	var capDirs []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		capDirs = append(capDirs, e.Name())
	}
	sort.Strings(capDirs)

	specCount := 0
	for _, capName := range capDirs {
		specPath := filepath.Join(specsDir, capName, "spec.md")
		raw, rErr := os.ReadFile(specPath)
		if rErr != nil {
			return nil, fmt.Errorf("не удалось прочитать specs/%s/spec.md: %w", capName, rErr)
		}
		specCount++
		docs = append(docs, checkpointDocFile{
			relPath: "specs/" + capName + "/spec.md",
			content: string(raw),
		})
	}
	if specCount == 0 {
		return nil, errors.New("не найдено ни одного файла specs/<capability>/spec.md")
	}
	return docs, nil
}

func resolveCheckpointChange(ctx context.Context, absDir, changeName string) (*OpenSpecChangeInfo, error) {
	changes, err := ListOpenSpecChanges(absDir)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, errors.New("в этом worktree нет активных изменений OpenSpec")
	}
	target := strings.TrimSpace(changeName)
	if target != "" {
		for i := range changes {
			if changes[i].Name == target {
				return &changes[i], nil
			}
		}
		return nil, fmt.Errorf("активное изменение OpenSpec %q не найдено", target)
	}
	if len(changes) == 1 {
		return &changes[0], nil
	}

	// Несколько активных изменений: сопоставляем строго с session.SpecSlug или кандидатами ветки/каталога,
	// иначе отказываем fail-closed с перечислением кандидатов.
	sess, _ := LoadSessionBinding(absDir)
	if sess != nil && strings.TrimSpace(sess.SpecSlug) != "" {
		want := strings.TrimSpace(sess.SpecSlug)
		for i := range changes {
			if changes[i].Name == want {
				return &changes[i], nil
			}
		}
	}
	branch, _ := GitCurrentBranch(ctx, absDir)
	for _, cand := range extractSlugCandidates(branch, absDir) {
		for i := range changes {
			if changes[i].Name == cand {
				return &changes[i], nil
			}
		}
	}

	names := make([]string, len(changes))
	for i, c := range changes {
		names[i] = c.Name
	}
	sort.Strings(names)
	return nil, fmt.Errorf("обнаружено несколько активных изменений OpenSpec (%s) и ни одно не совпадает с сессией или веткой; укажите --change <slug>", strings.Join(names, ", "))
}

func formatCheckpointDocMarkdown(relPath, content string) string {
	out := content
	if relPath == "proposal.md" {
		out = wrapYAMLFrontmatterForMarkdown(out)
	}
	return closeUnclosedMarkdownFence(out)
}

func wrapYAMLFrontmatterForMarkdown(content string) string {
	noBOM := strings.TrimPrefix(content, "\uFEFF")
	normalized := strings.ReplaceAll(noBOM, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" || strings.TrimSpace(lines[1]) == "" {
		return content
	}
	endIdx := -1
	hasKeyValue := false
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "---" {
			endIdx = i
			break
		}
		if strings.HasPrefix(trimmed, "##") {
			return content
		}
		if strings.Contains(trimmed, ":") {
			hasKeyValue = true
		}
	}
	if endIdx < 2 || !hasKeyValue {
		return content
	}
	fmBlock := strings.Join(lines[:endIdx+1], "\n")
	fence := safeBacktickFence(fmBlock)
	var b strings.Builder
	b.WriteString(fence)
	b.WriteString("yaml\n")
	b.WriteString(fmBlock)
	b.WriteByte('\n')
	b.WriteString(fence)
	if endIdx+1 < len(lines) {
		rest := strings.Join(lines[endIdx+1:], "\n")
		if rest != "" {
			if strings.HasPrefix(rest, "\n") {
				b.WriteByte('\n')
			} else {
				b.WriteString("\n\n")
			}
			b.WriteString(rest)
		} else {
			b.WriteByte('\n')
		}
	} else {
		b.WriteByte('\n')
	}
	return b.String()
}

func safeBacktickFence(s string) string {
	maxRun := 0
	cur := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			cur++
			if cur > maxRun {
				maxRun = cur
			}
		} else {
			cur = 0
		}
	}
	if maxRun < 3 {
		return "```"
	}
	return strings.Repeat("`", maxRun+1)
}

func closeUnclosedMarkdownFence(s string) string {
	normalized := strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	var (
		inFence   bool
		fenceChar byte
		fenceLen  int
	)
	for _, line := range lines {
		spaces := 0
		for spaces < len(line) && spaces < 4 && line[spaces] == ' ' {
			spaces++
		}
		if spaces == 4 {
			continue
		}
		rest := line[spaces:]
		if len(rest) < 3 || (rest[0] != '`' && rest[0] != '~') {
			continue
		}
		ch := rest[0]
		run := 0
		for run < len(rest) && rest[run] == ch {
			run++
		}
		if run < 3 {
			continue
		}
		after := rest[run:]
		if !inFence {
			if ch == '`' && strings.ContainsRune(after, '`') {
				continue
			}
			inFence = true
			fenceChar = ch
			fenceLen = run
		} else if ch == fenceChar && run >= fenceLen && strings.Trim(after, " \t") == "" {
			inFence = false
			fenceChar = 0
			fenceLen = 0
		}
	}
	if !inFence {
		return s
	}
	var b strings.Builder
	b.WriteString(s)
	if !strings.HasSuffix(s, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString(strings.Repeat(string(fenceChar), fenceLen))
	b.WriteByte('\n')
	return b.String()
}

func checkpointOptionsForStage(stage string) []store.ActionPageOption {
	if stage == CheckpointStageReview {
		return []store.ActionPageOption{
			{
				ID:          "A",
				Label:       "Принять, зафиксировать и слить в main",
				Description: "Завершить изменение, выполнить слияние в main и синхронизацию контекста",
				Style:       "primary",
			},
			{
				ID:          "B",
				Label:       "Нужны правки по обзору (укажу в комментарии)",
				Description: "Вернуться к доработке кода или спецификации по замечаниям",
				Style:       "secondary",
			},
			{
				ID:          "C",
				Label:       "Принять без слияния в main",
				Description: "Зафиксировать результат в текущей ветке без слияния в main",
				Style:       "secondary",
			},
		}
	}
	return []store.ActionPageOption{
		{
			ID:          "A",
			Label:       "Утвердить спецификацию и перейти к реализации",
			Description: "Переключить worktree в фазу implement и начать реализацию по утвержденному плану",
			Style:       "primary",
		},
		{
			ID:          "B",
			Label:       "Нужны правки в спецификации (укажу в комментарии)",
			Description: "Остаться в фазе spec и доработать документы по замечаниям",
			Style:       "secondary",
		},
		{
			ID:          "C",
			Label:       "Обсудить архитектуру перед реализацией",
			Description: "Провести дополнительное обсуждение до перехода к коду",
			Style:       "secondary",
		},
	}
}

func buildCheckpointIdempotencyKey(stage, slug, contentSHA string) string {
	short := shortHexPrefix(contentSHA)
	prefix := "checkpoint:" + stage + ":"
	suffix := ":" + short
	maxSlugLen := 128 - len(prefix) - len(suffix)
	s := slug
	if maxSlugLen > 0 && len(s) > maxSlugLen {
		s = s[:maxSlugLen]
	}
	return prefix + s + suffix
}

func resolveCheckpointTaskID(absDir, slug, explicit string) string {
	if id := strings.TrimSpace(explicit); id != "" {
		return id
	}
	parseUUID := func(raw string) string {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return ""
		}
		if parsed, err := uuid.Parse(trimmed); err == nil {
			return parsed.String()
		}
		return ""
	}
	if slug != "" {
		if raw, err := os.ReadFile(filepath.Join(absDir, "openspec", "changes", slug, ".task-id")); err == nil {
			if id := parseUUID(string(raw)); id != "" {
				return id
			}
		}
	}
	if sess, err := LoadSessionBinding(absDir); err == nil && sess != nil {
		sessSlug := strings.TrimSpace(sess.SpecSlug)
		if sessSlug == "" || sessSlug == slug {
			if id := parseUUID(sess.TaskID); id != "" {
				return id
			}
		}
	}
	return ""
}

func joinControlPlaneURL(baseURL, pagePath string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return "", fmt.Errorf("некорректный базовый URL CTX Hub: %q", baseURL)
	}
	rel, err := url.Parse(strings.TrimSpace(pagePath))
	if err != nil {
		return "", fmt.Errorf("некорректный путь страницы: %q", pagePath)
	}
	relPath := rel.Path
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}
	prefix := strings.TrimRight(base.Path, "/")
	link := url.URL{
		Scheme:   base.Scheme,
		Host:     base.Host,
		Path:     prefix + relPath,
		RawQuery: rel.RawQuery,
		Fragment: rel.Fragment,
	}
	return link.String(), nil
}

func syncTaskSummaryFromProposalBestEffort(ctx context.Context, client *Client, dir, changeSlug, taskID string) {
	if client == nil || strings.TrimSpace(taskID) == "" || strings.TrimSpace(changeSlug) == "" {
		return
	}
	absDir := strings.TrimSpace(dir)
	if absDir == "" {
		absDir = "."
	}
	proposalPath := filepath.Join(absDir, "openspec", "changes", changeSlug, "proposal.md")
	rawBytes, err := os.ReadFile(proposalPath)
	if err != nil || len(rawBytes) == 0 {
		return
	}
	propTitle, propDesc := extractTaskSummaryFromProposal(string(rawBytes), changeSlug)
	if propTitle == "" && propDesc == "" {
		return
	}
	subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	task, err := client.GetTask(subCtx, taskID)
	if err != nil || task == nil {
		return
	}
	patch := PatchTaskRequest{ExpectedRevision: task.Revision}
	changed := false
	curTitle := strings.TrimSpace(task.Title)
	if propTitle != "" && (curTitle == "" || strings.EqualFold(curTitle, changeSlug)) {
		t := propTitle
		patch.Title = &t
		changed = true
	}
	if propDesc != "" && strings.TrimSpace(task.Description) == "" {
		d := propDesc
		patch.Description = &d
		changed = true
	}
	if !changed {
		return
	}
	_, _ = client.PatchTask(subCtx, taskID, patch)
}

func extractTaskSummaryFromProposal(rawMD, changeSlug string) (string, string) {
	normalized := strings.ReplaceAll(rawMD, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	idx := 0
	for idx < len(lines) && strings.TrimSpace(lines[idx]) == "" {
		idx++
	}
	if idx < len(lines) && strings.TrimSpace(lines[idx]) == "---" {
		for j := idx + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				idx = j + 1
				break
			}
		}
	}

	var title string
	var section string
	var whyLines []string
	var whatLines []string

	for ; idx < len(lines); idx++ {
		raw := lines[idx]
		trimmed := strings.TrimSpace(raw)
		if title == "" && strings.HasPrefix(trimmed, "# ") {
			title = cleanProposalHeading(strings.TrimSpace(strings.TrimPrefix(trimmed, "# ")), changeSlug)
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			h := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "## ")))
			switch {
			case strings.HasPrefix(h, "why") || strings.HasPrefix(h, "зачем") || strings.HasPrefix(h, "проблема"):
				section = "why"
			case strings.HasPrefix(h, "what changes") || strings.HasPrefix(h, "что меняется") || strings.HasPrefix(h, "изменения"):
				section = "what"
			default:
				section = ""
			}
			continue
		}
		switch section {
		case "why":
			whyLines = append(whyLines, raw)
		case "what":
			whatLines = append(whatLines, raw)
		}
	}

	whyText := strings.TrimSpace(strings.Join(whyLines, "\n"))
	whatText := strings.TrimSpace(strings.Join(whatLines, "\n"))
	if isProposalPlaceholder(whyText) {
		whyText = ""
	}
	if isProposalPlaceholder(whatText) {
		whatText = ""
	}
	var descParts []string
	if whyText != "" {
		descParts = append(descParts, whyText)
	}
	if whatText != "" {
		descParts = append(descParts, "**Что меняется:**\n"+whatText)
	}
	desc := strings.TrimSpace(strings.Join(descParts, "\n\n"))
	runes := []rune(desc)
	if len(runes) > 2000 {
		desc = strings.TrimSpace(string(runes[:1997])) + "..."
	}
	return title, desc
}

func cleanProposalHeading(raw, changeSlug string) string {
	s := strings.TrimSpace(raw)
	for _, prefix := range []string{"Proposal:", "proposal:", "Предложение:"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
			break
		}
	}
	if changeSlug != "" {
		suffix := "(" + changeSlug + ")"
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, suffix))
		}
	}
	if isProposalPlaceholder(s) || strings.EqualFold(s, changeSlug) {
		return ""
	}
	return s
}

func isProposalPlaceholder(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	if low == "" {
		return true
	}
	return low == "todo" || low == "tbd" || low == "..." || strings.HasPrefix(low, "todo:")
}

func buildCheckpointBlastRadiusMarkdown(
	ctx context.Context,
	absDir string,
	changeName string,
	docs []checkpointDocFile,
	client *Client,
) string {
	manifest, err := openspec.LoadArchitecture(absDir)
	if err != nil || manifest == nil {
		return ""
	}

	exposed := make(map[string]string)
	addExposed := func(list []openspec.ContractExpose) {
		for _, ex := range list {
			slug := strings.TrimSpace(ex.Slug)
			if slug == "" {
				continue
			}
			exposed[strings.ToLower(slug)] = slug
		}
	}
	addExposed(manifest.Exposes)
	for _, c := range manifest.Containers {
		addExposed(c.Exposes)
	}
	if len(exposed) == 0 {
		return ""
	}

	touchedSet := make(map[string]string)
	checkCandidate := func(cand string) {
		low := strings.ToLower(strings.TrimSpace(cand))
		if low == "" {
			return
		}
		if canonical, ok := exposed[low]; ok {
			touchedSet[low] = canonical
		}
	}
	checkCandidate(changeName)
	for _, d := range docs {
		if strings.HasPrefix(d.relPath, "specs/") && strings.HasSuffix(d.relPath, "/spec.md") {
			capName := strings.TrimSuffix(strings.TrimPrefix(d.relPath, "specs/"), "/spec.md")
			checkCandidate(capName)
		}
	}
	if len(touchedSet) == 0 {
		return ""
	}

	if client == nil || strings.TrimSpace(client.BaseURL) == "" {
		return ""
	}

	subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	graph, err := client.GetArchitectureGraph(subCtx)
	if err != nil || graph == nil || len(graph.Edges) == 0 {
		return ""
	}

	providerID := strings.ToLower(strings.TrimSpace(manifest.RepoID))
	var affected []store.RepoDependency
	for _, edge := range graph.Edges {
		if providerID != "" && !strings.EqualFold(strings.TrimSpace(edge.ProviderRepoID), providerID) {
			continue
		}
		if _, ok := touchedSet[strings.ToLower(strings.TrimSpace(edge.ContractSlug))]; !ok {
			continue
		}
		affected = append(affected, edge)
	}
	if len(affected) == 0 {
		return ""
	}

	sort.Slice(affected, func(i, j int) bool {
		if affected[i].ContractSlug != affected[j].ContractSlug {
			return affected[i].ContractSlug < affected[j].ContractSlug
		}
		if affected[i].ConsumerRepoID != affected[j].ConsumerRepoID {
			return affected[i].ConsumerRepoID < affected[j].ConsumerRepoID
		}
		return affected[i].PinnedSHA256 < affected[j].PinnedSHA256
	})

	touchedList := make([]string, 0, len(touchedSet))
	for _, canonical := range touchedSet {
		touchedList = append(touchedList, "`"+canonical+"`")
	}
	sort.Strings(touchedList)

	var b strings.Builder
	b.WriteString("## Blast Radius (C2)\n\n")
	fmt.Fprintf(&b, "ВНИМАНИЕ: изменение затрагивает публичные контракты (%s), что может вызвать `CONTRACT DRIFT` у зависимых C2-потребителей.\n\n", strings.Join(touchedList, ", "))
	for _, edge := range affected {
		pinned := strings.TrimSpace(edge.PinnedSHA256)
		if pinned == "" {
			pinned = "none"
		}
		driftTag := ""
		if edge.Drifted {
			driftTag = " [DRIFT]"
		}
		fmt.Fprintf(&b, "- `%s` -- контракт `%s`, `pinned_sha256`: `%s`%s\n", edge.ConsumerRepoID, edge.ContractSlug, pinned, driftTag)
	}
	b.WriteByte('\n')
	return b.String()
}
