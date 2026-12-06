package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
	"github.com/sdd-harness/sdd-harness/internal/store"
	"github.com/sdd-harness/sdd-harness/internal/tui/inlinehelper"
	"github.com/sdd-harness/sdd-harness/internal/tui/workbench"
)

type GoCmd struct {
	AgentArg string `arg:"" optional:"" help:"Агент для запуска: agy, codex или pigo (по умолчанию из настроек)"`
	Agent    string `help:"Переопределить агента через флаг (agy, codex, pigo)"`
	Dir      string `default:"." help:"Каталог worktree для запуска агента"`
	Sock     string `env:"SDD_HARNESS_SOCK" default:"/tmp/sdd-harnessd.sock" help:"Путь к Unix-сокету harnessd"`
	HarnessD string `help:"Путь к бинарному файлу harnessd (определяется автоматически рядом с ctx)"`
	HookBin  string `help:"Путь к бинарному файлу harness-hook (определяется автоматически рядом с ctx)"`
	NoAutoD  bool   `help:"Не запускать harnessd автоматически, если сокет отсутствует"`
}

func (c *GoCmd) Run(cli *CLI) error {
	agent := strings.TrimSpace(c.Agent)
	if agent == "" {
		agent = strings.TrimSpace(c.AgentArg)
	}
	chat := ChatCmd{
		Agent:    agent,
		Dir:      c.Dir,
		Sock:     c.Sock,
		HarnessD: c.HarnessD,
		HookBin:  c.HookBin,
		NoAutoD:  c.NoAutoD,
	}
	return chat.Run(cli)
}

type DoneCmd struct {
	Change    string   `arg:"" optional:"" help:"Имя изменения OpenSpec (по умолчанию определяется автоматически)"`
	Dir       string   `default:"." help:"Каталог worktree"`
	Commit    string   `help:"Зафиксировать проверенные изменения в ветке фичи с указанным сообщением коммита"`
	Paths     []string `name:"path" sep:"none" help:"Точные относительные пути внутри worktree для коммита (повторяемый флаг)"`
	Merge     bool     `short:"m" help:"Слить ветку в main, синхронизировать контекст и удалить worktree"`
	NoCleanup bool     `name:"no-cleanup" help:"Не удалять связанный worktree и ветку после --merge"`
	NoSync    bool     `name:"no-sync" help:"Не запускать синхронизацию control-plane"`
	JSON      bool     `name:"json" help:"Вывести результат в формате JSON"`
}

func (c *DoneCmd) Run(cli *CLI) error {
	change, err := ctxclient.ResolveActiveChangeName(c.Dir, c.Change)
	if err != nil {
		return err
	}
	finish := AgentFinishCmd{
		Change:  change,
		Dir:     c.Dir,
		Commit:  c.Commit,
		Paths:   c.Paths,
		Merge:   c.Merge,
		Cleanup: c.Merge && !c.NoCleanup,
		NoSync:  c.NoSync,
		JSON:    c.JSON,
	}
	return finish.Run(cli)
}

type ApproveCmd struct {
	Target string `arg:"" optional:"" help:"ID (или префикс ID) предложения либо slug спецификации; без аргумента показать список"`
	Yes    bool   `short:"y" help:"Подтвердить без интерактивного вопроса [y/N]"`
	JSON   bool   `name:"json" help:"Вывести ответ в формате JSON"`
}

