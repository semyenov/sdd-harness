package contracts

import (
	"fmt"
	"strings"
)

// Supported TrajectoryEvent ActionKind values.
const (
	ActionKindRead   = "read"
	ActionKindSearch = "search"
	ActionKindEdit   = "edit"
	ActionKindTest   = "test"
	ActionKindVerify = "verify"
	ActionKindTool   = "tool"
)

// Supported TrajectoryEvent EffectLabel values.
const (
	EffectLabelOK      = "ok"
	EffectLabelError   = "error"
	EffectLabelBlocked = "blocked"
	EffectLabelNoOp    = "no_op"
)

// Supported AntiPatternFinding Kind values.
const (
	AntiPatternSearchLoop       = "search_loop"
	AntiPatternRereadChurn      = "reread_churn"
	AntiPatternVerificationSkip = "verification_skip"
)

const (
	searchLoopThreshold  = 4
	rereadChurnThreshold = 3
)

// TrajectoryEvent represents a single normalized step in an agent execution trace.
type TrajectoryEvent struct {
	EventID      string `json:"event_id"`
	ActionKind   string `json:"action_kind"`
	Target       string `json:"target,omitempty"`
	EffectLabel  string `json:"effect_label"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// AntiPatternFinding describes a detected deterministic anti-pattern in a trajectory.
type AntiPatternFinding struct {
	Kind     string   `json:"kind"`
	EventIDs []string `json:"event_ids,omitempty"`
	Target   string   `json:"target,omitempty"`
	Count    int      `json:"count"`
	Message  string   `json:"message"`
}

// TrajectoryDiagnosis is the deterministic diagnostic summary of a trajectory.
type TrajectoryDiagnosis struct {
	AntiPatterns     []AntiPatternFinding `json:"anti_patterns,omitempty"`
	RootCauseEventID string               `json:"root_cause_event_id,omitempty"`
	RecoveredErrors  int                  `json:"recovered_errors"`
	UnresolvedErrors int                  `json:"unresolved_errors"`
}

type activeError struct {
	eventID string
	target  string
}

// DiagnoseTrajectory analyzes an ordered sequence of TrajectoryEvents and returns
// deterministic anti-pattern findings and error-lifecycle metrics.
func DiagnoseTrajectory(events []TrajectoryEvent) TrajectoryDiagnosis {
	var diag TrajectoryDiagnosis
	if len(events) == 0 {
		return diag
	}

	var searchStreak []string
	flushSearchStreak := func() {
		if len(searchStreak) >= searchLoopThreshold {
			ids := append([]string(nil), searchStreak...)
			diag.AntiPatterns = append(diag.AntiPatterns, AntiPatternFinding{
				Kind:     AntiPatternSearchLoop,
				EventIDs: ids,
				Count:    len(ids),
				Message:  fmt.Sprintf("%d consecutive search actions without edit or verify", len(ids)),
			})
		}
		searchStreak = searchStreak[:0]
	}

	readByTarget := make(map[string][]string)
	var readTargetOrder []string
	flushRereadTarget := func(target string) {
		ids := readByTarget[target]
		if len(ids) >= rereadChurnThreshold {
			copied := append([]string(nil), ids...)
			diag.AntiPatterns = append(diag.AntiPatterns, AntiPatternFinding{
				Kind:     AntiPatternRereadChurn,
				EventIDs: copied,
				Target:   target,
				Count:    len(copied),
				Message:  fmt.Sprintf("target %q read %d times without intervening edit", target, len(copied)),
			})
		}
		delete(readByTarget, target)
	}

	var (
		hasEdit             bool
		lastEditEventID     string
		lastEditTarget      string
		verifiedAfterEdit   bool
		unresolvedErrors    []activeError
	)

	for _, ev := range events {
		kind := strings.ToLower(strings.TrimSpace(ev.ActionKind))
		effect := strings.ToLower(strings.TrimSpace(ev.EffectLabel))
		target := strings.TrimSpace(ev.Target)
		eventID := strings.TrimSpace(ev.EventID)

		// 1. search_loop tracking
		if kind == ActionKindSearch {
			searchStreak = append(searchStreak, eventID)
		} else {
			flushSearchStreak()
		}

		// 2. reread_churn tracking
		if kind == ActionKindRead && target != "" {
			if _, exists := readByTarget[target]; !exists {
				readTargetOrder = append(readTargetOrder, target)
			}
			readByTarget[target] = append(readByTarget[target], eventID)
		} else if kind == ActionKindEdit && target != "" {
			flushRereadTarget(target)
		}

		// 3. verification_skip tracking
		switch kind {
		case ActionKindEdit:
			hasEdit = true
			lastEditEventID = eventID
			lastEditTarget = target
			verifiedAfterEdit = false
		case ActionKindTest, ActionKindVerify:
			if hasEdit {
				verifiedAfterEdit = true
			}
		}

		// 4. error lifecycle tracking
		if effect == EffectLabelError {
			unresolvedErrors = append(unresolvedErrors, activeError{
				eventID: eventID,
				target:  target,
			})
		} else if (kind == ActionKindTest || kind == ActionKindVerify) && effect == EffectLabelOK {
			if len(unresolvedErrors) > 0 {
				if target == "" {
					diag.RecoveredErrors += len(unresolvedErrors)
					unresolvedErrors = unresolvedErrors[:0]
				} else {
					remaining := unresolvedErrors[:0]
					for _, ae := range unresolvedErrors {
						if ae.target == target {
							diag.RecoveredErrors++
						} else {
							remaining = append(remaining, ae)
						}
					}
					unresolvedErrors = remaining
				}
			}
		}
	}

	// Flush trailing search_loop streak.
	flushSearchStreak()

	// Flush remaining reread_churn targets in deterministic first-seen order.
	seenFlushed := make(map[string]bool, len(readTargetOrder))
	for _, target := range readTargetOrder {
		if seenFlushed[target] {
			continue
		}
		seenFlushed[target] = true
		flushRereadTarget(target)
	}

	// Emit verification_skip if edits were never followed by test or verify.
	if hasEdit && !verifiedAfterEdit {
		diag.AntiPatterns = append(diag.AntiPatterns, AntiPatternFinding{
			Kind:     AntiPatternVerificationSkip,
			EventIDs: []string{lastEditEventID},
			Target:   lastEditTarget,
			Count:    1,
			Message:  "edit was not followed by any test or verify action",
		})
	}

	// Finalize unresolved errors and root cause.
	if len(unresolvedErrors) > 0 {
		diag.UnresolvedErrors = len(unresolvedErrors)
		diag.RootCauseEventID = unresolvedErrors[len(unresolvedErrors)-1].eventID
	}

	return diag
}
