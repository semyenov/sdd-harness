package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const (
	ManifestFormatVersion = 1
	ManifestSuffix        = ".manifest.json"
	DumpSuffix            = ".dump"
)

// Manifest описывает метаданные одного снимка PostgreSQL.
type Manifest struct {
	FormatVersion int       `json:"format_version"`
	BackupID      string    `json:"backup_id"`
	CreatedAt     time.Time `json:"created_at"`
	Database      string    `json:"database"`
	SchemaVersion int64     `json:"schema_version"`
	DumpFile      string    `json:"dump_file"`
	SizeBytes     int64     `json:"size_bytes"`
	SHA256        string    `json:"sha256"`
	PGDumpVersion string    `json:"pg_dump_version,omitempty"`
}

// BackupEntry представляет запись в списке бэкапов каталога.
type BackupEntry struct {
	ManifestPath string    `json:"manifest_path"`
	DumpPath     string    `json:"dump_path"`
	Manifest     *Manifest `json:"manifest,omitempty"`
	Valid        bool      `json:"valid"`
	Error        string    `json:"error,omitempty"`
}

// VerifyResult содержит результат fail-closed верификации бэкапа.
type VerifyResult struct {
	OK                 bool      `json:"ok"`
	ManifestPath       string    `json:"manifest_path"`
	DumpPath           string    `json:"dump_path"`
	BackupID           string    `json:"backup_id"`
	Database           string    `json:"database"`
	SchemaVersion      int64     `json:"schema_version"`
	ExpectedSHA256     string    `json:"expected_sha256"`
	ActualSHA256       string    `json:"actual_sha256"`
	SizeBytes          int64     `json:"size_bytes"`
	ArchiveListChecked bool      `json:"archive_list_checked"`
	CreatedAt          time.Time `json:"created_at"`
}

// RestorePlan описывает план восстановления (в том числе для --dry-run).
type RestorePlan struct {
	ManifestPath         string `json:"manifest_path"`
	DumpPath             string `json:"dump_path"`
	BackupID             string `json:"backup_id"`
	TargetDatabase       string `json:"target_database"`
	TargetHost           string `json:"target_host"`
	BackupSchemaVersion  int64  `json:"backup_schema_version"`
	CurrentSchemaVersion int64  `json:"current_schema_version,omitempty"`
	DryRun               bool   `json:"dry_run"`
	Restored             bool   `json:"restored"`
}

// PrunePolicy задает правила ротации резервных копий.
type PrunePolicy struct {
	KeepLast      int
	RetentionDays int
	DryRun        bool
	Now           func() time.Time
}

// PruneResult описывает результат ротации.
type PruneResult struct {
	DryRun  bool     `json:"dry_run"`
	Kept    []string `json:"kept"`
	Deleted []string `json:"deleted"`
}

// Runner абстрагирует запуск нативных бинарников pg_dump/pg_restore без shell.
type Runner interface {
	Run(ctx context.Context, name string, args []string, env []string) (stdout, stderr string, err error)
}

// OSRunner запускает процессы через os/exec.CommandContext с явным срезом аргументов.
type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, name string, args []string, env []string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err := cmd.Run()
	return stdoutBuf.String(), stderrBuf.String(), err
}

// CreateOptions настраивает создание резервной копии.
type CreateOptions struct {
	DSN             string
	Dir             string
	SchemaVersion   int64
	SchemaVersionFn func(ctx context.Context) (int64, error)
	PGDumpBin       string
	Runner          Runner
	Now             func() time.Time
}

// VerifyOptions настраивает проверку резервной копии.
type VerifyOptions struct {
	PGRestoreBin    string
	SkipArchiveList bool
	Runner          Runner
}

// RestoreOptions настраивает восстановление резервной копии.
type RestoreOptions struct {
	DSN             string
	Yes             bool
	DryRun          bool
	PGRestoreBin    string
	SkipArchiveList bool
	SchemaVersionFn func(ctx context.Context) (int64, error)
	Runner          Runner
}

