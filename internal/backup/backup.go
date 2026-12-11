package backup

import (
	"bytes"
	"context"
	"crypto/rand"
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
	DefaultCommandTimeout = 10 * time.Minute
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
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = env
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err := cmd.Run()
	if err != nil && ctx != nil && ctx.Err() != nil {
		err = fmt.Errorf("%w: %w", ctx.Err(), err)
	}
	return stdoutBuf.String(), stderrBuf.String(), err
}

// CreateOptions настраивает создание резервной копии.
type CreateOptions struct {
	DSN             string
	Dir             string
	SchemaVersion   int64
	SchemaVersionFn func(ctx context.Context) (int64, error)
	PGDumpBin       string
	CommandTimeout  time.Duration
	Runner          Runner
	Now             func() time.Time
}

// VerifyOptions настраивает проверку резервной копии.
type VerifyOptions struct {
	PGRestoreBin    string
	SkipArchiveList bool
	CommandTimeout  time.Duration
	Runner          Runner
}

// RestoreOptions настраивает восстановление резервной копии.
type RestoreOptions struct {
	DSN             string
	Yes             bool
	DryRun          bool
	PGRestoreBin    string
	SkipArchiveList bool
	CommandTimeout  time.Duration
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

func withCommandTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = DefaultCommandTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

func formatRedactedError(params ConnParams, prefix string, err error) error {
	if err == nil {
		return nil
	}
	redacted := params.RedactSecret(err.Error())
	if redacted != err.Error() {
		return fmt.Errorf("%s: %s", prefix, redacted)
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

func resolveSchemaVersion(ctx context.Context, opts CreateOptions, params ConnParams) (int64, error) {
	if opts.SchemaVersion > 0 {
		return opts.SchemaVersion, nil
	}
	if opts.SchemaVersionFn != nil {
		v, err := opts.SchemaVersionFn(ctx)
		if err != nil {
			return 0, formatRedactedError(params, "query schema version", err)
		}
		return v, nil
	}
	v, err := querySchemaVersionFromDSN(ctx, opts.DSN)
	if err != nil {
		return 0, formatRedactedError(params, "query schema version", err)
	}
	return v, nil
}

func newBackupID(now time.Time, schemaVer int64) (string, error) {
	var raw [4]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate backup id suffix: %w", err)
	}
	return fmt.Sprintf("ctx-pg-%s-v%d-%s", now.Format("20060102T150405Z"), schemaVer, hex.EncodeToString(raw[:])), nil
}

func createTempDumpFile(dir string) (string, error) {
	f, err := os.CreateTemp(dir, ".ctx-pg-dump-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp dump file: %w", err)
	}
	tmpPath := f.Name()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("chmod temp dump file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("close temp dump file: %w", err)
	}
	return tmpPath, nil
}

func runPGDumpToTemp(ctx context.Context, runner Runner, pgDumpBin string, params ConnParams, tmpDumpPath string) (string, error) {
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
		msg := params.RedactSecret(strings.TrimSpace(stderr))
		baseErr := formatRedactedError(params, "pg_dump failed", runErr)
		if msg != "" {
			return "", fmt.Errorf("%w: %s", baseErr, msg)
		}
		return "", baseErr
	}
	return pgDumpVersion, nil
}

func commitBackupArtifacts(dir, tmpDumpPath, dumpPath, tmpManifestPath, manifestPath string) error {
	if err := os.Rename(tmpDumpPath, dumpPath); err != nil {
		return fmt.Errorf("commit dump file: %w", err)
	}
	if err := syncDir(dir); err != nil {
		_ = os.Remove(dumpPath)
		return fmt.Errorf("fsync backup directory after dump rename: %w", err)
	}
	if err := os.Rename(tmpManifestPath, manifestPath); err != nil {
		_ = os.Remove(dumpPath)
		return fmt.Errorf("commit manifest file: %w", err)
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("fsync backup directory after manifest rename: %w", err)
	}
	return nil
}

