package tui

import (
	"fmt"

	"azpipe/internal/config"

	tea "github.com/charmbracelet/bubbletea"
)

type rerunLoadedMsg struct {
	requestID uint64
	draft     config.Preset
	err       error
}

func (m model) loadRerun() tea.Cmd {
	id := m.rerunSourceID
	requestID := m.rerunRequestID
	api := m.api
	return func() tea.Msg {
		msg := rerunLoadedMsg{requestID: requestID}
		pipeline, branch, params, err := api.RunConfiguration(id)
		if err != nil {
			msg.err = err
			return msg
		}
		stages, err := api.PreviewRerunStages(pipeline, branch, params)
		if err != nil {
			msg.err = fmt.Errorf("preview rerun stages: %w", err)
			return msg
		}
		msg.draft = config.Preset{
			Name:       fmt.Sprintf("Rerun #%d", id),
			Pipeline:   pipeline,
			Branch:     branch,
			Parameters: params,
			Stages:     stages,
		}
		// Validate available IDs before requiring the user to select any.
		if err := msg.draft.ValidateStages(); err != nil {
			msg.err = err
			return msg
		}
		// nil means all for configured presets; an empty list means none.
		msg.draft.SelectedStages = []string{}
		return msg
	}
}