func (c *ApproveCmd) Run(cli *CLI) error {
	ctx := context.Background()
	cl := cli.client()

	proposals, propErr := cl.ListProposals(ctx, contracts.ProposalPending)
	specs, specErr := cl.ListSpecs(ctx)
	if propErr != nil && specErr != nil {
		return propErr
	}
	var draftSpecs []store.SpecRecord
	for _, sp := range specs {
		if sp.Status != contracts.SpecApproved {
			draftSpecs = append(draftSpecs, sp)
		}
	}

	target := strings.TrimSpace(c.Target)
	isTTY := cli.isInteractiveTTY()
	if target == "" {
		if c.JSON {
			raw, err := json.MarshalIndent(map[string]any{
				"pending_proposals": proposals,
				"draft_specs":       draftSpecs,
			}, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		if len(proposals) == 0 && len(draftSpecs) == 0 {
			fmt.Fprintln(cli.stdout(), "Ожидающих утверждения предложений и спецификаций нет.")
			return nil
		}
		if isTTY {
			picked, cancelled, err := selectApprovalTargetHuh(cli, proposals, draftSpecs)
			if err != nil {
				return err
			}
			if cancelled || strings.TrimSpace(picked) == "" {
				fmt.Fprintln(cli.stdout(), "Отменено.")
				return nil
			}
			target = picked
		} else {
			if len(proposals) > 0 {
				fmt.Fprintf(cli.stdout(), "Ожидающие предложения (%d):\n", len(proposals))
				for _, p := range proposals {
					fmt.Fprintf(cli.stdout(), "  - %s [%s, sha=%s] %s\n", shortID(p.ID), p.Kind, shortHex(p.BlobSHA256), p.Title)
				}
			}
			if len(draftSpecs) > 0 {
				fmt.Fprintf(cli.stdout(), "Черновики спецификаций (%d):\n", len(draftSpecs))
				for _, sp := range draftSpecs {
					fmt.Fprintf(cli.stdout(), "  - %s [%s, rev=%d, sha=%s] %s\n", sp.Slug, sp.Status, sp.Revision, shortHex(sp.CurrentSHA256), sp.Title)
				}
			}
			fmt.Fprintln(cli.stdout(), "Утвердить: ctx approve <id-или-slug> | Отклонить: ctx reject <id> [причина]")
			return nil
		}
	}

	// Сначала пробуем найти среди ожидающих предложений по точному ID или уникальному префиксу.
	prop, matchedProp, err := matchPendingProposal(proposals, target)
	if err != nil {
		return err
	}
	if matchedProp {
		fmt.Fprintf(cli.stdout(), "Предложение: %s (%s)\n", prop.Title, prop.ID)
		fmt.Fprintf(cli.stdout(), "Тип: %s | SHA-256: %s\n", prop.Kind, shortHex(prop.BlobSHA256))
		printPreviewBody(cli, prop.BodyText, isTTY)
		if !c.Yes {
			ok, err := confirmInteractiveOrText(cli, "Утвердить это предложение?", "Утвердить", "Отмена", isTTY)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintln(cli.stdout(), "Отменено.")
				return nil
			}
		}
		approved, err := cl.ApproveProposal(ctx, prop.ID, prop.BlobSHA256)
		if err != nil {
			return err
		}
		if c.JSON {
			raw, err := json.MarshalIndent(approved, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintln(cli.stdout(), string(raw))
			return nil
		}
		fmt.Fprintf(cli.stdout(), "Утверждено предложение %s (%s).\n", shortID(approved.ID), approved.Title)
		return nil
	}

	// Иначе ищем среди неутвержденных спецификаций по slug.
	for _, sp := range draftSpecs {
		if sp.Slug == target {
			fullSpec, err := cl.GetSpec(ctx, sp.Slug)
			if err != nil {
				return err
			}
			fmt.Fprintf(cli.stdout(), "Спецификация: %s (%s)\n", fullSpec.Title, fullSpec.Slug)
			fmt.Fprintf(cli.stdout(), "Ревизия: %d | SHA-256: %s\n", fullSpec.Revision, shortHex(fullSpec.CurrentSHA256))
			printPreviewBody(cli, fullSpec.BodyText, isTTY)
			if !c.Yes {
				ok, err := confirmInteractiveOrText(cli, "Утвердить эту спецификацию?", "Утвердить", "Отмена", isTTY)
				if err != nil {
					return err
				}
				if !ok {
					fmt.Fprintln(cli.stdout(), "Отменено.")
					return nil
				}
			}
			approved, err := cl.ApproveSpec(ctx, fullSpec.Slug, fullSpec.CurrentSHA256, fullSpec.Revision)
			if err != nil {
				return err
			}
			if c.JSON {
				raw, err := json.MarshalIndent(approved, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(cli.stdout(), string(raw))
				return nil
			}
			fmt.Fprintf(cli.stdout(), "Утверждена спецификация %s (rev=%d).\n", approved.Slug, approved.Revision)
			return nil
		}
	}

	return fmt.Errorf("ожидающее предложение или черновик спецификации %q не найдены; выполните `ctx approve` для просмотра списка", target)
}

type RejectCmd struct {
	ID     string `arg:"" help:"ID (или уникальный префикс ID) ожидающего предложения"`
	Reason string `arg:"" optional:"" help:"Причина отклонения"`
	Yes    bool   `short:"y" help:"Отклонить без интерактивного вопроса [y/N]"`
	JSON   bool   `name:"json" help:"Вывести ответ в формате JSON"`
}

func (c *RejectCmd) Run(cli *CLI) error {
	ctx := context.Background()
	cl := cli.client()
	proposals, err := cl.ListProposals(ctx, contracts.ProposalPending)
	if err != nil {
		return err
	}
	prop, ok, err := matchPendingProposal(proposals, strings.TrimSpace(c.ID))
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("ожидающее предложение %q не найдено; выполните `ctx approve` для просмотра списка", c.ID)
	}
	fmt.Fprintf(cli.stdout(), "Предложение: %s (%s) | SHA-256: %s\n", prop.Title, prop.ID, shortHex(prop.BlobSHA256))
	if !c.Yes {
		confirmed, err := confirmInteractiveOrText(cli, "Отклонить это предложение?", "Отклонить", "Отмена", cli.isInteractiveTTY())
		if err != nil {
			return err
		}
		if !confirmed {
			fmt.Fprintln(cli.stdout(), "Отменено.")
			return nil
		}
	}
	rejected, err := cl.RejectProposal(ctx, prop.ID, prop.BlobSHA256, c.Reason)
	if err != nil {
		return err
	}
	if c.JSON {
		raw, err := json.MarshalIndent(rejected, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cli.stdout(), string(raw))
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Отклонено предложение %s (%s).\n", shortID(rejected.ID), rejected.Title)
	return nil
}

type WebCmd struct {
	PrintOnly bool `name:"print" short:"p" help:"Только вывести URL веб-портала без открытия браузера"`
}

func (c *WebCmd) Run(cli *CLI) error {
	portalURL := strings.TrimRight(cli.effectiveURL(), "/") + "/"
	fmt.Fprintf(cli.stdout(), "Web Portal: %s\n", portalURL)
	if c.PrintOnly {
		return nil
	}
	inFile := cli.in
	if inFile == nil {
		inFile = os.Stdin
	}
	if !workbench.IsTerminal(inFile) {
		return nil
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", portalURL)
	case "linux":
		cmd = exec.Command("xdg-open", portalURL)
	default:
		return nil
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(cli.stderr(), "Не удалось открыть браузер автоматически: %v\n", err)
	}
	return nil
}

type UnlockCmd struct {
	Reason   string `arg:"" optional:"" help:"Необязательная причина снятия блокировки аудита"`
	Session  string `help:"Опциональный ID сессии (по умолчанию все заблокированные сессии)"`
	Operator string `default:"dev" env:"SDD_ACTOR_ID" help:"Идентификатор оператора"`
	StateDir string `default:"/tmp" env:"SDD_HARNESS_STATE_DIR" help:"Каталог состояния harnessd, содержащий audit_spool/"`
	Yes      bool   `short:"y" help:"Снять блокировку без интерактивного подтверждения"`
}

func (c *UnlockCmd) Run(cli *CLI) error {
	spool, err := harness.OpenAuditSpool(c.StateDir, "")
	if err != nil {
		return err
	}
	markers, err := spool.UnresolvedMarkers()
	if err != nil {
		return err
	}
	if len(markers) == 0 {
		fmt.Fprintln(cli.stdout(), "Блокировок аудита нет (неразрешенных маркеров: 0).")
		return nil
	}
	fmt.Fprintf(cli.stdout(), "Найдено неразрешенных маркеров аудита: %d\n", len(markers))
	for _, m := range markers {
		fmt.Fprintf(cli.stdout(), "  - %s | agent=%s | tool=%s | phase=%s | session=%s\n",
			shortID(m.ActionID), m.AgentKind, m.ToolName, m.Phase, shortID(m.SessionID))
	}

	reason := strings.TrimSpace(c.Reason)
	if reason == "" {
		if note := spool.LoadUnlockNote(); note != nil {
			reason = note.Explanation
			fmt.Fprintf(cli.stdout(), "Пояснение агента: %s\n", reason)
		} else {
			reason = harness.BuildDefaultUnlockReason(markers)
			fmt.Fprintf(cli.stdout(), "Пояснение: %s\n", reason)
		}
	}

	if !c.Yes {
		if cli.isInteractiveTTY() {
			var confirmed bool
			form := huh.NewForm(
				huh.NewGroup(
					huh.NewInput().
						Title("Пояснение для журнала аудита (можно оставить как есть)").
						Value(&reason),
					huh.NewConfirm().
						Title(fmt.Sprintf("Снять блокировку аудита (%d)?", len(markers))).
						Affirmative("Разблокировать").
						Negative("Отмена").
						Value(&confirmed),
				),
			).WithInput(cli.stdin()).WithOutput(cli.stdout())
			if err := form.Run(); err != nil {
				if errors.Is(err, huh.ErrUserAborted) {
					fmt.Fprintln(cli.stdout(), "Отменено.")
					return nil
				}
				return err
			}
			if !confirmed {
				fmt.Fprintln(cli.stdout(), "Отменено.")
				return nil
			}
		} else {
			ok, err := confirmAction(cli.stdin(), cli.stdout(), fmt.Sprintf("Снять блокировку аудита (%d)? [y/N]: ", len(markers)))
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintln(cli.stdout(), "Отменено.")
				return nil
			}
		}
	}
	if strings.TrimSpace(reason) == "" {
		reason = harness.BuildDefaultUnlockReason(markers)
	}
	if err := spool.ReconcileAuditGap(c.Session, c.Operator, reason); err != nil {
		return err
	}
	fmt.Fprintln(cli.stdout(), "Блокировка аудита снята.")
	return nil
}

func (cli *CLI) stdin() io.Reader {
	if cli.in != nil {
		return cli.in
	}
	return os.Stdin
}

func (cli *CLI) isInteractiveTTY() bool {
	inFile := cli.in
	if inFile == nil {
		inFile = os.Stdin
	}
	outFile, ok := cli.stdout().(*os.File)
	if !ok || outFile == nil {
		return false
	}
	return workbench.IsTerminal(inFile) && workbench.IsTerminal(outFile)
}

func selectApprovalTargetHuh(cli *CLI, proposals []store.ProposalRecord, specs []store.SpecRecord) (string, bool, error) {
	opts := make([]huh.Option[string], 0, len(proposals)+len(specs))
	for _, p := range proposals {
		label := fmt.Sprintf("%s [%s, sha=%s] %s", shortID(p.ID), p.Kind, shortHex(p.BlobSHA256), p.Title)
		opts = append(opts, huh.NewOption(label, p.ID))
	}
	for _, sp := range specs {
		label := fmt.Sprintf("%s [spec/%s, rev=%d, sha=%s] %s", sp.Slug, sp.Status, sp.Revision, shortHex(sp.CurrentSHA256), sp.Title)
		opts = append(opts, huh.NewOption(label, sp.Slug))
	}
	var selected string
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Выберите предложение или спецификацию для утверждения").
				Options(opts...).
				Value(&selected),
		),
	).WithInput(cli.stdin()).WithOutput(cli.stdout())
	if err := form.Run(); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return "", true, nil
		}
		return "", false, err
	}
	return selected, false, nil
}

