package api

import "strings"

type nextActionInput struct {
	TaskPath        string
	WaitingPagePath string
	HasOpenHandoff  bool
	HandoffPath     string
	HasConflict     bool
}

type nextActionView struct {
	Kind  string // "review", "handoff", "conflict"
	Tone  string // "warn", "danger"
	Label string
	Href  string
}

func resolveNextAction(in nextActionInput) *nextActionView {
	if p := strings.TrimSpace(in.WaitingPagePath); p != "" {
		return &nextActionView{
			Kind:  "review",
			Tone:  "warn",
			Label: "Ждет ревью -> открыть чекпоинт",
			Href:  p,
		}
	}
	if in.HasOpenHandoff {
		href := strings.TrimSpace(in.HandoffPath)
		if href == "" {
			if tp := strings.TrimSpace(in.TaskPath); tp != "" {
				href = tp + "#task-handoffs"
			} else {
				href = "#task-handoffs"
			}
		}
		return &nextActionView{
			Kind:  "handoff",
			Tone:  "warn",
			Label: "Ждет принятия -> открыть передачу",
			Href:  href,
		}
	}
	if in.HasConflict {
		if tp := strings.TrimSpace(in.TaskPath); tp != "" {
			return &nextActionView{
				Kind:  "conflict",
				Tone:  "danger",
				Label: "Конфликт файлов -> открыть задачу",
				Href:  tp,
			}
		}
	}
	return nil
}
