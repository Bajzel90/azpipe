package tui

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"azpipe/internal/azuredevops"

	tea "github.com/charmbracelet/bubbletea"
)

func (m model) handleRuns(msg runsMsg) (tea.Model, tea.Cmd) {
	if len(m.pipelines) == 0 || m.pipelines[m.selectedPipeline].ID != msg.pipelineID {
		m.liveBusy = false
		return m, nil
	}
	if msg.err != nil {
		m.err = msg.err.Error()
		m.diagnostic(m.err)
		m.refreshing = false
		m.liveBusy = false
		return m, nil
	}
	m.err = ""
	selectedRunID := 0
	if m.selectedRun >= 0 && m.selectedRun < len(m.runs) {
		selectedRunID = m.runs[m.selectedRun].ID
	}
	m.runs = msg.items
	m.diagnostic(fmt.Sprintf("Runs loaded for pipeline %d: %d", msg.pipelineID, len(msg.items)))
	if len(m.runs) == 0 {
		if m.refreshing {
			m.refreshing = false
			m.lastRefresh = time.Now()
		}
		m.selectRun(0)
		return m, nil
	}
	found := false
	if selectedRunID != 0 {
		for i, r := range m.runs {
			if r.ID == selectedRunID {
				m.selectedRun = i
				found = true
				break
			}
		}
	}
	if !found {
		visible := m.visibleRuns()
		index := 0
		if len(visible) > 0 {
			index = visible[0]
		}
		m.selectRun(index)
	}

	return m, m.fetchRecords()
}

func (m model) handleRecords(msg recordsMsg) (tea.Model, tea.Cmd) {
	if len(m.runs) == 0 || m.runs[m.selectedRun].ID != msg.runID {
		m.liveBusy = false
		return m, nil
	}
	if msg.err != nil {
		m.err = msg.err.Error()
		m.diagnostic(m.err)
		m.refreshing = false
		m.liveBusy = false
		return m, nil
	}
	m.err = ""
	// Preserve the selected timeline record by its stable ID, not its index.
	selectedID := ""
	previouslyCompleted := false
	previousIndex := m.selectedRecord
	if previousIndex >= 0 && previousIndex < len(m.records) {
		previouslyCompleted = strings.EqualFold(m.records[previousIndex].State, "completed")
	}
	if previousIndex >= 0 && previousIndex < len(m.records) {
		selectedID = m.records[previousIndex].ID
	}
	records := make([]azuredevops.Record, 0, len(msg.items))
	for _, r := range msg.items {
		if r.Type == "Stage" || r.Type == "Job" || r.Type == "Task" {
			records = append(records, r)
		}
	}
	m.records, _ = timelineTree(records)
	m.diagnostic(fmt.Sprintf("Timeline loaded for run %d: %d records", msg.runID, len(m.records)))
	streamCmd := m.startStream(msg.runID)
	if len(m.records) == 0 {
		m.selectedRecord = 0
		m.setLog("")
		m.liveBusy = false
		if m.refreshing {
			m.refreshing = false
			m.lastRefresh = time.Now()
		}
		return m, streamCmd
	}
	selectedFound := false
	if selectedID != "" {
		for i, r := range m.records {
			if r.ID == selectedID {
				m.selectedRecord = i
				selectedFound = true
				break
			}
		}
	}
	if !selectedFound {
		// On first load select the first matching record, otherwise the closest
		// available index if the previously selected record disappeared.
		visible := m.visibleRecords()
		if len(visible) > 0 {
			m.selectedRecord = visible[0]
			if selectedID != "" {
				m.selectedRecord = visible[len(visible)-1]
				for _, i := range visible {
					if i >= previousIndex {
						m.selectedRecord = i
						break
					}
				}
			}
		} else {
			m.selectedRecord = 0
		}
		// Only initial selection prefers a task with a log.
		if selectedID == "" && m.searches[2] == "" && m.records[m.selectedRecord].Log == nil {
			for i, r := range m.records {
				if r.Log != nil {
					m.selectedRecord = i
					break
				}
			}
		}
	}
	if m.refreshing {
		m.refreshing = false
		m.lastRefresh = time.Now()
	}
	if len(m.records) == 0 || m.records[m.selectedRecord].Log == nil {
		// The selected task may still be running with no log.id in timeline.
		// Poll again instead of waiting for task completion.
		m.liveBusy = false
	}
	selected := m.records[m.selectedRecord]
	if selected.Type != "Task" {
		m.setLog(m.parentLogText())
		return m, tea.Batch(m.fetchParentLogs(), streamCmd)
	}
	if selected.Type == "Task" && strings.EqualFold(selected.State, "inProgress") {
		m.displayStreamText()
		return m, streamCmd
	}
	if selected.Log != nil && strings.EqualFold(selected.State, "completed") && (!previouslyCompleted || m.logRunID != msg.runID || m.logID != selected.Log.ID) {
		m.setLog("")
		return m, tea.Batch(m.fetchLog(), streamCmd)
	}
	return m, streamCmd
}

