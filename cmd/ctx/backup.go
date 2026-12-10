package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/backup"
	"github.com/sdd-harness/sdd-harness/internal/ctxclient"
)

// BackupCmd объединяет команды резервного копирования и восстановления PostgreSQL CTX Hub.
type BackupCmd struct {
	Create  BackupCreateCmd  `cmd:"" help:"Создать резервную копию PostgreSQL (по умолчанию через ctx-serve; при --dsn/--dir локально)"`
	List    BackupListCmd    `cmd:"" help:"Показать список резервных копий PostgreSQL (по умолчанию через ctx-serve; при --dir локально)"`
	Verify  BackupVerifyCmd  `cmd:"" help:"Проверить SHA-256 и структуру локального дампа (fail-closed)"`
	Restore BackupRestoreCmd `cmd:"" help:"Восстановить PostgreSQL из проверенного локального дампа (disaster recovery)"`
	Prune   BackupPruneCmd   `cmd:"" help:"Удалить устаревшие резервные копии по политике хранения"`
}

type BackupCreateCmd struct {
	DSN  string `help:"PostgreSQL DSN для локального бэкапа (если не задан и --dir пуст, используется ctx-serve POST /api/v1/backups)"`
	Dir  string `help:"Локальный каталог бэкапов (при указании запускает локальный pg_dump)"`
	JSON bool   `help:"Вывести результат в JSON"`
}

func (c *BackupCreateCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	localMode := strings.TrimSpace(c.DSN) != "" || strings.TrimSpace(c.Dir) != ""
	if !localMode {
		cl := cli.clientForDir(".")
		resp, err := cl.CreateBackup(ctx)
		if err != nil {
			return fmt.Errorf("create backup via ctx-serve: %w", err)
		}
		if c.JSON {
			return writeJSON(cli.stdout(), resp)
		}
		_, _ = fmt.Fprintf(cli.stdout(), "Бэкап создан на ctx-serve: %s (schema=v%d, size=%d, sha256=%s)\n",
			resp.Manifest.BackupID, resp.Manifest.SchemaVersion, resp.Manifest.SizeBytes, resp.Manifest.SHA256)
		return nil
	}

	dsn := strings.TrimSpace(c.DSN)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	dir := strings.TrimSpace(c.Dir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("BACKUP_DIR"))
	}
	manifest, manifestPath, err := backup.Create(ctx, backup.CreateOptions{
		DSN: dsn,
		Dir: dir,
	})
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(cli.stdout(), map[string]any{
			"manifest":      manifest,
			"manifest_path": manifestPath,
		})
	}
	_, _ = fmt.Fprintf(cli.stdout(), "Бэкап создан: %s\n  manifest: %s\n  schema:   v%d\n  size:     %d bytes\n  sha256:   %s\n",
		manifest.BackupID, manifestPath, manifest.SchemaVersion, manifest.SizeBytes, manifest.SHA256)
	return nil
}

type BackupListCmd struct {
	Dir  string `help:"Локальный каталог бэкапов (если не задан, запрашивает список у ctx-serve GET /api/v1/backups)"`
	JSON bool   `help:"Вывести результат в JSON"`
}

func (c *BackupListCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if strings.TrimSpace(c.Dir) == "" {
		cl := cli.clientForDir(".")
		resp, err := cl.ListBackups(ctx)
		if err != nil {
			return fmt.Errorf("list backups via ctx-serve: %w", err)
		}
		if c.JSON {
			return writeJSON(cli.stdout(), resp)
		}
		_, _ = fmt.Fprintf(cli.stdout(), "Статус бэкапов ctx-serve: %s (всего: %d)\n", resp.Status.Status, len(resp.Backups))
		printBackupEntries(cli, resp.Backups)
		return nil
	}

	entries, err := backup.List(c.Dir)
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(cli.stdout(), entries)
	}
	if len(entries) == 0 {
		_, _ = fmt.Fprintf(cli.stdout(), "В каталоге %s резервных копий не найдено.\n", c.Dir)
		return nil
	}
	printBackupEntries(cli, entries)
	return nil
}

func printBackupEntries(cli *CLI, entries []backup.BackupEntry) {
	for _, e := range entries {
		if !e.Valid || e.Manifest == nil {
			_, _ = fmt.Fprintf(cli.stdout(), "  [INVALID] %s (%s)\n", e.ManifestPath, e.Error)
			continue
		}
		m := e.Manifest
		shortSHA := m.SHA256
		if len(shortSHA) > 12 {
			shortSHA = shortSHA[:12]
		}
		_, _ = fmt.Fprintf(cli.stdout(), "  %s  %s  db=%s  v%d  %dB  sha256=%s\n",
			m.BackupID, m.CreatedAt.UTC().Format(time.RFC3339), m.Database, m.SchemaVersion, m.SizeBytes, shortSHA)
	}
}

