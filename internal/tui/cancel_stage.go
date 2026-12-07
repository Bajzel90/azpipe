package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type stageCancelTarget struct {
	runID         int
	refName, name string
}
type stageCanceledMsg struct {
	runID   int
	refName string
	err     error
}

func (m model) cancelStagePopup() string {
	target := m.cancelStageTarget
	lines := []string{fmt.Sprintf("Cancel %s in run #%d?", func() string {
		if target.refName == "" {
			return "entire run"
		}
		return "stage " + target.name
	}(), target.runID)}
	if m.cancelStageBusy {
		lines = append(lines, "Canceling...")
	} else {
		lines = append(lines, m.keys.label("cancelDialog", "confirm")+": confirm  "+m.keys.label("cancelDialog", "cancel")+": back")
	}
	if m.cancelStageError != "" {
		lines = append(lines, "Error: "+m.cancelStageError)
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2).Background(lipgloss.Color("235")).Foreground(lipgloss.Color("15")).Render(strings.Join(lines, "\n"))
}

func (m model) cancelStageKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.cancelStageBusy {
		return m, nil
	}
	switch m.keys.resolve("cancelDialog", msg.String()) {
	case "esc":
		m.cancelStageTarget = nil
		m.cancelStageError = ""
	case "enter":
		target := *m.cancelStageTarget
		m.cancelStageBusy = true
		m.cancelStageError = ""
		api := m.api
		return m, func() tea.Msg {
			return stageCanceledMsg{runID: target.runID, refName: target.refName, err: func() error {
				if target.refName == "" {
					return api.CancelRun(target.runID)
				}
				return api.CancelStage(target.runID, target.refName)
			}()}
		}
	}
	return m, nil
}
