package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources/achat"
	"github.com/sdd-harness/sdd-harness/internal/sources/localstore"
	"github.com/sdd-harness/sdd-harness/internal/sources/owa"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

type SourceCmd struct {
	Sync   SourceSyncCmd   `cmd:"" help:"Синхронизировать локальный архив почты (owa) и/или А-Чата (achat)"`
	Search SourceSearchCmd `cmd:"" help:"Поиск по локальному архиву личных источников (owa, achat)"`
	Show   SourceShowCmd   `cmd:"" help:"Показать одну запись из локального архива по ID"`
	Attach SourceAttachCmd `cmd:"" help:"Прикрепить очищенную запись к задаче в control-plane (fail-closed, по умолчанию restricted)"`
}

type SourceSyncCmd struct {
	Target   string `arg:"" optional:"" default:"all" enum:"all,owa,achat" help:"Источник: all, owa или achat"`
	Since    string `default:"7d" help:"Глубина синхронизации (например 24h, 7d, 30d)"`
	Limit    int    `default:"50" help:"Максимум писем OWA на папку"`
	MarkRead bool   `help:"Разрешить открывать чаты А-Чата с непрочитанными сообщениями"`
	StateDir string `help:"Переопределить каталог локального архива"`
	JSON     bool   `help:"Вывести результат в JSON"`
}

type SourceSearchCmd struct {
	Query    string `arg:"" optional:"" help:"Подстрока поиска по теме, тексту, автору или чату"`
	Source   string `default:"all" enum:"all,owa,achat" help:"Фильтр источника: all, owa или achat"`
	Since    string `default:"30d" help:"Глубина поиска (например 7d, 30d, 0 — без ограничения)"`
	Limit    int    `default:"20" help:"Максимум результатов"`
	StateDir string `help:"Переопределить каталог локального архива"`
	JSON     bool   `help:"Вывести результат в JSON"`
}

type SourceShowCmd struct {
	ID       string `arg:"" help:"ID (или уникальный префикс) записи в локальном архиве"`
	StateDir string `help:"Переопределить каталог локального архива"`
	JSON     bool   `help:"Вывести результат в JSON"`
}

type SourceAttachCmd struct {
	ID       string `arg:"" help:"ID записи из локального архива"`
	Task     string `required:"" help:"ID задачи в control-plane"`
	Audience string `default:"restricted" enum:"restricted,team" help:"Видимость сообщения в задаче (по умолчанию restricted)"`
	StateDir string `help:"Переопределить каталог локального архива"`
}

var subjectPrefixRe = regexp.MustCompile(`(?i)^((re|fw|fwd|ответ|пересл)\s*:\s*)+`)

func parseSinceWindow(raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" || raw == "0" || raw == "all" {
		return time.Time{}, nil
	}
	if strings.HasSuffix(raw, "d") {
		n, err := strconv.Atoi(strings.TrimSuffix(raw, "d"))
		if err != nil || n < 0 {
			return time.Time{}, fmt.Errorf("некорректный период --since %q", raw)
		}
		if n == 0 {
			return time.Time{}, nil
		}
		return now.Add(-time.Duration(n) * 24 * time.Hour), nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return time.Time{}, fmt.Errorf("некорректный период --since %q (пример: 24h, 7d)", raw)
	}
	return now.Add(-d), nil
}

type sourceSyncReport struct {
	Target   string   `json:"target"`
	StateDir string   `json:"state_dir"`
	OWASaved int      `json:"owa_saved"`
	AChatSaved int    `json:"achat_saved"`
	Warnings []string `json:"warnings,omitempty"`
}

func (c *SourceSyncCmd) Run(cli *CLI) error {
	now := time.Now().UTC()
	since, err := parseSinceWindow(c.Since, now)
	if err != nil {
		return err
	}
	st, err := localstore.Open(c.StateDir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	report := sourceSyncReport{
		Target:   c.Target,
		StateDir: st.RootDir,
	}

	if c.Target == "all" || c.Target == "owa" {
		owaClient := owa.NewClient(owa.ConfigFromEnv())
		for _, folder := range []string{"inbox", "sentitems"} {
			msgs, rErr := owaClient.Recent(ctx, folder, c.Limit, since)
			if rErr != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("owa (%s): %v", folder, rErr))
				break
			}
			for _, m := range msgs {
				body := m.Preview
				var atts []string
				if detail, dErr := owaClient.Show(ctx, m.ID); dErr == nil {
					if strings.TrimSpace(detail.Body) != "" {
						body = detail.Body
					}
					atts = detail.Attachments
				}
				author := strings.TrimSpace(m.FromName)
				if author == "" {
					author = strings.TrimSpace(m.FromEmail)
				}
				group := strings.TrimSpace(subjectPrefixRe.ReplaceAllString(m.Subject, ""))
				saved, _, uErr := st.Upsert(localstore.Item{
					ID:          localstore.StableID("mail", m.ID),
					Source:      localstore.SourceOWA,
					Group:       group,
					Author:      author,
					Title:       m.Subject,
					Body:        body,
					Ref:         folder,
					Attachments: atts,
					OccurredAt:  m.ReceivedAt,
				})
				if uErr != nil {
					report.Warnings = append(report.Warnings, fmt.Sprintf("owa save %s: %v", m.ID, uErr))
					continue
				}
				if saved {
					report.OWASaved++
				}
			}
		}
	}

	if c.Target == "all" || c.Target == "achat" {
		cfg := achat.ConfigFromEnv()
		cfg.MarkRead = c.MarkRead
		ac := achat.NewClient(cfg)
		res, aErr := ac.Since(ctx, since)
		if aErr != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("achat: %v", aErr))
		} else {
			for _, sk := range res.Skipped {
				report.Warnings = append(report.Warnings, fmt.Sprintf("achat пропустил %q: %d непрочитанных (добавьте --mark-read чтобы прочитать)", sk.Chat, sk.Unread))
			}
			for _, ch := range res.Chats {
				for _, m := range ch.Messages {
					id := localstore.StableID("chat", ch.Chat.Name, strconv.FormatInt(m.Timestamp, 10), m.From)
					saved, _, uErr := st.Upsert(localstore.Item{
						ID:          id,
						Source:      localstore.SourceAChat,
						Group:       ch.Chat.Name,
						Author:      m.From,
						Title:       ch.Chat.Name,
						Body:        m.Body,
						Ref:         ch.Chat.Type,
						ReplyTo:     m.Reply,
						Attachments: m.Files,
						OccurredAt:  time.UnixMilli(m.Timestamp).UTC(),
					})
					if uErr != nil {
						report.Warnings = append(report.Warnings, fmt.Sprintf("achat save: %v", uErr))
						continue
					}
					if saved {
						report.AChatSaved++
					}
				}
			}
		}
	}

	if c.JSON {
		enc := json.NewEncoder(cli.stdout())
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	fmt.Fprintf(cli.stdout(), "Локальный архив (%s): OWA +%d, А-Чат +%d\n", report.StateDir, report.OWASaved, report.AChatSaved)
	for _, w := range report.Warnings {
		fmt.Fprintf(cli.stderr(), "предупреждение: %s\n", w)
	}
	return nil
}

