package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/riverqueue/river"
	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/notify"
	"github.com/sdd-harness/sdd-harness/internal/security"
	"github.com/sdd-harness/sdd-harness/internal/sources/achat"
	"github.com/sdd-harness/sdd-harness/internal/sources/jira"
	"github.com/sdd-harness/sdd-harness/internal/sources/owa"
	"github.com/sdd-harness/sdd-harness/internal/store"
)

const connectorKindJira contracts.ConnectorKind = "jira"

// ConnectorRuntime holds server-side connector configs and safe operational counters.
type ConnectorRuntime struct {
	OWA   owa.ServerConfig
	AChat achat.ServerConfig
	Jira  jira.ServerConfig

	mu             sync.Mutex
	lastSyncAt     map[contracts.ConnectorKind]time.Time
	lastErrorCode  map[contracts.ConnectorKind]string
	blockedSecrets map[contracts.ConnectorKind]int
}

// Status returns safe operational status for a connector without exposing credentials.
func (r *ConnectorRuntime) Status(kind contracts.ConnectorKind, dispatcher *notify.Dispatcher) contracts.ConnectorStatus {
	st := contracts.ConnectorStatus{Kind: kind}
	if r == nil {
		return st
	}
	switch kind {
	case contracts.ConnectorKindOWA:
		st.Enabled = strings.TrimSpace(r.OWA.BaseURL) != ""
	case contracts.ConnectorKindAChat:
		st.Enabled = strings.TrimSpace(r.AChat.BaseURL) != ""
	case connectorKindJira:
		st.Enabled = strings.TrimSpace(r.Jira.BaseURL) != ""
	}
	r.mu.Lock()
	if t, ok := r.lastSyncAt[kind]; ok && !t.IsZero() {
		tc := t
		st.LastSyncAt = &tc
	}
	st.LastErrorCode = r.lastErrorCode[kind]
	st.BlockedSecretsCount = r.blockedSecrets[kind]
	r.mu.Unlock()
	if dispatcher != nil {
		sent, blocked := dispatcher.Stats(kind)
		st.NotificationsSentCount = sent
		st.BlockedSecretsCount += blocked
	}
	return st
}

func (r *ConnectorRuntime) recordRun(kind contracts.ConnectorKind, blocked int, errCode string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lastSyncAt == nil {
		r.lastSyncAt = make(map[contracts.ConnectorKind]time.Time)
	}
	if r.lastErrorCode == nil {
		r.lastErrorCode = make(map[contracts.ConnectorKind]string)
	}
	if r.blockedSecrets == nil {
		r.blockedSecrets = make(map[contracts.ConnectorKind]int)
	}
	r.lastSyncAt[kind] = time.Now().UTC()
	r.lastErrorCode[kind] = errCode
	r.blockedSecrets[kind] += blocked
}

// TriggerConnectorIngestArgs schedules a deduplicated read-only trigger ingest for OWA or A-Chat.
type TriggerConnectorIngestArgs struct {
	Trigger contracts.ConnectorIngestTrigger `json:"trigger" river:"unique"`
}

func (TriggerConnectorIngestArgs) Kind() string { return "connector_trigger_ingest" }

func (TriggerConnectorIngestArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 3,
		UniqueOpts: river.UniqueOpts{
			ByArgs:   true,
			ByPeriod: 30 * time.Second,
		},
	}
}

// ConnectorIngestSummary reports the outcome of one read-only trigger ingest run.
type ConnectorIngestSummary struct {
	ProposalsCreated int
	BlockedSecrets   int
}

// TriggerConnectorIngestWorker executes read-only OWA/A-Chat trigger ingestion into /proposals.
type TriggerConnectorIngestWorker struct {
	river.WorkerDefaults[TriggerConnectorIngestArgs]
	Repo    store.Repository
	Scanner *security.Scanner
	Runtime *ConnectorRuntime
}

func (w *TriggerConnectorIngestWorker) Work(ctx context.Context, job *river.Job[TriggerConnectorIngestArgs]) error {
	_, err := RunConnectorTriggerIngest(ctx, w.Repo, w.Scanner, w.Runtime, job.Args.Trigger)
	return err
}

