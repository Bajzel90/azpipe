package tui

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"

	"azpipe/internal/azuredevops"

	tea "github.com/charmbracelet/bubbletea"
)

func azureRecordURL(base string, runID int, selected azuredevops.Record, records []azuredevops.Record) string {
	values := url.Values{}
	values.Set("buildId", strconv.Itoa(runID))
	values.Set("view", "results")
	byID := make(map[string]azuredevops.Record, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	_, parents := timelineTree(records)
	jobID := ""
	switch selected.Type {
	case "Job":
		jobID = selected.ID
	case "Task":
		seen := map[string]bool{}
		for id := parents[selected.ID]; id != "" && !seen[id]; id = parents[id] {
			seen[id] = true
			if record, ok := byID[id]; ok && record.Type == "Job" {
				jobID = record.ID
				break
			}
		}
	case "Stage":
		// A stage can contain multiple jobs. Only deep-link when unambiguous.
		jobs := []string{}
		for _, record := range records {
			if record.Type != "Job" {
				continue
			}
			if isDescendant(parents, record.ID, selected.ID) {
				jobs = append(jobs, record.ID)
			}
		}
		if len(jobs) == 1 {
			jobID = jobs[0]
		}
	}
	if jobID != "" {
		values.Set("view", "logs")
		values.Set("j", jobID)
		if selected.Type == "Task" {
			values.Set("t", selected.ID)
		}
	}
	return base + "/_build/results?" + values.Encode()
}

func (m model) openAzureWeb() tea.Cmd {
	if len(m.pipelines) == 0 || m.selectedPipeline < 0 || m.selectedPipeline >= len(m.pipelines) {
		return nil
	}
	org := url.PathEscape(m.api.Org)
	project := url.PathEscape(m.api.Project)
	base := "https://dev.azure.com/" + org + "/" + project
	target := fmt.Sprintf("%s/_build?definitionId=%d&_a=summary", base, m.pipelines[m.selectedPipeline].ID)
	if m.focus != 0 && len(m.runs) > 0 && m.selectedRun >= 0 && m.selectedRun < len(m.runs) {
		runID := m.runs[m.selectedRun].ID
		target = fmt.Sprintf("%s/_build/results?buildId=%d&view=results", base, runID)
		if m.focus >= 2 && len(m.records) > 0 && m.selectedRecord >= 0 && m.selectedRecord < len(m.records) {
			target = azureRecordURL(base, runID, m.records[m.selectedRecord], m.records)
		}
	}
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", target)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
		default:
			cmd = exec.Command("xdg-open", target)
		}
		return openAzureMsg{err: cmd.Start()}
	}
}
