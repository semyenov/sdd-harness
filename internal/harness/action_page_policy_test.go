package harness

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/sdd-harness/sdd-harness/internal/contracts"
	"github.com/sdd-harness/sdd-harness/internal/hookwire"
)

func TestPolicyAllowsPureCtxAgentPageAcrossAllPhases(t *testing.T) {
	eng, err := NewPolicyEngine()
	if err != nil {
		t.Fatalf("NewPolicyEngine: %v", err)
	}
	cmds := []string{
		`ctx agent page create --input-file openspec/changes/demo/page.json`,
		`./bin/ctx agent page create --title "Выбор" --body "Текст" --option a:Вариант`,
		`./bin/ctx agent page get --id 882275ae-7ae8-4b04-bf46-44f85c654596`,
		`ctx agent page list --status open`,
		`ctx agent page wait --id 882275ae-7ae8-4b04-bf46-44f85c654596 --timeout 10m`,
	}
	phases := []contracts.SDDPhase{contracts.PhaseSpec, contracts.PhaseImplement, contracts.PhaseReview}
	for _, phase := range phases {
		for _, cmd := range cmds {
			resp := eng.Evaluate(ToolCheckInput{
				Phase:        phase,
				ToolName:     "Bash",
				ToolArgs:     map[string]any{"command": cmd},
				WorktreeRoot: "/tmp/repo",
			})
			if resp.Decision != hookwire.DecisionAllow {
				t.Fatalf("expected allow for %q in phase %s, got %s (%s)", cmd, phase, resp.Decision, resp.Reason)
			}
		}
	}

	// Инъекции и цепочки команд должны блокироваться в фазе spec/review.
	chained := []string{
		`ctx agent page list && rm -rf /`,
		`ctx agent page create --title "$(cat .env)" --body ok --option a:A`,
		`ctx agent page list | tee /tmp/out`,
	}
	for _, cmd := range chained {
		resp := eng.Evaluate(ToolCheckInput{
			Phase:        contracts.PhaseSpec,
			ToolName:     "Bash",
			ToolArgs:     map[string]any{"command": cmd},
			WorktreeRoot: "/tmp/repo",
		})
		if resp.Decision != hookwire.DecisionDeny {
			t.Fatalf("expected deny for chained command %q, got %s", cmd, resp.Decision)
		}
	}
}

func TestDaemonDeliversPageAndDecisionNoticesToBeforeTurnWithoutClobberingDelta(t *testing.T) {
	eng, err := NewEngine(EngineCallbacks{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	wt := t.TempDir()
	eng.RegisterSession(SessionBinding{
		SessionID:    "sess-1",
		ActorID:      "dev-1",
		WorktreeRoot: wt,
		Phase:        contracts.PhaseSpec,
	})
	eng.MarkContextDelta(wt, 5, "Spec updated at rev=3", false)

	d := &Daemon{engine: eng}
	ctx := context.Background()

	if err := d.ApplyEventEffectsDurably(ctx, contracts.Event{
		Seq:      6,
		Kind:     contracts.EventActionPageResponded,
		EntityID: "ffeddf59-766b-49af-a509-7dc04fedbfd1",
		Payload: map[string]any{
			"page_id":      "ffeddf59-766b-49af-a509-7dc04fedbfd1",
			"actor_id":     "dev-1",
			"selected_ids": []any{"remove-web-ui"},
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably action_page.responded: %v", err)
	}

	if err := d.ApplyEventEffectsDurably(ctx, contracts.Event{
		Seq:      7,
		Kind:     contracts.EventWorkflowDecisionRecorded,
		EntityID: "b1005653-f72f-44df-94c8-6d67f917a546",
		Revision: 2,
		Payload: map[string]any{
			"task_id": "b1005653-f72f-44df-94c8-6d67f917a546",
			"action":  "approve",
		},
	}); err != nil {
		t.Fatalf("ApplyEventEffectsDurably workflow.decision_recorded: %v", err)
	}

	turn1 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		CWD:       wt,
		SessionID: "sess-1",
		Prompt:    "продолжай",
	})
	if turn1.Decision != hookwire.DecisionAllow {
		t.Fatalf("expected allow on BeforeTurn, got %+v", turn1)
	}
	for _, want := range []string{
		"Team context updated: Spec updated at rev=3",
		"Action page ffeddf59-766b-49af-a509-7dc04fedbfd1 answered by dev-1 selected=[remove-web-ui]",
		"ctx agent page get --id ffeddf59-766b-49af-a509-7dc04fedbfd1",
		"Workflow decision (approve) recorded for task b1005653-f72f-44df-94c8-6d67f917a546 (rev=2",
	} {
		if !strings.Contains(turn1.InjectContext, want) {
			t.Fatalf("expected %q in BeforeTurn InjectContext:\n%s", want, turn1.InjectContext)
		}
	}

	// Повторный BeforeTurn не дублирует уже доставленные уведомления.
	turn2 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		CWD:       wt,
		SessionID: "sess-1",
		Prompt:    "далее",
	})
	if strings.Contains(turn2.InjectContext, "ffeddf59-766b-49af-a509-7dc04fedbfd1") {
		t.Fatalf("expected notices drained after first BeforeTurn, got:\n%s", turn2.InjectContext)
	}

	// Конкурентный прогон BroadcastNotice + Handle(EventBeforeTurn) под -race + проверка UTF-8 и санитизации.
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = d.ApplyEventEffectsDurably(ctx, contracts.Event{
				Seq:      int64(100 + idx),
				Kind:     contracts.EventActionPageResponded,
				EntityID: fmt.Sprintf("page-%d", idx),
				Payload: map[string]any{
					"page_id":      fmt.Sprintf("page-%d", idx),
					"actor_id":     "dev-1",
					"selected_ids": []string{"вариант\nинъекция", "  "},
				},
			})
		}(i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := eng.Handle(ctx, hookwire.Request{
				Agent:     hookwire.AgentAgy,
				Event:     hookwire.EventBeforeTurn,
				CWD:       wt,
				SessionID: "sess-1",
				Prompt:    "шаг",
			})
			if !utf8.ValidString(resp.InjectContext) {
				t.Errorf("invalid UTF-8 in InjectContext")
			}
		}()
	}
	wg.Wait()

	// Проверка санитизации переносов строк и сохранения свежих уведомлений при >700 рун.
	for i := 0; i < 12; i++ {
		_ = d.ApplyEventEffectsDurably(ctx, contracts.Event{
			Seq:      int64(200 + i),
			Kind:     contracts.EventActionPageResponded,
			EntityID: fmt.Sprintf("кириллица-страница-%02d", i),
			Payload: map[string]any{
				"page_id":      fmt.Sprintf("кириллица-страница-%02d", i),
				"actor_id":     "dev-1",
				"selected_ids": []string{"опция\nперенос"},
			},
		})
	}
	turn3 := eng.Handle(ctx, hookwire.Request{
		Agent:     hookwire.AgentAgy,
		Event:     hookwire.EventBeforeTurn,
		CWD:       wt,
		SessionID: "sess-1",
		Prompt:    "проверить",
	})
	if !utf8.ValidString(turn3.InjectContext) {
		t.Fatalf("expected valid UTF-8 after Cyrillic notice truncation")
	}
	if strings.Contains(turn3.InjectContext, "опция\nперенос") {
		t.Fatalf("expected newline sanitized in selected_ids, got:\n%s", turn3.InjectContext)
	}
	if !strings.Contains(turn3.InjectContext, "кириллица-страница-11") {
		t.Fatalf("expected newest notice preserved after truncation, got:\n%s", turn3.InjectContext)
	}
}
