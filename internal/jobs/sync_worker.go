// Package jobs реализует уникальные воркеры синхронизации на базе River и PostgreSQL для Git и Confluence DC.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/openviking"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources/confluence"
	gitsource "github.com/sdd-harness/sdd-harness/internal/sources/git"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

// EventContractDriftDetected фиксирует обнаружение расхождения (CONTRACT DRIFT) между
// актуальной версией контракта поставщика и pinned_sha256 зависимого репозитория.
const EventContractDriftDetected contracts.EventKind = "contract_drift_detected"

// SyncSourceArgs ставит в очередь дедуплицированный запуск синхронизации для одного именованного источника.
type SyncSourceArgs struct {
	SourceName string `json:"source_name" river:"unique"`
}

func (SyncSourceArgs) Kind() string { return "source_sync" }

// InsertOpts задает уникальность River, чтобы параллельные синхронизации одного источника схлопывались.
func (SyncSourceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs:   true,
			ByPeriod: 30 * time.Second,
		},
	}
}

// SyncAllArgs распределяет задачи синхронизации по всем включенным источникам по расписанию.
type SyncAllArgs struct{}

func (SyncAllArgs) Kind() string { return "source_sync_all" }

func (SyncAllArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{
			ByPeriod: 30 * time.Second,
		},
	}
}

// ReconcilePublicationsArgs повторяет ожидающие намерения и периодически согласует авторитетные проекции.
type ReconcilePublicationsArgs struct{}

func (ReconcilePublicationsArgs) Kind() string { return "publication_reconcile" }

func (ReconcilePublicationsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{
			ByPeriod: 30 * time.Second,
		},
	}
}

// ReconcilePublicationsWorker выполняет итоговую сходимость для принадлежащих проекций OpenViking.
type ReconcilePublicationsWorker struct {
	river.WorkerDefaults[ReconcilePublicationsArgs]
	Repo    store.Repository
	OV      openviking.Publisher
	Scanner *security.Scanner
}

type sanitizedCauseError struct {
	msg   string
	cause error
}

func (e *sanitizedCauseError) Error() string { return e.msg }
func (e *sanitizedCauseError) Unwrap() error { return e.cause }

type jobErrorInfo struct {
	Kind       string
	StatusCode int
}

func (i jobErrorInfo) Label() string {
	if i.StatusCode >= 400 && i.StatusCode <= 599 {
		return fmt.Sprintf("%s (HTTP %d)", i.Kind, i.StatusCode)
	}
	return i.Kind
}

func validHTTPStatus(code int) int {
	if code >= 400 && code <= 599 {
		return code
	}
	return 0
}

func extractSafeSourceHTTPStatus(raw string) int {
	low := strings.ToLower(raw)
	for _, prefix := range []string{"confluence dc http ", "jira http "} {
		_, rest, ok := strings.Cut(low, prefix)
		if !ok || len(rest) < 3 {
			continue
		}
		code, err := strconv.Atoi(rest[:3])
		if err == nil && code >= 400 && code <= 599 {
			return code
		}
	}
	return 0
}

func classifyJobError(err error, fallbackKind string) jobErrorInfo {
	if err == nil {
		return jobErrorInfo{}
	}
	if re, ok := errors.AsType[*openviking.RemoteError](err); ok {
		switch re.Kind {
		case openviking.ErrorKindCircuitOpen:
			return jobErrorInfo{Kind: "openviking_circuit_open"}
		case openviking.ErrorKindConflict409:
			st := validHTTPStatus(re.StatusCode)
			if st == 0 {
				st = 409
			}
			return jobErrorInfo{Kind: "openviking_conflict_409", StatusCode: st}
		case openviking.ErrorKindHTTP4xx:
			return jobErrorInfo{Kind: "openviking_http_4xx", StatusCode: validHTTPStatus(re.StatusCode)}
		case openviking.ErrorKindHTTP5xx:
			return jobErrorInfo{Kind: "openviking_http_5xx", StatusCode: validHTTPStatus(re.StatusCode)}
		case openviking.ErrorKindTimeout:
			return jobErrorInfo{Kind: "timeout"}
		case openviking.ErrorKindCanceled:
			return jobErrorInfo{Kind: "canceled"}
		case openviking.ErrorKindTransport:
			return jobErrorInfo{Kind: "transport"}
		}
	}
	switch {
	case errors.Is(err, openviking.ErrCircuitOpen):
		return jobErrorInfo{Kind: "openviking_circuit_open"}
	case errors.Is(err, openviking.ErrPathBusy):
		return jobErrorInfo{Kind: "openviking_conflict_409", StatusCode: 409}
	case errors.Is(err, openviking.ErrNotFound):
		return jobErrorInfo{Kind: "openviking_http_4xx", StatusCode: 404}
	case errors.Is(err, context.DeadlineExceeded):
		return jobErrorInfo{Kind: "timeout"}
	case errors.Is(err, context.Canceled):
		return jobErrorInfo{Kind: "canceled"}
	case errors.Is(err, openviking.ErrUnavailable):
		return jobErrorInfo{Kind: "openviking_unavailable"}
	case errors.Is(err, store.ErrNotFound):
		return jobErrorInfo{Kind: "source_not_found"}
	}
	if netErr, ok := errors.AsType[net.Error](err); ok {
		if netErr.Timeout() {
			return jobErrorInfo{Kind: "timeout"}
		}
		return jobErrorInfo{Kind: "transport"}
	}
	low := strings.ToLower(err.Error())
	switch {
	case strings.Contains(low, "unsupported source kind"):
		return jobErrorInfo{Kind: "unsupported_source_kind"}
	case strings.Contains(low, "circuit open"):
		return jobErrorInfo{Kind: "openviking_circuit_open"}
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline"):
		return jobErrorInfo{Kind: "timeout"}
	case strings.Contains(low, "connection refused") || strings.Contains(low, "unreachable") || strings.Contains(low, "no such host"):
		return jobErrorInfo{Kind: "transport"}
	}
	if st := extractSafeSourceHTTPStatus(low); st > 0 {
		if st >= 500 {
			return jobErrorInfo{Kind: "source_http_5xx", StatusCode: st}
		}
		return jobErrorInfo{Kind: "source_http_4xx", StatusCode: st}
	}
	if fallbackKind == "" {
		fallbackKind = "sync_error"
	}
	return jobErrorInfo{Kind: fallbackKind}
}

