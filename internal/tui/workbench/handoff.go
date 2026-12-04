package workbench

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// SupportedClients перечисляет поддерживаемые локальные интерактивные клиенты в порядке отображения в окне выбора.
var SupportedClients = []string{"codex", "agy", "pigo"}

// CallbackVerification сообщает, подтверждена ли у установленного клиента поддержка коллбэков
// для активных политик harness и доставки контекста.
type CallbackVerification struct {
	Verified bool
	Reason   string
	Missing  []string
}

// ClientStatus описывает доступность и пригодность одного поддерживаемого клиента в окне выбора.
type ClientStatus struct {
	Client      string
	Label       string
	BinaryPath  string
	Installed   bool
	Eligible    bool
	IsDefault   bool
	Reason      string
	Remediation string
}

// PreflightReport фиксирует результаты всех обязательных проверок непосредственно перед передачей управления клиенту.
type PreflightReport struct {
	Origin        TaskOrigin
	SessionOK     bool
	SessionReason string
	ContextFresh  bool
	ContextReason string
	Remediation   string
	Clients       []ClientStatus
}

// PreflightOptions задает настройки поиска исполняемых файлов и политики проверки коллбэков.
type PreflightOptions struct {
	DefaultAgent            string
	RequireContextCallbacks bool
	LookPath                func(string) (string, error)
	CallbackVerifier        func(client, binaryPath, workDir string) CallbackVerification
	BuildCommand            func(ctxclient.AgentLaunchOptions) (*exec.Cmd, error)
}

func clientDisplayName(client string) string {
	switch client {
	case "codex":
		return "Codex"
	case "agy":
		return "Antigravity (agy)"
	case "pigo":
		return "Pi Go (pi-go)"
	default:
		return client
	}
}

func resolveClientBinary(client string, lookPath func(string) (string, error)) (string, error) {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if client == "pigo" {
		if selfPath, err := os.Executable(); err == nil {
			sibling := filepath.Join(filepath.Dir(selfPath), "pi-go")
			if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
				return sibling, nil
			}
		}
		return lookPath("pi-go")
	}
	return lookPath(client)
}

// DefaultCallbackVerifier проверяет задокументированную поддержку runtime-коллбэков хуков.
// Наличие сгенерированных файлов конфигурации само по себе не считается подтверждением поддержки в runtime.
func DefaultCallbackVerifier(client, binaryPath, _ string) CallbackVerification {
	if strings.TrimSpace(binaryPath) == "" {
		return CallbackVerification{
			Verified: false,
			Reason:   "Исполняемый файл клиента не установлен.",
		}
	}
	switch client {
	case "agy":
		// agy подключает SessionStart, PreInvocation (before_turn), PreToolUse, PostToolUse, Stop.
		return CallbackVerification{Verified: true}
	case "codex":
		// codex подключает SessionStart, UserPromptSubmit (before_turn), PreToolUse, PostToolUse, Stop.
		return CallbackVerification{Verified: true}
	case "pigo":
		// pigo сейчас объявляет только before_tool, after_tool и turn_complete;
		// подтвержденные аналоги доставки SessionStart и BeforeTurn отсутствуют.
		return CallbackVerification{
			Verified: false,
			Reason:   "Для pigo/pi-go нет подтвержденных аналогов коллбэков SessionStart и BeforeTurn (определены только хуки инструментов и turn_complete).",
			Missing:  []string{"SessionStart", "BeforeTurn"},
		}
	default:
		return CallbackVerification{
			Verified: false,
			Reason:   fmt.Sprintf("Неподдерживаемый клиент %q.", client),
		}
	}
}