func printPreviewBody(cli *CLI, body string, isTTY bool) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return
	}
	if isTTY {
		hasDark := true
		if outFile, ok := cli.stdout().(*os.File); ok && outFile != nil {
			inFile := cli.in
			if inFile == nil {
				inFile = os.Stdin
			}
			hasDark = lipgloss.HasDarkBackground(inFile, outFile)
		}
		rendered := inlinehelper.RenderMarkdown(truncateRunes(trimmed, 1500), 84, hasDark)
		_, _ = lipgloss.Fprintln(cli.stdout(), rendered)
		return
	}
	if preview := truncateRunes(trimmed, 500); preview != "" {
		fmt.Fprintf(cli.stdout(), "---\n%s\n---\n", preview)
	}
}

func confirmInteractiveOrText(cli *CLI, title, affirmative, negative string, isTTY bool) (bool, error) {
	if isTTY {
		var ok bool
		form := huh.NewForm(
			huh.NewGroup(
				huh.NewConfirm().
					Title(title).
					Affirmative(affirmative).
					Negative(negative).
					Value(&ok),
			),
		).WithInput(cli.stdin()).WithOutput(cli.stdout())
		if err := form.Run(); err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				return false, nil
			}
			return false, err
		}
		return ok, nil
	}
	return confirmAction(cli.stdin(), cli.stdout(), title+" [y/N]: ")
}