func (c *SourceSearchCmd) Run(cli *CLI) error {
	since, err := parseSinceWindow(c.Since, time.Now().UTC())
	if err != nil {
		return err
	}
	st, err := localstore.Open(c.StateDir)
	if err != nil {
		return err
	}
	srcFilter := ""
	if c.Source != "all" {
		srcFilter = c.Source
	}
	items, err := st.Search(c.Query, srcFilter, since, c.Limit)
	if err != nil {
		return err
	}
	if c.JSON {
		enc := json.NewEncoder(cli.stdout())
		enc.SetIndent("", "  ")
		return enc.Encode(items)
	}
	if len(items) == 0 {
		fmt.Fprintln(cli.stdout(), "Ничего не найдено в локальном архиве.")
		return nil
	}
	for _, it := range items {
		snippet := strings.Join(strings.Fields(it.Body), " ")
		if len(snippet) > 120 {
			snippet = snippet[:120] + "..."
		}
		fmt.Fprintf(cli.stdout(), "[%s] %s  %s  (%s)  %s\n", it.Source, it.ID, it.OccurredAt.Format("2006-01-02 15:04"), it.Author, it.Title)
		if snippet != "" {
			fmt.Fprintf(cli.stdout(), "    %s\n", snippet)
		}
	}
	return nil
}

func (c *SourceShowCmd) Run(cli *CLI) error {
	st, err := localstore.Open(c.StateDir)
	if err != nil {
		return err
	}
	it, err := st.GetByID(c.ID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("запись %q не найдена в локальном архиве", c.ID)
		}
		return err
	}
	if c.JSON {
		enc := json.NewEncoder(cli.stdout())
		enc.SetIndent("", "  ")
		return enc.Encode(it)
	}
	fmt.Fprintf(cli.stdout(), "ID:       %s\nИсточник: %s (%s)\nВремя:    %s\nАвтор:    %s\nТема:     %s\n",
		it.ID, it.Source, it.Ref, it.OccurredAt.Format(time.RFC3339), it.Author, it.Title)
	if len(it.Attachments) > 0 {
		fmt.Fprintf(cli.stdout(), "Вложения: %s\n", strings.Join(it.Attachments, ", "))
	}
	fmt.Fprintf(cli.stdout(), "\n%s\n", it.Body)
	return nil
}

func (c *SourceAttachCmd) Run(cli *CLI) error {
	st, err := localstore.Open(c.StateDir)
	if err != nil {
		return err
	}
	it, err := st.GetByID(c.ID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("запись %q не найдена в локальном архиве", c.ID)
		}
		return err
	}
	sc, err := security.NewScanner()
	if err != nil {
		return fmt.Errorf("init security scanner: %w", err)
	}
	rawMD := fmt.Sprintf("**Источник (%s · %s)** · %s · %s\n\n**%s**\n\n%s",
		it.Source, it.ID, it.OccurredAt.Format("2006-01-02 15:04 UTC"), it.Author, it.Title, it.Body)
	sanitized, findings := sc.SanitizeForIngestion(rawMD)
	if len(findings) > 0 {
		return fmt.Errorf("отправка заблокирована (fail-closed): обнаружены секреты (%d)", len(findings))
	}

	aud := store.AudienceRestricted
	if strings.EqualFold(strings.TrimSpace(c.Audience), "team") {
		aud = store.AudienceTeam
	}
	client := cli.clientForDir(".")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	payload := map[string]any{
		"kind":          store.TaskMessageKindStatusNote,
		"audience":      aud,
		"body_markdown": sanitized,
	}
	endpoint := "/api/v1/tasks/" + url.PathEscape(strings.TrimSpace(c.Task)) + "/messages"
	if _, err := client.DoJSON(ctx, http.MethodPost, endpoint, payload); err != nil {
		return fmt.Errorf("не удалось прикрепить запись к задаче %s: %w", c.Task, err)
	}
	fmt.Fprintf(cli.stdout(), "Запись %s прикреплена к задаче %s (audience=%s)\n", it.ID, c.Task, aud)
	return nil
}