func (m model) handleStream(msg streamMsg) (tea.Model, tea.Cmd) {
	if msg.runID != m.streamRunID || msg.generation != m.streamGeneration {
		return m, nil
	}
	if msg.err != nil {
		m.diagnostic("SignalR disconnected: " + msg.err.Error())
		m.streamCancel = nil
		m.streamRunID = 0
		m.streamEvents = nil
		m.streamReconnectAt = time.Now().Add(3 * time.Second)
		return m, nil
	}
	id := msg.lines.StepRecordID
	if id != "" {
		if m.streamBuffers == nil {
			m.streamBuffers = make(map[string]string)
		}
		previous := m.streamBuffers[id]
		chunk := strings.Join(msg.lines.Lines, "\n")
		if previous != "" && !strings.HasSuffix(previous, "\n") {
			previous += "\n"
		}
		m.streamBuffers[id] = boundedLiveLog(previous + chunk)
		m.displayStreamText()
	}
	return m, m.waitStream()
}

func (m model) handleStreamTimeline(msg streamTimelineMsg) (tea.Model, tea.Cmd) {
	if msg.runID != m.streamRunID || msg.generation != m.streamGeneration {
		return m, nil
	}
	return m, tea.Batch(m.fetchRecords(), m.waitStream())
}

func (m model) handleParentLogs(msg parentLogsMsg) (tea.Model, tea.Cmd) {
	if m.logCache == nil {
		m.logCache = make(map[logKey]string)
	}
	maps.Copy(m.logCache, msg.logs)
	if msg.err != nil {
		m.err = "Stage logs: " + msg.err.Error()
		m.diagnostic(m.err)
	}
	if len(m.runs) > 0 && m.selectedRun < len(m.runs) && m.runs[m.selectedRun].ID == msg.runID && len(m.records) > 0 && m.selectedRecord < len(m.records) && m.records[m.selectedRecord].ID == msg.recordID {
		m.setLog(m.parentLogText())
	}
	return m, nil
}

func (m model) handleLog(msg logMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err.Error()
		m.diagnostic("Stage log: " + m.err)
		m.liveBusy = false
		return m, nil
	}
	if m.logCache == nil {
		m.logCache = make(map[logKey]string)
	}
	m.logCache[logKey{msg.runID, msg.logID}] = msg.text
	m.diagnostic(fmt.Sprintf("Stage log loaded: run %d, log %d (%d bytes)", msg.runID, msg.logID, len(msg.text)))
	// A response for a task that is no longer selected must not replace the viewport.
	if len(m.runs) == 0 || m.selectedRun >= len(m.runs) || m.runs[m.selectedRun].ID != msg.runID || len(m.records) == 0 || m.selectedRecord >= len(m.records) || m.records[m.selectedRecord].Log == nil || m.records[m.selectedRecord].Log.ID != msg.logID {
		m.liveBusy = false
		return m, nil
	}
	m.err = ""
	m.logRunID = msg.runID
	m.logID = msg.logID
	if m.logText != msg.text {
		atBottom := m.viewport.AtBottom()
		m.logText = msg.text
		m.refreshLogViewAtBottom(atBottom)
	}
	m.liveBusy = false
	return m, nil
}