func defaultRunner(r Runner) Runner {
	if r != nil {
		return r
	}
	return OSRunner{}
}

func defaultNow(fn func() time.Time) time.Time {
	if fn != nil {
		return fn().UTC()
	}
	return time.Now().UTC()
}

// Create выполняет pg_dump в custom format и атомарно сохраняет .dump и .manifest.json.
func Create(ctx context.Context, opts CreateOptions) (*Manifest, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	params, err := ParseDSN(opts.DSN)
	if err != nil {
		return nil, "", err
	}
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return nil, "", errors.New("backup directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, "", fmt.Errorf("create backup directory: %w", err)
	}

	runner := defaultRunner(opts.Runner)
	pgDumpBin := strings.TrimSpace(opts.PGDumpBin)
	if pgDumpBin == "" {
		pgDumpBin = "pg_dump"
	}

	schemaVer := opts.SchemaVersion
	if schemaVer == 0 && opts.SchemaVersionFn != nil {
		if v, vErr := opts.SchemaVersionFn(ctx); vErr == nil {
			schemaVer = v
		}
	}
	if schemaVer == 0 && opts.SchemaVersionFn == nil {
		if v, vErr := querySchemaVersionFromDSN(ctx, opts.DSN); vErr == nil {
			schemaVer = v
		}
	}

	now := defaultNow(opts.Now)
	backupID := fmt.Sprintf("ctx-pg-%s-v%d", now.Format("20060102T150405Z"), schemaVer)
	dumpName := backupID + DumpSuffix
	manifestName := backupID + ManifestSuffix
	dumpPath := filepath.Join(dir, dumpName)
	manifestPath := filepath.Join(dir, manifestName)
	tmpDumpPath := dumpPath + ".tmp"
	tmpManifestPath := manifestPath + ".tmp"

	cleanupTmp := func() {
		_ = os.Remove(tmpDumpPath)
		_ = os.Remove(tmpManifestPath)
	}

	// Создаем временный файл с правами 0600 заранее, чтобы pg_dump писал в защищенный файл.
	f, err := os.OpenFile(tmpDumpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("create temp dump file: %w", err)
	}
	_ = f.Close()

	env := params.SafeEnv(nil)
	pgDumpVersion := ""
	if verOut, _, verErr := runner.Run(ctx, pgDumpBin, []string{"--version"}, env); verErr == nil {
		pgDumpVersion = strings.TrimSpace(verOut)
	}

	args := []string{
		"--format=custom",
		"--no-owner",
		"--no-acl",
		"--file", tmpDumpPath,
	}
	if _, stderr, runErr := runner.Run(ctx, pgDumpBin, args, env); runErr != nil {
		cleanupTmp()
		msg := params.RedactSecret(strings.TrimSpace(stderr))
		if msg != "" {
			return nil, "", fmt.Errorf("pg_dump failed: %w: %s", runErr, msg)
		}
		return nil, "", fmt.Errorf("pg_dump failed: %w", runErr)
	}

	if err := os.Chmod(tmpDumpPath, 0o600); err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("chmod temp dump: %w", err)
	}

	sumHex, sizeBytes, err := hashAndSyncFile(tmpDumpPath)
	if err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("hash dump file: %w", err)
	}

	manifest := &Manifest{
		FormatVersion: ManifestFormatVersion,
		BackupID:      backupID,
		CreatedAt:     now,
		Database:      params.Database,
		SchemaVersion: schemaVer,
		DumpFile:      dumpName,
		SizeBytes:     sizeBytes,
		SHA256:        sumHex,
		PGDumpVersion: pgDumpVersion,
	}
	rawManifest, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("marshal manifest: %w", err)
	}
	rawManifest = append(rawManifest, '\n')

	if err := writeFileSync(tmpManifestPath, rawManifest, 0o600); err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("write temp manifest: %w", err)
	}

	if err := os.Rename(tmpDumpPath, dumpPath); err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("commit dump file: %w", err)
	}
	if err := os.Rename(tmpManifestPath, manifestPath); err != nil {
		_ = os.Remove(dumpPath)
		cleanupTmp()
		return nil, "", fmt.Errorf("commit manifest file: %w", err)
	}
	return manifest, manifestPath, nil
}