func sanitizeSourceName(name string) string {
	clean := security.RedactPII(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range clean {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if b.Len() >= 128 {
			break
		}
		b.WriteRune(r)
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func (w *ReconcilePublicationsWorker) Work(ctx context.Context, _ *river.Job[ReconcilePublicationsArgs]) error {
	if _, err := ReconcileAuthoritativeProjections(ctx, w.Repo, w.OV, w.Scanner); err != nil {
		return fmt.Errorf("publication reconciliation failed: %w", err)
	}
	return nil
}

// SyncSourceWorker выполняет задачи синхронизации Git и Confluence Data Center.
type SyncSourceWorker struct {
	river.WorkerDefaults[SyncSourceArgs]
	Repo    store.Repository
	OV      openviking.Publisher
	Scanner *security.Scanner
}

func (w *SyncSourceWorker) Work(ctx context.Context, job *river.Job[SyncSourceArgs]) error {
	if err := RunSourceSyncByName(ctx, w.Repo, w.OV, w.Scanner, job.Args.SourceName); err != nil {
		info := classifyJobError(err, "sync_error")
		safeName := sanitizeSourceName(job.Args.SourceName)
		return fmt.Errorf("source sync failed (%s): %w", safeName, &sanitizedCauseError{
			msg:   info.Label(),
			cause: err,
		})
	}
	return nil
}

// SyncAllWorker ставит в очередь дедуплицированные SyncSourceArgs для каждого включенного источника.
type SyncAllWorker struct {
	river.WorkerDefaults[SyncAllArgs]
	Repo store.Repository
}

func (w *SyncAllWorker) Work(ctx context.Context, _ *river.Job[SyncAllArgs]) error {
	client := river.ClientFromContext[pgx.Tx](ctx)
	return w.fanout(ctx, func(ctx context.Context, args SyncSourceArgs) error {
		_, err := client.Insert(ctx, args, nil)
		return err
	})
}

func (w *SyncAllWorker) fanout(ctx context.Context, enqueue func(context.Context, SyncSourceArgs) error) error {
	sources, err := w.Repo.ListSources(ctx)
	if err != nil {
		info := classifyJobError(err, "store_error")
		return &sanitizedCauseError{
			msg:   fmt.Sprintf("list sources failed (%s)", info.Label()),
			cause: err,
		}
	}
	var enqueueErrors []error
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		if err := enqueue(ctx, SyncSourceArgs{SourceName: src.Name}); err != nil {
			info := classifyJobError(err, "enqueue_error")
			safeName := sanitizeSourceName(src.Name)
			enqueueErrors = append(enqueueErrors, &sanitizedCauseError{
				msg:   fmt.Sprintf("enqueue sync for source %q failed (%s)", safeName, info.Label()),
				cause: err,
			})
		}
	}
	return errors.Join(enqueueErrors...)
}

// RunSourceSyncByName напрямую запускает синхронизацию одного источника (используется воркером River и тестами).
func RunSourceSyncByName(
	ctx context.Context,
	repo store.Repository,
	ov openviking.Publisher,
	scanner *security.Scanner,
	sourceName string,
) error {
	src, err := repo.GetSourceByName(ctx, sourceName)
	if err != nil {
		return err
	}
	rawCfg, err := json.Marshal(src.Config)
	if err != nil {
		return err
	}
	switch src.Kind {
	case "git":
		var cfg gitsource.Config
		if err := json.Unmarshal(rawCfg, &cfg); err != nil {
			return err
		}
		if cfg.RepoName == "" {
			cfg.RepoName = src.Name
		}
		_, err = gitsource.Sync(ctx, repo, ov, scanner, src.ID, cfg)
		if err != nil {
			return err
		}
		_, _ = DetectContractDrift(ctx, repo)
		return nil
	case "confluence_dc":
		var cfg confluence.Config
		if err := json.Unmarshal(rawCfg, &cfg); err != nil {
			return err
		}
		_, err = confluence.Sync(ctx, repo, ov, scanner, src.ID, cfg)
		return err
	default:
		return fmt.Errorf("unsupported source kind %q", src.Kind)
	}
}

// NewRiverClient настраивает River поверх PostgreSQL 17 с периодической синхронизацией каждые 2 минуты.
func NewRiverClient(pool *pgxpool.Pool, repo store.Repository, ov openviking.Publisher, scanner *security.Scanner, syncInterval time.Duration) (*river.Client[pgx.Tx], error) {
	if syncInterval <= 0 {
		syncInterval = 2 * time.Minute
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &SyncSourceWorker{Repo: repo, OV: ov, Scanner: scanner})
	river.AddWorker(workers, &SyncAllWorker{Repo: repo})
	river.AddWorker(workers, &ReconcilePublicationsWorker{Repo: repo, OV: ov, Scanner: scanner})

	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger: slog.Default(),
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 4},
		},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(
				river.PeriodicInterval(syncInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return SyncAllArgs{}, nil
				},
				&river.PeriodicJobOpts{RunOnStart: false},
			),
			river.NewPeriodicJob(
				river.PeriodicInterval(syncInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return ReconcilePublicationsArgs{}, nil
				},
				&river.PeriodicJobOpts{RunOnStart: false},
			),
		},
	})
}