// PreflightLocalClients проверяет идентификацию задачи/worktree/изменения, явную привязку сессии
// (отклоняя автообнаружение без привязки), свежесть контекста, установленные бинарные файлы и
// обязательную проверку коллбэков harness.
func PreflightLocalClients(origin TaskOrigin, opts PreflightOptions) PreflightReport {
	report := PreflightReport{Origin: origin}
	origin.WorkDir = CanonicalPath(origin.WorkDir)
	origin.ChangeName = strings.TrimSpace(origin.ChangeName)
	report.Origin = origin

	// 1. Проверяем канонический worktree и принадлежность каталога изменения.
	if origin.WorkDir == "" {
		report.SessionReason = "Не указан путь к worktree задачи."
		report.Remediation = "Выберите корректный worktree задачи перед запуском локального клиента."
	} else if origin.ChangeName == "" {
		report.SessionReason = "Для этой задачи не выбрано конкретное изменение OpenSpec."
		report.Remediation = "Создайте или выберите изменение OpenSpec и привяжите его через \"Синхронизировать контекст\" или \"Сменить фазу\"."
	} else {
		changeDir := filepath.Join(origin.WorkDir, "openspec", "changes", origin.ChangeName)
		if info, err := os.Stat(changeDir); err != nil || !info.IsDir() {
			report.SessionReason = fmt.Sprintf("Изменение %q не относится к worktree %s.", origin.ChangeName, origin.WorkDir)
			report.Remediation = "Обновите список задач или создайте шаблон изменения OpenSpec в этом worktree."
		} else {
			// 2. Требуем явную привязку сессии в .context/session.json.
			// Догадки автообнаружения по имени ветки или давности никогда не разрешают передачу управления.
			sess, err := ctxclient.LoadSessionBinding(origin.WorkDir)
			switch {
			case err != nil:
				report.SessionReason = "Отсутствует или не читается привязка .context/session.json; автообнаружение не дает права на запуск."
				report.Remediation = "Выполните \"Синхронизировать контекст\" или \"Сменить фазу\" для явной привязки этого worktree и изменения."
			case CanonicalPath(sess.WorktreeRoot) != origin.WorkDir:
				report.SessionReason = fmt.Sprintf("Несовпадение привязки worktree в сессии (привязан %q, выбран %q).", sess.WorktreeRoot, origin.WorkDir)
				report.Remediation = "Выполните \"Синхронизировать контекст\" в выбранном worktree, чтобы исправить привязку сессии."
			case strings.TrimSpace(sess.SpecSlug) == "":
				report.SessionReason = "В сессии нет явной привязки изменения (spec_slug пуст); автоподстановка заблокирована."
				report.Remediation = fmt.Sprintf("Выполните \"Синхронизировать контекст\" или \"Сменить фазу\" для явной привязки %q.", origin.ChangeName)
			case strings.TrimSpace(sess.SpecSlug) != origin.ChangeName:
				report.SessionReason = fmt.Sprintf("Сессия привязана к %q, а не к выбранному изменению %q.", sess.SpecSlug, origin.ChangeName)
				report.Remediation = fmt.Sprintf("Синхронизируйте или переключите привязку сессии на %q перед запуском локального клиента.", origin.ChangeName)
			default:
				report.SessionOK = true
			}

			// 3. Проверяем актуальность материализованного контекста (.context/brief.md существует и без дрейфа).
			briefExists, drifted := worktreeBriefDrifted(origin.WorkDir, sess)
			switch {
			case !briefExists:
				report.ContextReason = "Отсутствует материализованный контекст (.context/brief.md)."
				if report.Remediation == "" {
					report.Remediation = "Выполните \"Синхронизировать контекст\" для создания .context/brief.md перед запуском."
				}
			case drifted:
				report.ContextReason = "В контексте worktree обнаружен дрейф спецификации."
				if report.Remediation == "" {
					report.Remediation = "Выполните \"Синхронизировать контекст\" для обновления устаревшего контекста спецификации."
				}
			default:
				report.ContextFresh = true
			}
		}
	}

	verifier := opts.CallbackVerifier
	if verifier == nil {
		verifier = DefaultCallbackVerifier
	}

	// 4. Оцениваем каждый поддерживаемый клиент независимо.
	for _, client := range SupportedClients {
		st := ClientStatus{
			Client:    client,
			Label:     clientDisplayName(client),
			IsDefault: client == opts.DefaultAgent,
		}
		binPath, err := resolveClientBinary(client, opts.LookPath)
		if err != nil || strings.TrimSpace(binPath) == "" {
			st.Installed = false
			st.Eligible = false
			st.Reason = fmt.Sprintf("Исполняемый файл для %s не найден в PATH.", st.Label)
			st.Remediation = fmt.Sprintf("Установите %s или выберите другой доступный клиент.", st.Label)
			report.Clients = append(report.Clients, st)
			continue
		}
		st.Installed = true
		st.BinaryPath = binPath

		if opts.RequireContextCallbacks {
			cb := verifier(client, binPath, origin.WorkDir)
			if !cb.Verified {
				st.Eligible = false
				st.Reason = cb.Reason
				if st.Reason == "" {
					st.Reason = "Обязательные коллбэки harness не подтверждены для этого клиента."
				}
				st.Remediation = "Используйте клиент с подтвержденной поддержкой хуков SessionStart и BeforeTurn или проверьте интеграцию хуков."
				report.Clients = append(report.Clients, st)
				continue
			}
		}

		if !report.SessionOK {
			st.Eligible = false
			st.Reason = report.SessionReason
			st.Remediation = report.Remediation
		} else if !report.ContextFresh {
			st.Eligible = false
			st.Reason = report.ContextReason
			st.Remediation = report.Remediation
		} else {
			st.Eligible = true
			st.Reason = "Готов (явная привязка, свежий контекст, проверенные хуки)"
		}
		report.Clients = append(report.Clients, st)
	}
	return report
}