// List сканирует каталог бэкапов и возвращает список записей, отсортированный по убыванию времени.
func List(dir string) ([]BackupEntry, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, errors.New("backup directory is required")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []BackupEntry{}, nil
		}
		return nil, fmt.Errorf("read backup directory: %w", err)
	}

	out := make([]BackupEntry, 0)
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ManifestSuffix) {
			continue
		}
		mPath := filepath.Join(dir, de.Name())
		entry := BackupEntry{ManifestPath: mPath}
		m, err := ReadManifest(mPath)
		if err != nil {
			entry.Valid = false
			entry.Error = err.Error()
			out = append(out, entry)
			continue
		}
		entry.Manifest = m
		entry.DumpPath = filepath.Join(dir, m.DumpFile)
		if _, statErr := os.Stat(entry.DumpPath); statErr != nil {
			entry.Valid = false
			entry.Error = fmt.Sprintf("missing dump file %s", m.DumpFile)
		} else {
			entry.Valid = true
		}
		out = append(out, entry)
	}

	sort.Slice(out, func(i, j int) bool {
		var ti, tj time.Time
		if out[i].Manifest != nil {
			ti = out[i].Manifest.CreatedAt
		}
		if out[j].Manifest != nil {
			tj = out[j].Manifest.CreatedAt
		}
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return out[i].ManifestPath > out[j].ManifestPath
	})
	return out, nil
}

// ReadManifest читает и валидирует JSON-манифест.
func ReadManifest(manifestPath string) (*Manifest, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse manifest json: %w", err)
	}
	if m.FormatVersion != ManifestFormatVersion {
		return nil, fmt.Errorf("unsupported manifest format_version %d", m.FormatVersion)
	}
	if strings.TrimSpace(m.DumpFile) == "" || strings.Contains(m.DumpFile, "/") || strings.Contains(m.DumpFile, "\\") {
		return nil, errors.New("invalid dump_file in manifest")
	}
	if len(strings.TrimSpace(m.SHA256)) != 64 {
		return nil, errors.New("invalid sha256 in manifest")
	}
	return &m, nil
}

// Verify выполняет fail-closed проверку SHA-256 и структурную проверку pg_restore --list.
func Verify(ctx context.Context, manifestPath string, opts VerifyOptions) (*VerifyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	m, err := ReadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	dumpPath := filepath.Join(filepath.Dir(manifestPath), m.DumpFile)
	actualSHA, sizeBytes, err := hashFile(dumpPath)
	if err != nil {
		return nil, fmt.Errorf("read dump file: %w", err)
	}
	res := &VerifyResult{
		OK:             false,
		ManifestPath:   manifestPath,
		DumpPath:       dumpPath,
		BackupID:       m.BackupID,
		Database:       m.Database,
		SchemaVersion:  m.SchemaVersion,
		ExpectedSHA256: m.SHA256,
		ActualSHA256:   actualSHA,
		SizeBytes:      sizeBytes,
		CreatedAt:      m.CreatedAt,
	}
	if !strings.EqualFold(actualSHA, m.SHA256) {
		return res, fmt.Errorf("sha256 mismatch: expected %s, got %s", m.SHA256, actualSHA)
	}

	if !opts.SkipArchiveList {
		runner := defaultRunner(opts.Runner)
		pgRestoreBin := strings.TrimSpace(opts.PGRestoreBin)
		if pgRestoreBin == "" {
			pgRestoreBin = "pg_restore"
		}
		if _, stderr, runErr := runner.Run(ctx, pgRestoreBin, []string{"--list", dumpPath}, os.Environ()); runErr != nil {
			msg := strings.TrimSpace(stderr)
			if msg != "" {
				return res, fmt.Errorf("pg_restore --list failed: %w: %s", runErr, msg)
			}
			return res, fmt.Errorf("pg_restore --list failed: %w", runErr)
		}
		res.ArchiveListChecked = true
	}

	res.OK = true
	return res, nil
}

