package tui

import (
	"fmt"
	"strings"

	"azpipe/internal/azuredevops"

	"github.com/charmbracelet/lipgloss"
)

func treePrefix(r azuredevops.Record, ordered []azuredevops.Record, parent map[string]string) string {
	// A tree row uses a vertical continuation for each ancestor with later siblings.
	ancestors := []string{}
	seen := map[string]bool{r.ID: true}
	for id := parent[r.ID]; id != "" && !seen[id]; id = parent[id] {
		seen[id] = true
		ancestors = append([]string{id}, ancestors...)
	}
	if len(ancestors) == 0 {
		return ""
	}
	hasNext := func(id string) bool {
		p := parent[id]
		found := false
		for _, v := range ordered {
			if parent[v.ID] != p {
				continue
			}
			if found {
				return true
			}
			if v.ID == id {
				found = true
			}
		}
		return false
	}
	var prefix strings.Builder
	for _, id := range ancestors[1:] {
		if hasNext(id) {
			prefix.WriteString("│   ")
		} else {
			prefix.WriteString("    ")
		}
	}
	if hasNext(r.ID) {
		prefix.WriteString("├── ")
	} else {
		prefix.WriteString("└── ")
	}
	return prefix.String()
}

func (m model) stepsPanel(width, height int) string {
	heading := "3 Stages / Jobs / Tasks"
	if m.focus == 2 {
		heading = "[" + heading + "]"
	}
	if m.stageDetails {
		heading = "3 Details"
		if m.focus == 2 {
			heading = "[" + heading + "]"
		}
		content := title.Render(heading) + "\n" + truncateDetails(m.stageDetailsText(), width-4, max(0, height-4))
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(max(1, width-2)).Height(max(1, height-2)).Render(content)
	}
	lines := []string{title.Render(heading)}
	limit := max(0, height-3)
	visible := m.visibleRecords()
	selectedPosition := 0
	for j, i := range visible {
		if i == m.selectedRecord {
			selectedPosition = j
			break
		}
	}
	start := 0
	if limit > 0 && selectedPosition >= limit {
		start = selectedPosition - limit + 1
	}
	_, parents := timelineTree(m.records)
	for j := start; j < len(visible) && j < start+limit; j++ {
		i := visible[j]
		r := m.records[i]
		status := taskStatus(r)
		line := treePrefix(r, m.records, parents) + r.Name + " [" + status + "]"
		marker := "  "
		if i == m.selectedRecord && m.focus == 2 {
			marker = "> "
		}
		line = marker + truncateLabel(line, max(1, width-6))
		if i == m.selectedRecord {
			lines = append(lines, renderMatch(line, m.focus == 2, m.focus != 2))
		} else {
			lines = append(lines, statusStyle(status).Render(line))
		}
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(max(1, width-2)).Height(max(1, height-2)).Render(strings.Join(lines, "\n"))
}

func (m model) list(label string, focus, selectedIndex int, items []string, width, height int) string {
	heading := fmt.Sprintf("%d %s", focus+1, label)
	if m.focus == focus {
		heading = "[" + heading + "]"
	}
	lines := []string{title.Render(heading)}
	if len(items) == 0 && height >= 4 {
		lines = append(lines, muted.Render("(none)"))
	}
	limit := max(0, height-3)
	start := 0
	if selectedIndex >= limit {
		start = selectedIndex - limit + 1
	}
	for i := start; i < len(items) && i < start+limit; i++ {
		line := "  " + truncateLabel(items[i], max(1, width-6))
		if i == selectedIndex && m.focus == focus {
			line = "> " + truncateLabel(items[i], max(1, width-6))
		}
		lines = append(lines, renderMatch(line, i == selectedIndex && m.focus == focus, i == selectedIndex && m.focus != focus))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(max(1, width-2)).Height(max(1, height-2)).Render(strings.Join(lines, "\n"))
}

func runStatusBadge(r azuredevops.Run) string {
	switch runResult(r) {
	case "SUCCEEDED":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("10")).Bold(true).Render("●")
	case "FAILED":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true).Render("●")
	case "INPROGRESS":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Bold(true).Render("◉")
	case "CANCELED", "CANCELLING", "PARTIALLYSUCCEEDED":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("11")).Render("○")
	default:
		return muted.Render("○")
	}
}

func (m model) runsPanel(width, height int) string {
	heading := "2 Runs"
	if m.focus == 1 {
		heading = "[2 Runs]"
	}
	if m.runDetailsView {
		heading = "2 Details"
		if m.focus == 1 {
			heading = "[2 Details]"
		}
		content := title.Render(heading) + "\n" + truncateDetails(m.runDetails(), width-4, max(0, height-4))
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(max(1, width-2)).Height(max(1, height-2)).Render(content)
	}
	lines := []string{title.Render(heading)}
	// Two content rows and a separator per run. Never overflow the panel.
	capacity := max(0, (height-3)/3)
	visible := m.visibleRuns()
	selectedPosition := 0
	for j, i := range visible {
		if i == m.selectedRun {
			selectedPosition = j
			break
		}
	}
	start := 0
	if capacity > 0 && selectedPosition >= capacity {
		start = selectedPosition - capacity + 1
	}
	if capacity == 0 && len(visible) > 0 {
		lines = append(lines, muted.Render("Resize terminal to see runs"))
	}
	lineWidth := max(1, width-4)
	for j := start; j < len(visible) && j < start+capacity; j++ {
		i := visible[j]
		r := m.runs[i]
		active := i == m.selectedRun && m.focus == 1
		inactive := i == m.selectedRun && m.focus != 1
		marker := "  "
		if active {
			marker = "> "
		}
		date := "----------"
		if !r.StartTime.IsZero() {
			date = r.StartTime.Local().Format("2006-01-02")
		} else if !r.QueueTime.IsZero() {
			date = r.QueueTime.Local().Format("2006-01-02")
		}
		first := marker + fmt.Sprintf("#%d  %s  %s", r.ID, date, runResult(r))
		first = truncateLabel(first, max(1, lineWidth-2))
		badge := runStatusBadge(r)
		lines = append(lines, badge+" "+renderMatch(first, active, inactive))
		second := "  " + branchName(r.SourceBranch) + " · " + shortSHA(r.SourceVersion) + " · " + requestedBy(r)
		if len(r.Tags) > 0 {
			second += " · " + strings.Join(r.Tags, ", ")
		}
		lines = append(lines, renderMatch(truncateLabel(second, lineWidth), active, inactive))
		lines = append(lines, muted.Render(strings.Repeat("─", lineWidth)))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(max(1, width-2)).Height(max(1, height-2)).Render(strings.Join(lines, "\n"))
}