// Create выполняет pg_dump в custom format и атомарно сохраняет .dump и .manifest.json.
func Create(ctx context.Context, opts CreateOptions) (*Manifest, string, error) {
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

	opCtx, cancel := withCommandTimeout(ctx, opts.CommandTimeout)
	defer cancel()

	schemaVer, err := resolveSchemaVersion(opCtx, opts, params)
	if err != nil {
		return nil, "", err
	}

	now := defaultNow(opts.Now)
	backupID, err := newBackupID(now, schemaVer)
	if err != nil {
		return nil, "", err
	}
	dumpName := backupID + DumpSuffix
	manifestName := backupID + ManifestSuffix
	dumpPath := filepath.Join(dir, dumpName)
	manifestPath := filepath.Join(dir, manifestName)

	tmpDumpPath, err := createTempDumpFile(dir)
	if err != nil {
		return nil, "", err
	}
	var tmpManifestPath string
	cleanupTmp := func() {
		if tmpDumpPath != "" {
			_ = os.Remove(tmpDumpPath)
		}
		if tmpManifestPath != "" {
			_ = os.Remove(tmpManifestPath)
		}
	}

	runner := defaultRunner(opts.Runner)
	pgDumpBin := strings.TrimSpace(opts.PGDumpBin)
	if pgDumpBin == "" {
		pgDumpBin = "pg_dump"
	}

	pgDumpVersion, err := runPGDumpToTemp(opCtx, runner, pgDumpBin, params, tmpDumpPath)
	if err != nil {
		cleanupTmp()
		return nil, "", err
	}
	if _, err := validateContainedRegularFile(dir, tmpDumpPath); err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("verify temp dump file: %w", err)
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

	tmpManifestPath, err = writeTempFileSync(dir, ".ctx-pg-manifest-*.tmp", rawManifest, 0o600)
	if err != nil {
		cleanupTmp()
		return nil, "", fmt.Errorf("write temp manifest: %w", err)
	}

	if err := commitBackupArtifacts(dir, tmpDumpPath, dumpPath, tmpManifestPath, manifestPath); err != nil {
		cleanupTmp()
		return nil, "", err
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
		if _, err := validateContainedRegularFile(dir, mPath); err != nil {
			entry.Valid = false
			entry.Error = err.Error()
			out = append(out, entry)
			continue
		}
		m, err := ReadManifest(mPath)
		if err != nil {
			entry.Valid = false
			entry.Error = err.Error()
			out = append(out, entry)
			continue
		}
		entry.Manifest = m
		entry.DumpPath = filepath.Join(dir, m.DumpFile)
		if _, statErr := validateContainedRegularFile(dir, entry.DumpPath); statErr != nil {
			entry.Valid = false
			if errors.Is(statErr, os.ErrNotExist) {
				entry.Error = "missing dump file " + m.DumpFile
			} else {
				entry.Error = statErr.Error()
			}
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

func validateRegularFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlink rejected: %s", filepath.Base(path))
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("non-regular file rejected: %s", filepath.Base(path))
	}
	return info, nil
}

func validateContainedRegularFile(baseDir, targetPath string) (os.FileInfo, error) {
	cleanBase := filepath.Clean(baseDir)
	cleanTarget := filepath.Clean(targetPath)
	rel, err := filepath.Rel(cleanBase, cleanTarget)
	if err != nil || rel == "." || rel == ".." || strings.Contains(rel, "/") || strings.Contains(rel, "\\") || filepath.Dir(cleanTarget) != cleanBase {
		return nil, fmt.Errorf("path escapes backup directory: %s", targetPath)
	}
	return validateRegularFile(cleanTarget)
}

func validateDumpFilename(name string) error {
	if name == "" || strings.TrimSpace(name) != name || name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return errors.New("invalid dump_file in manifest")
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return errors.New("invalid dump_file in manifest")
	}
	if filepath.Clean(name) != name || filepath.Base(name) != name {
		return errors.New("invalid dump_file in manifest")
	}
	return nil
}

func validateSHA256Hex(sum string) error {
	if strings.TrimSpace(sum) != sum || len(sum) != 64 {
		return errors.New("invalid sha256 in manifest")
	}
	decoded, err := hex.DecodeString(sum)
	if err != nil || len(decoded) != sha256.Size {
		return errors.New("invalid sha256 in manifest")
	}
	return nil
}