// Restore проверяет бэкап (fail-closed) и восстанавливает его через pg_restore.
func Restore(ctx context.Context, manifestPath string, opts RestoreOptions) (*RestorePlan, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	params, err := ParseDSN(opts.DSN)
	if err != nil {
		return nil, err
	}
	vRes, err := Verify(ctx, manifestPath, VerifyOptions{
		PGRestoreBin:    opts.PGRestoreBin,
		SkipArchiveList: opts.SkipArchiveList,
		Runner:          opts.Runner,
	})
	if err != nil {
		return nil, fmt.Errorf("backup verification failed: %w", err)
	}

	var curSchema int64
	if opts.SchemaVersionFn != nil {
		if v, vErr := opts.SchemaVersionFn(ctx); vErr == nil {
			curSchema = v
		}
	}

	plan := &RestorePlan{
		ManifestPath:         vRes.ManifestPath,
		DumpPath:             vRes.DumpPath,
		BackupID:             vRes.BackupID,
		TargetDatabase:       params.Database,
		TargetHost:           params.Host,
		BackupSchemaVersion:  vRes.SchemaVersion,
		CurrentSchemaVersion: curSchema,
		DryRun:               opts.DryRun,
		Restored:             false,
	}
	if opts.DryRun {
		return plan, nil
	}
	if !opts.Yes {
		return plan, errors.New("restore requires explicit confirmation (--yes)")
	}

	runner := defaultRunner(opts.Runner)
	pgRestoreBin := strings.TrimSpace(opts.PGRestoreBin)
	if pgRestoreBin == "" {
		pgRestoreBin = "pg_restore"
	}
	args := []string{
		"--clean",
		"--if-exists",
		"--no-owner",
		"--no-acl",
		"--single-transaction",
		"--dbname", params.Database,
		vRes.DumpPath,
	}
	if _, stderr, runErr := runner.Run(ctx, pgRestoreBin, args, params.SafeEnv(nil)); runErr != nil {
		msg := params.RedactSecret(strings.TrimSpace(stderr))
		if msg != "" {
			return plan, fmt.Errorf("pg_restore failed: %w: %s", runErr, msg)
		}
		return plan, fmt.Errorf("pg_restore failed: %w", runErr)
	}
	plan.Restored = true
	return plan, nil
}

// Prune удаляет устаревшие пары .dump и .manifest.json согласно политике хранения.
func Prune(dir string, policy PrunePolicy) (*PruneResult, error) {
	entries, err := List(dir)
	if err != nil {
		return nil, err
	}
	keepLast := policy.KeepLast
	if keepLast < 0 {
		keepLast = 0
	}
	retentionDays := policy.RetentionDays
	if retentionDays < 0 {
		retentionDays = 0
	}
	now := defaultNow(policy.Now)
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)

	res := &PruneResult{
		DryRun:  policy.DryRun,
		Kept:    make([]string, 0),
		Deleted: make([]string, 0),
	}

	validSeen := 0
	for _, entry := range entries {
		if !entry.Valid || entry.Manifest == nil {
			continue
		}
		validSeen++
		keepByCount := validSeen <= keepLast
		keepByAge := retentionDays > 0 && !entry.Manifest.CreatedAt.Before(cutoff)
		if keepByCount || keepByAge {
			res.Kept = append(res.Kept, entry.Manifest.BackupID)
			continue
		}
		if !policy.DryRun {
			_ = os.Remove(entry.DumpPath)
			_ = os.Remove(entry.ManifestPath)
		}
		res.Deleted = append(res.Deleted, entry.Manifest.BackupID)
	}
	return res, nil
}

func hashAndSyncFile(path string) (string, int64, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil {
		return "", 0, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func writeFileSync(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func querySchemaVersionFromDSN(ctx context.Context, dsn string) (int64, error) {
	qCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pool, err := pgxpool.New(qCtx, dsn)
	if err != nil {
		return 0, err
	}
	defer pool.Close()
	return store.CurrentSchemaVersion(qCtx, pool)
}
