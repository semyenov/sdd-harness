package openspec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// TasksRegistryFileName is the filename of the machine-readable scenario registry.
	TasksRegistryFileName = "tasks.json"
	// ProgressLogFileName is the filename of the append-only verification progress log.
	ProgressLogFileName = "progress.jsonl"

	ScenarioStatusPending = "pending"
	ScenarioStatusFailing = "failing"
	ScenarioStatusPassing = "passing"
)

// TaskRegistry represents the machine-readable tasks.json for an OpenSpec change.
type TaskRegistry struct {
	ChangeSlug string         `json:"change_slug"`
	SpecSHA256 string         `json:"spec_sha256"`
	Scenarios  []ScenarioTask `json:"scenarios"`
}

// ScenarioTask represents a single OpenSpec scenario tracked in tasks.json.
type ScenarioTask struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	TestCmd        string `json:"test_cmd"`
	Status         string `json:"status"`
	LastVerifiedAt string `json:"last_verified_at,omitempty"`
	EvidenceHash   string `json:"evidence_hash,omitempty"`
}

// ProgressEntry represents a single append-only record in progress.jsonl.
type ProgressEntry struct {
	Timestamp  string `json:"timestamp"`
	Actor      string `json:"actor"`
	SessionID  string `json:"session_id"`
	ScenarioID string `json:"scenario_id"`
	FromStatus string `json:"from_status"`
	ToStatus   string `json:"to_status"`
	Note       string `json:"note,omitempty"`
}

var reSlugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// GenerateTaskRegistryFromSpecs parses `#### Scenario:` headings from `<changeDir>/specs/*/spec.md`,
// builds a deterministic TaskRegistry, writes tasks.json atomically, and returns the registry.
func GenerateTaskRegistryFromSpecs(changeDir string) (*TaskRegistry, error) {
	cleanDir := filepath.Clean(changeDir)
	specsRoot := filepath.Join(cleanDir, "specs")
	entries, err := os.ReadDir(specsRoot)
	if err != nil {
		return nil, fmt.Errorf("read specs directory: %w", err)
	}

	var capabilities []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		specPath := filepath.Join(specsRoot, entry.Name(), "spec.md")
		if info, statErr := os.Stat(specPath); statErr == nil && !info.IsDir() {
			capabilities = append(capabilities, entry.Name())
		}
	}
	sort.Strings(capabilities)

	if len(capabilities) == 0 {
		return nil, fmt.Errorf("no capability spec.md files found in %s", specsRoot)
	}

	hasher := sha256.New()
	scenarios := make([]ScenarioTask, 0)
	seenIDs := make(map[string]int)

	for _, capName := range capabilities {
		specPath := filepath.Join(specsRoot, capName, "spec.md")
		raw, readErr := os.ReadFile(specPath)
		if readErr != nil {
			return nil, fmt.Errorf("read %s: %w", specPath, readErr)
		}

		// Canonical hash over relative spec path and normalized LF content.
		relPath := filepath.ToSlash(filepath.Join("specs", capName, "spec.md"))
		normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
		_, _ = hasher.Write([]byte(relPath))
		_, _ = hasher.Write([]byte{0})
		_, _ = hasher.Write([]byte(normalized))
		_, _ = hasher.Write([]byte{0})

		var fences fenceTracker
		scanContent := strings.TrimPrefix(normalized, "\uFEFF")
		for line := range strings.SplitSeq(scanContent, "\n") {
			trimmed := strings.TrimSpace(line)
			if fences.step(trimmed) {
				continue
			}
			m := reScenario.FindStringSubmatch(trimmed)
			if m == nil {
				continue
			}
			title := strings.TrimSpace(m[1])
			baseID := capName + "/" + slugifyScenarioTitle(title)
			seenIDs[baseID]++
			id := baseID
			if seenIDs[baseID] > 1 {
				id = fmt.Sprintf("%s-%d", baseID, seenIDs[baseID])
			}
			scenarios = append(scenarios, ScenarioTask{
				ID:     id,
				Title:  title,
				Status: ScenarioStatusPending,
			})
		}
	}

	reg := &TaskRegistry{
		ChangeSlug: filepath.Base(cleanDir),
		SpecSHA256: hex.EncodeToString(hasher.Sum(nil)),
		Scenarios:  scenarios,
	}
	if err := writeTaskRegistryAtomic(cleanDir, reg); err != nil {
		return nil, err
	}
	return reg, nil
}

// RecordScenarioVerification atomically updates a scenario's verification status in tasks.json
// and appends a corresponding ProgressEntry line to progress.jsonl.
func RecordScenarioVerification(changeDir, scenarioID string, passed bool, evidenceHash, actor, sessionID string) error {
	cleanDir := filepath.Clean(changeDir)
	tasksPath := filepath.Join(cleanDir, TasksRegistryFileName)

	raw, err := os.ReadFile(tasksPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", TasksRegistryFileName, err)
	}
	var reg TaskRegistry
	if err := json.Unmarshal(raw, &reg); err != nil {
		return fmt.Errorf("parse %s: %w", TasksRegistryFileName, err)
	}

	idx := -1
	for i := range reg.Scenarios {
		if reg.Scenarios[i].ID == scenarioID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("scenario %q not found in %s", scenarioID, TasksRegistryFileName)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	fromStatus := reg.Scenarios[idx].Status
	toStatus := ScenarioStatusFailing
	if passed {
		toStatus = ScenarioStatusPassing
	}

	reg.Scenarios[idx].Status = toStatus
	reg.Scenarios[idx].LastVerifiedAt = now
	reg.Scenarios[idx].EvidenceHash = evidenceHash

	if err := writeTaskRegistryAtomic(cleanDir, &reg); err != nil {
		return err
	}

	entry := ProgressEntry{
		Timestamp:  now,
		Actor:      actor,
		SessionID:  sessionID,
		ScenarioID: scenarioID,
		FromStatus: fromStatus,
		ToStatus:   toStatus,
	}
	return appendProgressEntry(cleanDir, entry)
}

func writeTaskRegistryAtomic(changeDir string, reg *TaskRegistry) error {
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", TasksRegistryFileName, err)
	}
	data = append(data, '\n')

	tmpFile, err := os.CreateTemp(changeDir, ".tasks-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp %s: %w", TasksRegistryFileName, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp %s: %w", TasksRegistryFileName, err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp %s: %w", TasksRegistryFileName, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp %s: %w", TasksRegistryFileName, err)
	}

	destPath := filepath.Join(changeDir, TasksRegistryFileName)
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("rename temp %s: %w", TasksRegistryFileName, err)
	}
	cleanup = false
	return nil
}

func appendProgressEntry(changeDir string, entry ProgressEntry) error {
	line, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal progress entry: %w", err)
	}
	line = append(line, '\n')

	progressPath := filepath.Join(changeDir, ProgressLogFileName)
	f, err := os.OpenFile(progressPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open %s: %w", ProgressLogFileName, err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("append %s: %w", ProgressLogFileName, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", ProgressLogFileName, err)
	}
	return nil
}

func slugifyScenarioTitle(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = reSlugNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "scenario"
	}
	return s
}
