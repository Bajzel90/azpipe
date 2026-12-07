package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"azpipe/internal/azuredevops"

	tea "github.com/charmbracelet/bubbletea"
)

func (m model) exportLogs() tea.Cmd {
	if len(m.runs) == 0 || len(m.records) == 0 || m.selectedRecord < 0 || m.selectedRecord >= len(m.records) {
		return nil
	}
	run := m.runs[m.selectedRun]
	selected := m.records[m.selectedRecord]
	records := append([]azuredevops.Record(nil), m.records...)
	folder := m.downloadDir
	if folder == "" {
		folder = "./logs"
	}
	api := m.api
	pipeline := m.pipelines[m.selectedPipeline].Name
	return func() tea.Msg {
		path, err := saveRecordLogs(api, folder, pipeline, run, selected, records)
		return exportMsg{path, err}
	}
}

var unsafeFilename = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func saveRecordLogs(api *azuredevops.Client, dir, pipeline string, run azuredevops.Run, selected azuredevops.Record, records []azuredevops.Record) (string, error) {
	// ParentID is authoritative; never export logs from an unrelated stage.
	parent := make(map[string]string, len(records))
	for _, rec := range records {
		parent[rec.ID] = rec.ParentID
	}
	included := func(rec azuredevops.Record) bool {
		if rec.ID == selected.ID {
			return true
		}
		seen := map[string]bool{}
		for id := rec.ParentID; id != "" && !seen[id]; id = parent[id] {
			if id == selected.ID {
				return true
			}
			seen[id] = true
		}
		return false
	}
	var output strings.Builder
	fmt.Fprintf(&output, "Pipeline: %s\nRun: %d\n%s: %s\nStatus: %s\n\n", pipeline, run.ID, selected.Type, selected.Name, selected.Result)
	// Aggregate Job/Stage logs already contain child Task output.
	// Prefer the child logs; keep an aggregate only when no child has a log.
	selectedRecords := make([]azuredevops.Record, 0, len(records))
	for _, rec := range records {
		if included(rec) && rec.Log != nil {
			selectedRecords = append(selectedRecords, rec)
		}
	}
	hasChildLog := make(map[string]bool)
	for _, rec := range selectedRecords {
		seen := map[string]bool{}
		for id := rec.ParentID; id != "" && !seen[id]; id = parent[id] {
			hasChildLog[id] = true
			seen[id] = true
		}
	}
	count := 0
	seenLogs := make(map[int]bool)
	for _, rec := range selectedRecords {
		if hasChildLog[rec.ID] || seenLogs[rec.Log.ID] {
			continue
		}
		seenLogs[rec.Log.ID] = true
		text, err := api.Log(run.ID, rec.Log.ID)
		if err != nil {
			return "", fmt.Errorf("log %d (%s): %w", rec.Log.ID, rec.Name, err)
		}
		fmt.Fprintf(&output, "========================================\n%s: %s\nSTATUS: %s\nLOG ID: %d\n========================================\n%s\n\n", rec.Type, rec.Name, rec.Result, rec.Log.ID, formatStageLogs(cleanDisplayText(text), true))
		count++
	}
	if count == 0 {
		return "", fmt.Errorf("no logs available for %s", selected.Name)
	}
	if strings.HasPrefix(dir, "~/") || dir == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, strings.TrimPrefix(dir, "~/"))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := unsafeFilename.ReplaceAllString(selected.Name, "_")
	if name == "" {
		name = "record"
	}
	date := run.StartTime
	if date.IsZero() {
		date = run.QueueTime
	}
	datePart := "unknown-date"
	if !date.IsZero() {
		datePart = date.Local().Format("2006-01-02")
	}
	filename := fmt.Sprintf("%d_%s_%s.log", run.ID, name, datePart)
	path := filepath.Join(dir, filename)
	// Atomic replacement avoids leaving a truncated file on failed downloads.
	tmp, err := os.CreateTemp(dir, ".azpipe-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.WriteString(output.String()); err != nil {
		tmp.Close()
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

// descendantLogs returns completed leaf records in timeline order.
// Parent aggregate logs are skipped to avoid duplicating child output.
func (m model) descendantLogs(selected azuredevops.Record) []azuredevops.Record {
	_, parent := timelineTree(m.records)
	included := func(rec azuredevops.Record) bool {
		if rec.ID == selected.ID {
			return true
		}
		return isDescendant(parent, rec.ID, selected.ID)
	}
	completed := make([]azuredevops.Record, 0)
	for _, rec := range m.records {
		if !included(rec) || rec.Log == nil || !strings.EqualFold(rec.State, "completed") {
			continue
		}
		completed = append(completed, rec)
	}
	hasChildren := map[string]bool{}
	for _, rec := range completed {
		visited := map[string]bool{}
		for id := parent[rec.ID]; id != "" && !visited[id]; id = parent[id] {
			hasChildren[id] = true
			visited[id] = true
		}
	}
	leaves := make([]azuredevops.Record, 0, len(completed))
	seen := map[int]bool{}
	for _, rec := range completed {
		if hasChildren[rec.ID] || seen[rec.Log.ID] {
			continue
		}
		seen[rec.Log.ID] = true
		leaves = append(leaves, rec)
	}
	return leaves
}

func (m model) parentLogText() string {
	if len(m.runs) == 0 || len(m.records) == 0 || m.selectedRecord < 0 || m.selectedRecord >= len(m.records) {
		return ""
	}
	runID := m.runs[m.selectedRun].ID
	selected := m.records[m.selectedRecord]
	var out strings.Builder
	for _, rec := range m.descendantLogs(selected) {
		text, ok := m.logCache[logKey{runID, rec.Log.ID}]
		if !ok {
			continue
		}
		fmt.Fprintf(&out, "=== %s: %s [%s] ===\n%s\n\n", rec.Type, rec.Name, rec.Result, text)
	}
	return out.String()
}

func (m model) fetchParentLogs() tea.Cmd {
	if len(m.runs) == 0 || len(m.records) == 0 {
		return nil
	}
	runID := m.runs[m.selectedRun].ID
	selected := m.records[m.selectedRecord]
	missing := make([]int, 0)
	for _, rec := range m.descendantLogs(selected) {
		if _, ok := m.logCache[logKey{runID, rec.Log.ID}]; !ok {
			missing = append(missing, rec.Log.ID)
		}
	}
	if len(missing) == 0 {
		return func() tea.Msg { return parentLogsMsg{runID: runID, recordID: selected.ID} }
	}
	api := m.api
	return func() tea.Msg {
		logs := make(map[logKey]string, len(missing))
		for _, id := range missing {
			text, err := api.Log(runID, id)
			if err != nil {
				return parentLogsMsg{runID: runID, recordID: selected.ID, logs: logs, err: err}
			}
			logs[logKey{runID, id}] = text
		}
		return parentLogsMsg{runID: runID, recordID: selected.ID, logs: logs}
	}
}

func (m model) fetchLog() tea.Cmd {
	if len(m.runs) == 0 || len(m.records) == 0 || m.selectedRecord < 0 || m.selectedRecord >= len(m.records) {
		return nil
	}
	record := m.records[m.selectedRecord]
	if record.Type != "Task" {
		return m.fetchParentLogs()
	}
	if record.Log == nil {
		return nil
	}
	if !strings.EqualFold(record.State, "completed") {
		return nil
	}
	runID := m.runs[m.selectedRun].ID
	logID := record.Log.ID
	if text, ok := m.logCache[logKey{runID, logID}]; ok {
		return func() tea.Msg { return logMsg{runID: runID, logID: logID, text: text} }
	}
	return func() tea.Msg {
		text, err := m.api.Log(runID, logID)
		return logMsg{runID: runID, logID: logID, text: text, err: err}
	}
}

func (m *model) setLog(text string) {
	if text == "" {
		m.logID = 0
		m.logRunID = 0
	}
	m.logText = text
	if !m.diagnosticsView {
		m.refreshLogView()
	}
}