// ReadManifest читает и валидирует JSON-манифест.
func ReadManifest(manifestPath string) (*Manifest, error) {
	if _, err := validateRegularFile(manifestPath); err != nil {
		return nil, fmt.Errorf("validate manifest path: %w", err)
	}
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
	if err := validateDumpFilename(m.DumpFile); err != nil {
		return nil, err
	}
	if err := validateSHA256Hex(m.SHA256); err != nil {
		return nil, err
	}
	return &m, nil
}

// Verify выполняет fail-closed проверку SHA-256 и структурную проверку pg_restore --list.
func Verify(ctx context.Context, manifestPath string, opts VerifyOptions) (*VerifyResult, error) {
	opCtx, cancel := withCommandTimeout(ctx, opts.CommandTimeout)
	defer cancel()

	m, err := ReadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(manifestPath)
	dumpPath := filepath.Join(baseDir, m.DumpFile)
	if _, err := validateContainedRegularFile(baseDir, dumpPath); err != nil {
		return nil, fmt.Errorf("validate dump file: %w", err)
	}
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
		if _, stderr, runErr := runner.Run(opCtx, pgRestoreBin, []string{"--list", dumpPath}, StripPGEnv(nil)); runErr != nil {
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
		CommandTimeout:  opts.CommandTimeout,
		Runner:          opts.Runner,
	})
	if err != nil {
		return nil, fmt.Errorf("backup verification failed: %w", err)
	}

	opCtx, cancel := withCommandTimeout(ctx, opts.CommandTimeout)
	defer cancel()

	var curSchema int64
	if opts.SchemaVersionFn != nil {
		if v, vErr := opts.SchemaVersionFn(opCtx); vErr == nil {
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
	if _, stderr, runErr := runner.Run(opCtx, pgRestoreBin, args, params.SafeEnv(nil)); runErr != nil {
		msg := params.RedactSecret(strings.TrimSpace(stderr))
		baseErr := formatRedactedError(params, "pg_restore failed", runErr)
		if msg != "" {
			return plan, fmt.Errorf("%w: %s", baseErr, msg)
		}
		return plan, baseErr
	}
	plan.Restored = true
	return plan, nil
}

var removeFileFn = os.Remove

func removeBackupPair(dir, dumpPath, manifestPath string) error {
	dumpExists := false
	if _, err := validateContainedRegularFile(dir, dumpPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else {
		dumpExists = true
	}

	manifestExists := false
	if _, err := validateContainedRegularFile(dir, manifestPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else {
		manifestExists = true
	}

	if dumpExists {
		if err := removeFileFn(dumpPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if manifestExists {
		if err := removeFileFn(manifestPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Prune удаляет устаревшие пары .dump и .manifest.json согласно политике хранения.
func Prune(dir string, policy PrunePolicy) (*PruneResult, error) {
	dir = strings.TrimSpace(dir)
	entries, err := List(dir)
	if err != nil {
		return nil, err
	}
	keepLast := max(policy.KeepLast, 0)
	retentionDays := max(policy.RetentionDays, 0)
	now := defaultNow(policy.Now)
	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)

	res := &PruneResult{
		DryRun:  policy.DryRun,
		Kept:    make([]string, 0),
		Deleted: make([]string, 0),
	}

	var removeErrs []error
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
			if err := removeBackupPair(dir, entry.DumpPath, entry.ManifestPath); err != nil {
				removeErrs = append(removeErrs, fmt.Errorf("prune %s: %w", entry.Manifest.BackupID, err))
				continue
			}
		}
		res.Deleted = append(res.Deleted, entry.Manifest.BackupID)
	}
	return res, errors.Join(removeErrs...)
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

func writeTempFileSync(dir, pattern string, data []byte, perm os.FileMode) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmpPath := f.Name()
	cleanup := func(retErr error) (string, error) {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return "", retErr
	}
	if err := f.Chmod(perm); err != nil {
		return cleanup(err)
	}
	if _, err := f.Write(data); err != nil {
		return cleanup(err)
	}
	if err := f.Sync(); err != nil {
		return cleanup(err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil {
		return syncErr
	}
	return closeErr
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
