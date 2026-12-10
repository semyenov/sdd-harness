package api

import (
	"sort"
	"time"

	"github.com/sdd-harness/sdd-harness/internal/store"
)

type orderedThreadMsg struct {
	msg   store.TaskMessage
	depth int
}

type threadTimelineBlock struct {
	kind   string // "checkpoint" or "message"
	sortAt time.Time
	sortID string
	items  []threadTimelineItemView
}

func buildThreadTimeline(viewFilter string, taskPages []threadTaskPageView, pageTimes []time.Time, msgViews []threadMessageView, msgTimes []time.Time) []threadTimelineItemView {
	includePages := viewFilter != "messages"
	includeAllMessages := viewFilter != "docs"
	includeDecisionNotesOnly := viewFilter == "docs"

	var blocks []threadTimelineBlock
	if includePages {
		for i := range taskPages {
			p := taskPages[i]
			var ts time.Time
			if i < len(pageTimes) {
				ts = pageTimes[i]
			}
			blocks = append(blocks, threadTimelineBlock{
				kind:   "checkpoint",
				sortAt: ts,
				sortID: p.ID,
				items: []threadTimelineItemView{{
					Kind: "checkpoint",
					Page: &p,
				}},
			})
		}
	}

	if includeAllMessages {
		for i := 0; i < len(msgViews); {
			m := msgViews[i]
			var ts time.Time
			if i < len(msgTimes) {
				ts = msgTimes[i]
			}
			block := threadTimelineBlock{
				kind:   "message",
				sortAt: ts,
				sortID: m.ID,
				items: []threadTimelineItemView{{
					Kind:    "message",
					Message: &m,
				}},
			}
			i++
			for i < len(msgViews) && msgViews[i].Depth > 0 {
				child := msgViews[i]
				block.items = append(block.items, threadTimelineItemView{
					Kind:    "message",
					Message: &child,
				})
				i++
			}
			blocks = append(blocks, block)
		}
	} else if includeDecisionNotesOnly {
		for i := range msgViews {
			if msgViews[i].Kind != store.TaskMessageKindDecisionNote {
				continue
			}
			m := msgViews[i]
			var ts time.Time
			if i < len(msgTimes) {
				ts = msgTimes[i]
			}
			blocks = append(blocks, threadTimelineBlock{
				kind:   "message",
				sortAt: ts,
				sortID: m.ID,
				items: []threadTimelineItemView{{
					Kind:    "message",
					Message: &m,
				}},
			})
		}
	}

	sort.SliceStable(blocks, func(i, j int) bool {
		if !blocks[i].sortAt.Equal(blocks[j].sortAt) {
			return blocks[i].sortAt.Before(blocks[j].sortAt)
		}
		if blocks[i].kind != blocks[j].kind {
			return blocks[i].kind == "checkpoint"
		}
		return blocks[i].sortID < blocks[j].sortID
	})

	out := make([]threadTimelineItemView, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, b.items...)
	}
	return out
}

func orderThreadMessagesTree(msgs []store.TaskMessage) []orderedThreadMsg {
	byID := make(map[string]store.TaskMessage, len(msgs))
	children := make(map[string][]store.TaskMessage)
	var roots []store.TaskMessage
	for _, m := range msgs {
		byID[m.ID] = m
	}
	for _, m := range msgs {
		if m.ParentID != "" {
			if _, ok := byID[m.ParentID]; ok {
				children[m.ParentID] = append(children[m.ParentID], m)
				continue
			}
		}
		roots = append(roots, m)
	}
	var out []orderedThreadMsg
	visited := make(map[string]bool, len(msgs))
	var walk func(list []store.TaskMessage, depth int)
	walk = func(list []store.TaskMessage, depth int) {
		if depth > 4 {
			depth = 4
		}
		for _, m := range list {
			if visited[m.ID] {
				continue
			}
			visited[m.ID] = true
			out = append(out, orderedThreadMsg{msg: m, depth: depth})
			if ch := children[m.ID]; len(ch) > 0 {
				walk(ch, depth+1)
			}
		}
	}
	walk(roots, 0)
	for _, m := range msgs {
		if !visited[m.ID] {
			out = append(out, orderedThreadMsg{msg: m, depth: 0})
		}
	}
	return out
}
