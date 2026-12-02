package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

var searchZones = []string{"all", "confirmed", "team"}

func (a *App) currentSearchZone() string {
	return searchZones[a.searchZone%len(searchZones)]
}

func (a *App) updateSearchInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	if km, ok := msg.(tea.KeyPressMsg); ok {
		switch km.String() {
		case "esc":
			a.searchFocused = false
			a.searchInput.Blur()
			return a, nil
		case "enter":
			a.searchFocused = false
			a.searchInput.Blur()
			q := strings.TrimSpace(a.searchInput.Value())
			if q == "" {
				return a, nil
			}
			return a, a.cmdSearch(q)
		}
	}
	var cmd tea.Cmd
	a.searchInput, cmd = a.searchInput.Update(msg)
	return a, cmd
}

func (a *App) handleSearchKey(km tea.KeyPressMsg) tea.Cmd {
	switch {
	case km.String() == "s":
		a.searchSub = 1 - a.searchSub
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.SearchBar):
		a.searchSub = 0
		a.searchFocused = true
		return a.searchInput.Focus()
	case key.Matches(km, a.keys.ZoneCycle):
		if a.searchSub == 0 {
			a.searchZone = (a.searchZone + 1) % len(searchZones)
			if q := strings.TrimSpace(a.searchInput.Value()); q != "" && a.online {
				return a.cmdSearch(q)
			}
			return nil
		}
	case key.Matches(km, a.keys.Up):
		if a.searchSub == 0 && a.searchCursor > 0 {
			a.searchCursor--
		} else if a.searchSub == 1 && a.sourceCursor > 0 {
			a.sourceCursor--
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Down):
		if a.searchSub == 0 && a.searchCursor < len(a.searchHits)-1 {
			a.searchCursor++
		} else if a.searchSub == 1 && a.sourceCursor < len(a.sources)-1 {
			a.sourceCursor++
		}
		a.syncDetailContent()
		return nil
	case key.Matches(km, a.keys.Select):
		if a.searchSub == 0 {
			q := strings.TrimSpace(a.searchInput.Value())
			if q != "" {
				return a.cmdSearch(q)
			}
			a.searchFocused = true
			return a.searchInput.Focus()
		}
		return nil
	case key.Matches(km, a.keys.SyncOne):
		if !a.canMutate() {
			a.setToast(ToastKindError, "Source sync unavailable for viewer or offline mode")
			return nil
		}
		if len(a.sources) == 0 {
			a.setToast(ToastKindError, "No source selected")
			return nil
		}
		src := a.sources[clampIdx(a.sourceCursor, len(a.sources))]
		return a.cmdSyncSources(src.Name, false)
	case key.Matches(km, a.keys.SyncAll):
		if !a.canMutate() {
			a.setToast(ToastKindError, "Source sync unavailable for viewer or offline mode")
			return nil
		}
		return a.cmdSyncSources("", false)
	case key.Matches(km, a.keys.Republish):
		if !a.canMutate() {
			a.setToast(ToastKindError, "OpenViking republish unavailable for viewer or offline mode")
			return nil
		}
		return a.openRepublishOVModal()
	}
	return nil
}