type BackupVerifyCmd struct {
	Path string `arg:"" help:"Путь к файлу .manifest.json"`
	JSON bool   `help:"Вывести результат в JSON"`
}

func (c *BackupVerifyCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	res, err := backup.Verify(ctx, c.Path, backup.VerifyOptions{})
	if c.JSON {
		_ = writeJSON(cli.stdout(), res)
		return err
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(cli.stdout(), "OK: %s (db=%s, v%d, size=%d, sha256=%s, archive_list=%v)\n",
		res.BackupID, res.Database, res.SchemaVersion, res.SizeBytes, res.ActualSHA256, res.ArchiveListChecked)
	return nil
}

type BackupRestoreCmd struct {
	Path   string `arg:"" help:"Путь к файлу .manifest.json"`
	DSN    string `help:"Целевой PostgreSQL DSN (по умолчанию DATABASE_URL)"`
	Yes    bool   `help:"Подтвердить перезапись целевой БД без интерактивного запроса"`
	DryRun bool   `name:"dry-run" help:"Проверить бэкап и показать план восстановления без изменения БД"`
	JSON   bool   `help:"Вывести результат в JSON"`
}

func (c *BackupRestoreCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	dsn := strings.TrimSpace(c.DSN)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	params, err := backup.ParseDSN(dsn)
	if err != nil {
		return err
	}

	confirmed := c.Yes
	if !c.DryRun && !confirmed {
		in := cli.in
		if in == nil {
			in = os.Stdin
		}
		_, _ = fmt.Fprintf(cli.stderr(), "ВНИМАНИЕ: база данных %q на %s:%s будет перезаписана. Введите имя БД (%s) для подтверждения: ",
			params.Database, params.Host, params.Port, params.Database)
		reader := bufio.NewReader(in)
		line, readErr := reader.ReadString('\n')
		if readErr != nil && strings.TrimSpace(line) == "" {
			return errors.New("подтверждение отменено")
		}
		if strings.TrimSpace(line) != params.Database {
			return errors.New("имя БД не совпало, восстановление отменено")
		}
		confirmed = true
	}

	plan, err := backup.Restore(ctx, c.Path, backup.RestoreOptions{
		DSN:    dsn,
		Yes:    confirmed,
		DryRun: c.DryRun,
	})
	if c.JSON && plan != nil {
		_ = writeJSON(cli.stdout(), plan)
		return err
	}
	if err != nil {
		return err
	}
	if plan.DryRun {
		_, _ = fmt.Fprintf(cli.stdout(), "DRY-RUN OK: бэкап %s проверен, целевая БД=%s (host=%s, schema=v%d)\n",
			plan.BackupID, plan.TargetDatabase, plan.TargetHost, plan.BackupSchemaVersion)
		return nil
	}
	_, _ = fmt.Fprintf(cli.stdout(), "Восстановление завершено: %s -> %s (schema=v%d)\n",
		plan.BackupID, plan.TargetDatabase, plan.BackupSchemaVersion)
	return nil
}

type BackupPruneCmd struct {
	Dir           string `help:"Локальный каталог бэкапов (если не задан, запускает ротацию на ctx-serve POST /api/v1/backups/prune)"`
	KeepLast      int    `name:"keep-last" default:"7" help:"Минимальное число последних валидных бэкапов"`
	RetentionDays int    `name:"retention-days" default:"30" help:"Срок хранения бэкапов в днях"`
	DryRun        bool   `name:"dry-run" help:"Показать, какие бэкапы будут удалены, без удаления"`
	JSON          bool   `help:"Вывести результат в JSON"`
}

func (c *BackupPruneCmd) Run(cli *CLI) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var (
		res *backup.PruneResult
		err error
	)
	if strings.TrimSpace(c.Dir) == "" {
		cl := cli.clientForDir(".")
		res, err = cl.PruneBackups(ctx, ctxclient.BackupPruneRequest{
			KeepLast:      c.KeepLast,
			RetentionDays: c.RetentionDays,
			DryRun:        c.DryRun,
		})
	} else {
		res, err = backup.Prune(c.Dir, backup.PrunePolicy{
			KeepLast:      c.KeepLast,
			RetentionDays: c.RetentionDays,
			DryRun:        c.DryRun,
		})
	}
	if err != nil {
		return err
	}
	if c.JSON {
		return writeJSON(cli.stdout(), res)
	}
	prefix := "Ротация завершена"
	if res.DryRun {
		prefix = "DRY-RUN ротации"
	}
	_, _ = fmt.Fprintf(cli.stdout(), "%s: сохранено=%d, удалено=%d\n", prefix, len(res.Kept), len(res.Deleted))
	return nil
}

func writeJSON(w interface{ Write([]byte) (int, error) }, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