// RunConnectorTriggerIngest fetches targeted items in read-only mode, applies fail-closed secret
// scanning and PII masking, and creates proposals (never writing directly to viking://resources/).
func RunConnectorTriggerIngest(
	ctx context.Context,
	repo store.Repository,
	scanner *security.Scanner,
	rt *ConnectorRuntime,
	trigger contracts.ConnectorIngestTrigger,
) (*ConnectorIngestSummary, error) {
	if scanner == nil {
		rt.recordRun(trigger.Kind, 0, "scanner_unavailable")
		return nil, errors.New("secret scanner unavailable")
	}
	if repo == nil {
		return nil, errors.New("repository unavailable")
	}
	if rt == nil {
		return nil, errors.New("connector runtime unavailable")
	}

	type normalizedItem struct {
		externalKey string
		title       string
		markdown    string
	}
	var items []normalizedItem

	switch trigger.Kind {
	case contracts.ConnectorKindOWA:
		fetched, err := owa.ServerTriggerIngest(ctx, rt.OWA, owa.ServerTrigger{
			TargetIDs: trigger.TargetIDs,
			Since:     trigger.Since,
			MaxItems:  trigger.MaxItems,
		})
		if err != nil {
			rt.recordRun(trigger.Kind, 0, "fetch_failed")
			return nil, err
		}
		for _, it := range fetched {
			items = append(items, normalizedItem{
				externalKey: it.ExternalKey,
				title:       "[OWA] " + it.Subject,
				markdown:    it.Markdown,
			})
		}
	case contracts.ConnectorKindAChat:
		fetched, err := achat.ServerTriggerIngest(ctx, rt.AChat, achat.ServerTrigger{
			TargetIDs: trigger.TargetIDs,
			Since:     trigger.Since,
			MaxItems:  trigger.MaxItems,
		})
		if err != nil {
			rt.recordRun(trigger.Kind, 0, "fetch_failed")
			return nil, err
		}
		for _, it := range fetched {
			items = append(items, normalizedItem{
				externalKey: it.ExternalKey,
				title:       "[A-Chat] " + it.Title,
				markdown:    it.Markdown,
			})
		}
	case connectorKindJira:
		fetched, err := jira.ServerTriggerIngest(ctx, rt.Jira, jira.ServerTrigger{
			TargetIDs: trigger.TargetIDs,
			MaxItems:  trigger.MaxItems,
		})
		if err != nil {
			rt.recordRun(trigger.Kind, 0, "fetch_failed")
			return nil, err
		}
		for _, it := range fetched {
			items = append(items, normalizedItem{
				externalKey: it.ExternalKey,
				title:       "[Jira] " + it.TicketKey + ": " + it.Summary,
				markdown:    it.Markdown,
			})
		}
	default:
		return nil, fmt.Errorf("unsupported connector kind %q", trigger.Kind)
	}

	authorID := strings.TrimSpace(trigger.ActorID)
	if authorID == "" {
		authorID = "system:connector-" + string(trigger.Kind)
	}

	summary := &ConnectorIngestSummary{}
	for _, it := range items {
		cleanTitle, titleFindings := scanner.SanitizeForIngestion(it.title)
		if len(titleFindings) > 0 {
			summary.BlockedSecrets++
			_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    authorID,
				AgentKind:  "connector",
				SessionID:  string(trigger.Kind),
				Phase:      contracts.PhaseSpec,
				HookEvent:  "connector.ingest",
				Decision:   "deny",
				Reason:     fmt.Sprintf("secret blocked (%s)", titleFindings[0].RuleID),
				FilePath:   it.externalKey,
			}})
			continue
		}
		cleanTitle = security.RedactPII(cleanTitle)
		sanitized, findings := scanner.SanitizeForIngestion(it.markdown)
		if len(findings) > 0 {
			summary.BlockedSecrets++
			_ = repo.InsertAuditEvents(ctx, []contracts.AuditEvent{{
				OccurredAt: time.Now().UTC(),
				ActorID:    authorID,
				AgentKind:  "connector",
				SessionID:  string(trigger.Kind),
				Phase:      contracts.PhaseSpec,
				HookEvent:  "connector.ingest",
				Decision:   "deny",
				Reason:     fmt.Sprintf("secret blocked (%s)", findings[0].RuleID),
				FilePath:   it.externalKey,
			}})
			continue
		}

		var taskArgs []string
		if tid := strings.TrimSpace(trigger.TaskID); tid != "" {
			taskArgs = append(taskArgs, tid)
		}
		if _, err := repo.CreateProposal(ctx, "", authorID, contracts.ProposalNote, cleanTitle, sanitized, taskArgs...); err != nil {
			rt.recordRun(trigger.Kind, summary.BlockedSecrets, "proposal_create_failed")
			return summary, err
		}
		summary.ProposalsCreated++
	}

	rt.recordRun(trigger.Kind, summary.BlockedSecrets, "")
	return summary, nil
}

// SendConnectorNotificationArgs schedules a deduplicated outbound L1-L3 notification.
type SendConnectorNotificationArgs struct {
	IdempotencyKey string                      `json:"idempotency_key" river:"unique"`
	Event          contracts.NotificationEvent `json:"event"`
}

func (SendConnectorNotificationArgs) Kind() string { return "connector_send_notification" }

func (SendConnectorNotificationArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs:   true,
			ByPeriod: 5 * time.Minute,
		},
	}
}

// SendConnectorNotificationWorker delivers deduplicated L1-L3 notifications via notify.Dispatcher.
type SendConnectorNotificationWorker struct {
	river.WorkerDefaults[SendConnectorNotificationArgs]
	Dispatcher *notify.Dispatcher
}

func (w *SendConnectorNotificationWorker) Work(ctx context.Context, job *river.Job[SendConnectorNotificationArgs]) error {
	if w.Dispatcher == nil {
		return nil
	}
	err := w.Dispatcher.Dispatch(ctx, job.Args.Event)
	if errors.Is(err, notify.ErrSecretBlocked) {
		// Fail-closed permanent block: do not retry leaking payload.
		return nil
	}
	return err
}