// DetectContractDrift проверяет актуальные SHA-256 спецификаций контрактов против pinned_sha256
// в repo_dependencies, обновляет статус drifted и публикует дедуплицированные события contract_drift_detected.
func DetectContractDrift(ctx context.Context, repo store.Repository) (int, error) {
	if repo == nil {
		return 0, nil
	}
	repos, err := repo.ListRepositories(ctx)
	if err != nil {
		return 0, err
	}
	sort.Slice(repos, func(i, j int) bool {
		return repos[i].RepoID < repos[j].RepoID
	})

	newDrifts := 0
	for _, r := range repos {
		dependents, dErr := repo.ListRepoDependents(ctx, r.RepoID)
		if dErr != nil || len(dependents) == 0 {
			continue
		}
		wasDrifted := make(map[string]map[string]bool)
		slugSet := make(map[string]struct{})
		for _, dep := range dependents {
			slug := strings.TrimSpace(dep.ContractSlug)
			if slug == "" {
				continue
			}
			slugSet[slug] = struct{}{}
			if wasDrifted[slug] == nil {
				wasDrifted[slug] = make(map[string]bool)
			}
			wasDrifted[slug][dep.ConsumerRepoID] = dep.Drifted
		}
		slugs := make([]string, 0, len(slugSet))
		for s := range slugSet {
			slugs = append(slugs, s)
		}
		sort.Strings(slugs)

		for _, slug := range slugs {
			sp, sErr := repo.GetSpecByRepoSlug(ctx, r.RepoID, slug)
			if sErr != nil || sp == nil {
				sp, sErr = repo.GetSpecBySlug(ctx, slug)
			}
			if sErr != nil || sp == nil {
				continue
			}
			currentSHA := strings.TrimSpace(sp.CurrentSHA256)
			if currentSHA == "" {
				currentSHA = strings.TrimSpace(sp.ApprovedSHA256)
			}
			if currentSHA == "" {
				continue
			}
			affected, mErr := repo.MarkContractDrift(ctx, r.RepoID, slug, currentSHA)
			if mErr != nil {
				continue
			}
			for _, dep := range affected {
				if !dep.Drifted {
					continue
				}
				if wasDrifted[slug][dep.ConsumerRepoID] {
					continue
				}
				newDrifts++
				_, _ = repo.AppendEvent(ctx, contracts.Event{
					Kind:     EventContractDriftDetected,
					EntityID: fmt.Sprintf("%s:%s:%s", dep.ConsumerRepoID, dep.ProviderRepoID, dep.ContractSlug),
					SpecID:   sp.ID,
					Revision: sp.Revision,
					Summary: fmt.Sprintf(
						"CONTRACT DRIFT: %s -> %s/%s (pinned %s != current %s)",
						dep.ConsumerRepoID,
						dep.ProviderRepoID,
						dep.ContractSlug,
						shortDriftSHA(dep.PinnedSHA256),
						shortDriftSHA(currentSHA),
					),
					Payload: map[string]any{
						"consumer_repo_id": dep.ConsumerRepoID,
						"provider_repo_id": dep.ProviderRepoID,
						"contract_slug":    dep.ContractSlug,
						"pinned_sha256":    dep.PinnedSHA256,
						"current_sha256":   currentSHA,
					},
				})
			}
		}
	}
	return newDrifts, nil
}

func shortDriftSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 12 {
		return s[:12]
	}
	if s == "" {
		return "none"
	}
	return s
}
