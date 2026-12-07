package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"azpipe/internal/azuredevops"

	tea "github.com/charmbracelet/bubbletea"
)

func (m *model) stopStream() {
	if m.streamCancel != nil {
		m.streamCancel()
		m.streamCancel = nil
	}
	m.streamGeneration++
	m.streamRunID = 0
	m.streamEvents = nil
	m.streamBuffers = make(map[string]string)
	m.streamReconnectAt = time.Time{}
}

func (m *model) startStream(runID int) tea.Cmd {
	if runID == 0 || m.streamRunID == runID {
		return nil
	}
	m.stopStream()
	ctx, cancel := context.WithCancel(context.Background())
	m.streamCancel = cancel
	m.streamRunID = runID
	generation := m.streamGeneration
	events := make(chan tea.Msg, 128)
	m.streamEvents = events
	api := m.api
	go func() {
		defer close(events)
		send := func(message tea.Msg) {
			select {
			case events <- message:
			case <-ctx.Done():
			}
		}
		err := api.StreamBuildWithDiagnostics(ctx, runID, func(lines azuredevops.LiveLines) {
			if lines.BuildID == runID && len(lines.Lines) > 0 {
				send(streamMsg{runID: runID, generation: generation, lines: lines})
			}
		}, func(message string) {
			if message == "Event: builddetailhub.timelineRecordsUpdated" || message == "Event: builddetailhub.buildUpdated" || message == "Event: builddetailhub.buildUpdated2" {
				// Timeline refresh is metadata-only; log content is never polled.
				send(streamTimelineMsg{runID: runID, generation: generation})
			}
		})
		if ctx.Err() == nil {
			send(streamMsg{runID: runID, generation: generation, err: err})
		}
	}()
	return m.waitStream()
}

func (m model) waitStream() tea.Cmd {
	events := m.streamEvents
	if events == nil {
		return nil
	}
	return func() tea.Msg {
		message, ok := <-events
		if !ok {
			return streamRestartMsg{}
		}
		return message
	}
}

func (m model) selectedStreamText() string {
	if len(m.records) == 0 || m.selectedRecord < 0 || m.selectedRecord >= len(m.records) {
		return ""
	}
	record := m.records[m.selectedRecord]
	if record.Type == "Task" {
		return m.streamBuffers[record.ID]
	}
	// Aggregate live logs only for the selected parent, in timeline order.
	_, parents := timelineTree(m.records)
	var output strings.Builder
	for _, rec := range m.records {
		if rec.Type != "Task" {
			continue
		}
		text := m.streamBuffers[rec.ID]
		if text == "" {
			continue
		}
		if isDescendant(parents, rec.ID, record.ID) {
			fmt.Fprintf(&output, "=== Task: %s [%s] ===\n%s\n", rec.Name, rec.Result, text)
		}
	}
	return output.String()
}

func (m *model) displayStreamText() {
	text := m.selectedStreamText()
	if text == "" {
		return
	}
	if len(m.records) > 0 && m.selectedRecord >= 0 && m.selectedRecord < len(m.records) && m.records[m.selectedRecord].Type != "Task" {
		// Completed descendants continue to use their cached full logs.
		text = m.parentLogText() + text
	}
	if text == m.logText {
		return
	}
	follow := m.viewport.AtBottom()
	m.logText = text
	m.refreshLogViewAtBottom(follow)
}

// boundedLiveLog retains the newest 256 KiB of live output for a task.
// Full completed logs remain available through the REST API.
func boundedLiveLog(text string) string {
	const limit = 256 * 1024
	if len(text) <= limit {
		return text
	}
	text = text[len(text)-limit:]
	if cut := strings.IndexByte(text, '\n'); cut >= 0 && cut < len(text)-1 {
		return text[cut+1:]
	}
	return text
}
