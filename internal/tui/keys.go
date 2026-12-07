package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.presetMode == presetModeQueueing {
		return m, nil
	}
	if m.presetMode != presetModeClosed {
		return m.presetKeys(msg)
	}
	if m.showHelp {
		switch m.keys.resolve("help", msg.String()) {
		case "?", "esc", "enter", "q":
			m.showHelp = false
		}
		return m, nil
	}
	if m.searching {
		query := m.searches[m.focus]
		switch m.keys.resolve("search", msg.String()) {
		case "enter":
			m.searching = false
			return m, nil
		case "esc":
			m.searching = false
			m.searches[m.focus] = ""
			return m.applySearch()
		case "backspace", "ctrl+h":
			chars := []rune(query)
			if len(chars) > 0 {
				query = string(chars[:len(chars)-1])
			}
		case "ctrl+u":
			query = ""
		default:
			if len(msg.Runes) > 0 && !msg.Alt {
				query += string(msg.Runes)
			} else {
				return m, nil
			}
		}
		m.searches[m.focus] = query
		return m.applySearch()
	}
	key := m.globalKey(msg)
	if m.focus == 1 {
		switch m.keys.resolve("runs", msg.String()) {
		case "c":
			key = "c"
		case "r":
			key = "r"
		}
	} else if m.focus == 2 && m.keys.resolve("stages", msg.String()) == "c" {
		key = "c"
	}
	switch key {
	case "1", "2", "3", "4":
		m.focus = int(m.globalKey(msg)[0] - '1')
	case "[", "]":
		if m.focus == 1 {
			m.runDetailsView = !m.runDetailsView
			return m, nil
		}
		if m.focus == 2 {
			m.stageDetails = !m.stageDetails
			return m, nil
		}
		if m.focus == 3 {
			m.changeRightView()
			return m, nil
		}
	case "/":
		m.searching = true
		return m, nil
	case "esc":
		if m.searches[m.focus] != "" {
			m.searches[m.focus] = ""
			return m.applySearch()
		}
		return m, nil
	case "p":
		if len(m.presets) == 0 {
			m.err = "No presets configured in ~/.config/azpipe/config.yaml"
			return m, nil
		}
		m.presetMode = presetModeSearch
		m.presetQuery = ""
		m.presetSelected = 0
		return m, nil
	case "?":
		m.showHelp = true
		return m, nil
	case "q", "ctrl+c":
		m.stopStream()
		return m, tea.Quit
	case "tab":
		m.focus = (m.focus + 1) % 4
	case "shift+tab":
		m.focus = (m.focus + 3) % 4
	case "j", "down":
		switch m.focus {
		case 0:
			if m.selectedPipeline+1 < len(m.pipelines) {
				m.selectedPipeline++
				m.resetPipelineContext()
				return m, m.fetchRuns()
			}
		case 1:
			if next := stepIndex(m.visibleRuns(), m.selectedRun, 1); next != m.selectedRun {
				m.selectRun(next)
				return m, m.fetchRecords()
			}
		case 2:
			if next := stepIndex(m.visibleRecords(), m.selectedRecord, 1); next != m.selectedRecord {
				m.selectedRecord = next
				m.setLog("")
				return m, m.fetchLog()
			}
		case 3:
			m.viewport.LineDown(1)
		}
	case "k", "up":
		switch m.focus {
		case 0:
			if m.selectedPipeline > 0 {
				m.selectedPipeline--
				m.resetPipelineContext()
				return m, m.fetchRuns()
			}
		case 1:
			if next := stepIndex(m.visibleRuns(), m.selectedRun, -1); next != m.selectedRun {
				m.selectRun(next)
				return m, m.fetchRecords()
			}
		case 2:
			if next := stepIndex(m.visibleRecords(), m.selectedRecord, -1); next != m.selectedRecord {
				m.selectedRecord = next
				m.setLog("")
				return m, m.fetchLog()
			}
		case 3:
			m.viewport.LineUp(1)
		}
	case "enter":
		switch m.focus {
		case 0:
			return m, m.fetchRuns()
		case 1:
			return m, m.fetchRecords()
		case 2:
			return m, m.fetchLog()
		}
	case "o":
		if cmd := m.openAzureWeb(); cmd != nil {
			return m, cmd
		}
	case "e":
		if m.focus == 2 && !m.exporting {
			if cmd := m.exportLogs(); cmd != nil {
				m.exporting = true
				return m, cmd
			}
		}
	case "c":
		if m.focus == 1 && m.selectedRun >= 0 && m.selectedRun < len(m.runs) {
			run := m.runs[m.selectedRun]
			if !strings.EqualFold(run.Status, "completed") && !strings.EqualFold(run.Status, "cancelling") {
				m.cancelStageTarget = &stageCancelTarget{runID: run.ID}
				m.cancelStageError = ""
			}
			return m, nil
		}
		if m.focus == 2 && m.selectedRecord >= 0 && m.selectedRecord < len(m.records) && m.selectedRun >= 0 && m.selectedRun < len(m.runs) {
			record := m.records[m.selectedRecord]
			if record.Type == "Stage" && !strings.EqualFold(record.State, "completed") && !strings.EqualFold(record.Result, "canceled") && !strings.EqualFold(record.Result, "skipped") {
				if record.Identifier == "" {
					m.err = "Stage reference name unavailable; cancellation not sent"
					return m, nil
				}
				m.cancelStageTarget = &stageCancelTarget{runID: m.runs[m.selectedRun].ID, refName: record.Identifier, name: record.Name}
				m.cancelStageError = ""
				return m, nil
			}
		}
	case "r":
		if m.focus == 1 && len(m.runs) > 0 && m.selectedRun >= 0 && m.selectedRun < len(m.runs) {
			m.rerunLoading = true
			m.rerunRequestID++
			m.rerunError = ""
			m.rerunSourceID = m.runs[m.selectedRun].ID
			return m, m.loadRerun()
		}
		return m, nil
	case "ctrl+r":
		m.diagnostic("Manual refresh requested")
		if m.refreshing || m.liveBusy {
			return m, nil
		}
		m.refreshing = true
		return m, m.fetchPipelines()
	case "a":
		m.autoRefresh = !m.autoRefresh
		m.diagnostic(fmt.Sprintf("Auto refresh: %t", m.autoRefresh))
		return m, nil
	case "f":
		// Prefer an active task; if none exists, jump to the first failed task.
		target := -1
		for i, r := range m.records {
			if r.Type == "Task" && strings.EqualFold(r.State, "inProgress") {
				target = i
				break
			}
		}
		if target < 0 {
			for i, r := range m.records {
				if r.Type == "Task" && strings.EqualFold(r.Result, "failed") {
					target = i
					break
				}
			}
		}
		if target >= 0 {
			m.searches[2] = ""
			m.selectedRecord = target
			m.focus = 2
			m.setLog("")
			return m, m.fetchLog()
		}
		return m, nil
	case "g":
		if m.focus == 3 {
			m.viewport.GotoTop()
		}
	case "G":
		if m.focus == 3 {
			m.viewport.GotoBottom()
		}
	}
	return m, nil
}
