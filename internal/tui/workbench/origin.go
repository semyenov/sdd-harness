package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
	"github.com/sdd-harness/sdd-harness/internal/harness"
)

// TaskOrigin -- неизменяемый снимок идентификации задачи, фиксируемый перед запуском эффекта.
// Асинхронные результаты привязываются строго к этому исходному контексту, а не к текущему фокусу UI.
type TaskOrigin struct {
	TaskID     string
	RepoPath   string
	RepoName   string
	RepoRole   string
	WorkDir    string
	ChangeName string
	Branch     string
}

// OriginFromItem формирует неизменяемый TaskOrigin из обнаруженной задачи рабочего пространства.
func OriginFromItem(item ctxclient.WorkspaceTaskItem) TaskOrigin {
	return TaskOrigin{
		TaskID:     item.ID,
		RepoPath:   CanonicalPath(item.RepoPath),
		RepoName:   item.RepoName,
		RepoRole:   item.RepoRole,
		WorkDir:    CanonicalPath(item.WorkDir),
		ChangeName: strings.TrimSpace(item.ChangeName),
		Branch:     strings.TrimSpace(item.Branch),
	}
}

// CanonicalPath раскрывает символические ссылки и по возможности возвращает чистый абсолютный путь.
func CanonicalPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

// InsidePath сообщает, совпадает ли target с root или находится внутри него.
func InsidePath(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// PipelineStage представляет 6-этапный жизненный цикл SDD на карточке задачи.
type PipelineStage string

const (
	PipelineSpec      PipelineStage = "Spec"
	PipelineApprove   PipelineStage = "Approve"
	PipelineImplement PipelineStage = "Implement"
	PipelineVerify    PipelineStage = "Verify"
	PipelineReview    PipelineStage = "Review"
	PipelineArchive   PipelineStage = "Archive"
)

// PipelineOrder перечисляет все этапы жизненного цикла в порядке прохождения.
var PipelineOrder = []PipelineStage{
	PipelineSpec,
	PipelineApprove,
	PipelineImplement,
	PipelineVerify,
	PipelineReview,
	PipelineArchive,
}

func pipelineStageLabel(stage PipelineStage) string {
	switch stage {
	case PipelineSpec:
		return "Спецификация"
	case PipelineApprove:
		return "Утверждение"
	case PipelineImplement:
		return "Реализация"
	case PipelineVerify:
		return "Проверка"
	case PipelineReview:
		return "Ревью"
	case PipelineArchive:
		return "Архив"
	default:
		return string(stage)
	}
}

// TaskSnapshot хранит локальное состояние файловой системы, git и сессии для одного TaskOrigin.
type TaskSnapshot struct {
	Change      *ctxclient.OpenSpecChangeInfo
	Files       []ctxclient.GitFileStatus
	Plan        *contracts.ChecksPlan
	Session     *harness.SessionBinding
	Head        string
	Branch      string
	Fingerprint string
	Drifted     bool
	Err         error
}

// CheckRun фиксирует выполнение проверок, привязанное к неизменяемому TaskOrigin и отпечатку снимка.
type CheckRun struct {
	Origin      TaskOrigin
	Generation  uint64
	Fingerprint string
	Full        bool
	Running     bool
	Passed      bool
	Results     []contracts.CheckResult
	Err         error
}

// ComputePipelineStage отображает состояние задачи на 6-этапный конвейер SDD.
func ComputePipelineStage(item ctxclient.WorkspaceTaskItem, snap TaskSnapshot, checks *CheckRun, archived bool) PipelineStage {
	if archived {
		return PipelineArchive
	}
	phase := item.Phase
	if snap.Session != nil && snap.Session.Phase != "" {
		phase = snap.Session.Phase
	}
	switch phase {
	case contracts.PhaseReview:
		if checks != nil && !checks.Running && checks.Full && checks.Passed && checks.Fingerprint == snap.Fingerprint {
			return PipelineArchive
		}
		return PipelineReview
	case contracts.PhaseImplement:
		if checks != nil && !checks.Running && checks.Full && checks.Passed && checks.Fingerprint == snap.Fingerprint {
			if len(snap.Files) == 0 && (snap.Change == nil || (snap.Change.TotalTasks > 0 && snap.Change.DoneTasks == snap.Change.TotalTasks)) {
				return PipelineReview
			}
			return PipelineVerify
		}
		if snap.Change != nil && snap.Change.TotalTasks > 0 && snap.Change.DoneTasks == snap.Change.TotalTasks {
			return PipelineVerify
		}
		return PipelineImplement
	default:
		if snap.Change != nil && len(snap.Change.Issues) == 0 && !ctxclient.IsScaffoldPlaceholder(snap.Change) {
			if snap.Session != nil && snap.Session.SpecApproved {
				return PipelineImplement
			}
			return PipelineApprove
		}
		return PipelineSpec
	}
}

func computeFingerprint(head string, files []ctxclient.GitFileStatus) string {
	h := sha256.New()
	_, _ = h.Write([]byte(head))
	for _, f := range files {
		_, _ = h.Write([]byte("\n"))
		_, _ = h.Write([]byte(f.Code))
		_, _ = h.Write([]byte("\t"))
		_, _ = h.Write([]byte(f.Path))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func worktreeBriefDrifted(workDir string, session *harness.SessionBinding) (exists bool, drifted bool) {
	if session != nil && session.SpecDrifted {
		drifted = true
	}
	raw, err := os.ReadFile(filepath.Join(workDir, ".context", "brief.md"))
	if err != nil {
		return false, drifted
	}
	exists = true
	if strings.Contains(string(raw), "SPEC DRIFT DETECTED") {
		drifted = true
	}
	return exists, drifted
}