func (a *App) renderSearchTab(bodyH int) string {
	a.searchInput.SetWidth(max(24, a.width-38))
	modePill := a.theme.BadgeInfo.Render("Mode: Search")
	if a.searchSub == 1 {
		modePill = a.theme.BadgeInfo.Render("Mode: Sources")
	}
	zonePill := a.theme.BadgeOK.Render("zone:" + a.currentSearchZone())
	topBar := a.theme.HeaderBar.Width(a.width).Render(fmt.Sprintf("%s | %s | / %s", modePill, zonePill, a.searchInput.View()))
	innerH := max(5, bodyH-2)

	var masterTitle, masterBody, detailTitle string
	if a.searchSub == 0 {
		masterTitle = fmt.Sprintf("Search Results (%d) [s: Sources]", len(a.searchHits))
		if !a.online {
			masterBody = a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.searchHits) == 0 {
			masterBody = a.theme.MutedText.Render("Press / to type a query (e.g. ticket ID or Russian/English terms) and Enter to search.")
		} else {
			var rows []string
			for i, h := range a.searchHits {
				line := fmt.Sprintf("[%-9s] %s (%.1f)", h.Zone, truncateStr(h.Title, 24), h.Score)
				if i == a.searchCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.searchCursor, max(2, innerH-4))
		}
		detailTitle = "Snippet & Provenance"
	} else {
		syncHint := "S sync | A sync all | R republish"
		if !a.canMutate() {
			syncHint = "read-only"
		}
		masterTitle = fmt.Sprintf("Registered Sources (%d) [s: Search | %s]", len(a.sources), syncHint)
		if !a.online {
			masterBody = a.theme.BadgeWarn.Render("Control-plane offline")
		} else if len(a.sources) == 0 {
			masterBody = a.theme.MutedText.Render("No Git or Confluence sources registered.")
		} else {
			var rows []string
			for i, s := range a.sources {
				st := "ON"
				if !s.Enabled {
					st = "OFF"
				}
				if s.LastError != "" {
					st = "ERR"
				}
				line := fmt.Sprintf("%-16s %-13s %-3s", truncateStr(s.Name, 16), truncateStr(s.Kind, 13), st)
				if i == a.sourceCursor {
					rows = append(rows, a.theme.SelectedRow.Render("> "+line))
				} else {
					rows = append(rows, a.theme.Row.Render("  "+line))
				}
			}
			masterBody = renderWindowedRows(rows, a.sourceCursor, max(2, innerH-4))
		}
		detailTitle = "Source Sync Status"
	}
	return topBar + "\n" + a.renderSplitPanes(masterTitle, masterBody, detailTitle, innerH)
}

func (a *App) searchDetailContent() string {
	w := a.detailWidth()
	if a.searchSub == 0 {
		if len(a.searchHits) == 0 {
			return a.theme.MutedText.Render("Run a search to inspect ranked hits and Glamour-rendered snippets.")
		}
		h := a.searchHits[clampIdx(a.searchCursor, len(a.searchHits))]
		var b strings.Builder
		fmt.Fprintf(&b, "Title:          %s\n", h.Title)
		fmt.Fprintf(&b, "Zone:           %s | Score: %.2f\n", h.Zone, h.Score)
		fmt.Fprintf(&b, "Viking URI:     %s\n", h.VikingURI)
		fmt.Fprintf(&b, "External Key:   %s\n", h.ExternalKey)
		fmt.Fprintf(&b, "Source Version: %s\n", h.SourceVersion)
		fmt.Fprintf(&b, "Blob SHA-256:   %s\n", h.BlobSHA256)
		b.WriteString(strings.Repeat("-", min(60, w)) + "\n")
		b.WriteString(a.md.Render(h.Snippet, w))
		return b.String()
	}

	if len(a.sources) == 0 {
		return a.theme.MutedText.Render("No sources loaded.")
	}
	s := a.sources[clampIdx(a.sourceCursor, len(a.sources))]
	var b strings.Builder
	fmt.Fprintf(&b, "Name:    %s\n", s.Name)
	fmt.Fprintf(&b, "Kind:    %s\n", s.Kind)
	fmt.Fprintf(&b, "Enabled: %v\n", s.Enabled)
	if s.LastSyncedAt != nil {
		fmt.Fprintf(&b, "Synced:  %s\n", s.LastSyncedAt.Format("2006-01-02 15:04:05Z"))
	} else {
		b.WriteString("Synced:  never\n")
	}
	if s.LastError != "" {
		fmt.Fprintf(&b, "Error:   %s\n", s.LastError)
	}
	return b.String()
}