func matchPendingProposal(proposals []store.ProposalRecord, target string) (store.ProposalRecord, bool, error) {
	lower := strings.ToLower(strings.TrimSpace(target))
	var matches []store.ProposalRecord
	for _, p := range proposals {
		if strings.EqualFold(p.ID, lower) {
			return p, true, nil
		}
		if strings.HasPrefix(strings.ToLower(p.ID), lower) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 1 {
		return matches[0], true, nil
	}
	if len(matches) > 1 {
		ids := make([]string, 0, len(matches))
		for _, m := range matches {
			ids = append(ids, shortID(m.ID))
		}
		return store.ProposalRecord{}, false, fmt.Errorf("префикс %q неоднозначен (%s); укажите больше символов ID", target, strings.Join(ids, ", "))
	}
	return store.ProposalRecord{}, false, nil
}

func confirmAction(in io.Reader, out io.Writer, prompt string) (bool, error) {
	fmt.Fprint(out, prompt)
	reader := bufio.NewReader(in)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return false, err
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes" || ans == "д" || ans == "да", nil
}

func printCompactSearchHits(w io.Writer, hits []store.SearchHit) {
	if len(hits) == 0 {
		fmt.Fprintln(w, "Совпадений не найдено.")
		return
	}
	fmt.Fprintf(w, "Результаты поиска (%d):\n", len(hits))
	for i, h := range hits {
		snippet := truncateRunes(strings.TrimSpace(strings.ReplaceAll(h.Snippet, "\n", " ")), 140)
		fmt.Fprintf(w, "  %d. [%s] %s (%s)\n", i+1, h.Zone, h.Title, h.VikingURI)
		if snippet != "" {
			fmt.Fprintf(w, "     %s\n", snippet)
		}
	}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 3 {
		return string(r[:max])
	}
	return string(r[:max-3]) + "..."
}