// PrepareClientLaunch повторно выполняет предстартовую проверку перед передачей процесса, подготавливает
// хуки worktree, MCP и harnessd через операции ctxclient и возвращает дочернюю команду,
// ограниченную origin.WorkDir без передачи промптов или секретов в аргументах.
func PrepareClientLaunch(origin TaskOrigin, client string, preflightOpts PreflightOptions, launchOpts ctxclient.AgentLaunchOptions) (*exec.Cmd, error) {
	report := PreflightLocalClients(origin, preflightOpts)
	if !report.SessionOK {
		return nil, errors.New(report.SessionReason)
	}
	if !report.ContextFresh {
		return nil, errors.New(report.ContextReason)
	}
	var chosen *ClientStatus
	for i := range report.Clients {
		if report.Clients[i].Client == client {
			chosen = &report.Clients[i]
			break
		}
	}
	if chosen == nil {
		return nil, fmt.Errorf("неподдерживаемый локальный клиент %q", client)
	}
	if !chosen.Eligible {
		return nil, errors.New(chosen.Reason)
	}

	launchOpts.Agent = client
	launchOpts.WorkDir = report.Origin.WorkDir
	builder := preflightOpts.BuildCommand
	if builder == nil {
		builder = ctxclient.BuildAgentCommand
	}
	cmd, err := builder(launchOpts)
	if err != nil {
		return nil, fmt.Errorf("подготовка хуков/harness для %s: %w", client, err)
	}
	if cmd == nil {
		return nil, fmt.Errorf("подготовка команды %s: получена пустая команда", client)
	}
	// Явно фиксируем найденный исполняемый файл и корень worktree без добавления аргументов промпта.
	if chosen.BinaryPath != "" && (cmd.Path == client || filepath.Base(cmd.Path) == client || (client == "pigo" && filepath.Base(cmd.Path) == "pi-go")) {
		cmd.Path = chosen.BinaryPath
		if len(cmd.Args) > 0 {
			cmd.Args[0] = chosen.BinaryPath
		}
	}
	cmd.Dir = report.Origin.WorkDir
	return cmd, nil
}
