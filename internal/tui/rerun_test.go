package tui

import (
	"testing"

	"azpipe/internal/config"

	tea "github.com/charmbracelet/bubbletea"
)

func TestRerunIgnoresEarlierRequestForSameRun(t *testing.T) {
	m := model{rerunLoading: true, rerunSourceID: 42, rerunRequestID: 2}
	draft := config.Preset{Name: "Rerun #42", Stages: []string{"Dev"}, SelectedStages: []string{}}
	next, _ := m.Update(rerunLoadedMsg{requestID: 1, draft: draft})
	m = next.(model)
	if !m.rerunLoading || m.presetMode != presetModeClosed {
		t.Fatal("stale response changed the active editor")
	}
	next, _ = m.Update(rerunLoadedMsg{requestID: 2, draft: draft})
	m = next.(model)
	if m.rerunLoading || m.presetMode != presetModeEditor || presetStageSelected(m.presetDraft, "Dev") {
		t.Fatal("current response did not open an unselected draft")
	}
}

func TestRerunRequiresExplicitStagesAndProdConfirmation(t *testing.T) {
	m := model{keys: defaultKeymap(), presetSelected: -1, presetMode: presetModeDetails}
	m.presetDraft = config.Preset{Stages: []string{"Dev", "Prod"}, SelectedStages: []string{}}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	next, cmd := m.presetKeys(enter)
	if cmd != nil || next.(model).presetError == "" {
		t.Fatal("empty stage selection was not rejected")
	}
	m.presetDraft.SelectedStages = []string{"Prod"}
	next, cmd = m.presetKeys(enter)
	m = next.(model)
	if cmd != nil || m.presetMode != presetModeConfirmProd {
		t.Fatal("production stage did not require confirmation")
	}
	if _, cmd := m.presetKeys(enter); cmd != nil {
		t.Fatal("blank confirmation queued the run")
	}
	m.presetInput = "RUN-PROD"
	if _, cmd := m.presetKeys(enter); cmd == nil {
		t.Fatal("valid confirmation did not produce a queue command")
	}
}

func TestRerunCancelStageSelectionDoesNotSelectAll(t *testing.T) {
	m := model{keys: defaultKeymap(), presetSelected: -1, presetMode: presetModeStages, presetStageBackup: []string{}}
	m.presetDraft = config.Preset{Stages: []string{"Dev"}, SelectedStages: []string{"Dev"}}
	next, _ := m.presetKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if presetStageSelected(next.(model).presetDraft, "Dev") {
		t.Fatal("cancel restored an implicit all-stage selection")
	}
}
