// Package tui implements the interactive terminal interface for azpipe.
package tui

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"azpipe/internal/azuredevops"
	"azpipe/internal/config"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type pipelinesMsg struct {
	items []azuredevops.Pipeline
	err   error
}
type runsMsg struct {
	pipelineID int
	items      []azuredevops.Run
	err        error
}
type recordsMsg struct {
	runID int
	items []azuredevops.Record
	err   error
}
type logMsg struct {
	runID, logID int
	text         string
	err          error
}
type (
	logKey        struct{ runID, logID int }
	parentLogsMsg struct {
		runID    int
		recordID string
		logs     map[logKey]string
		err      error
	}
)

type (
	tickMsg   struct{}
	streamMsg struct {
		runID      int
		generation int
		lines      azuredevops.LiveLines
		err        error
	}
)

type streamTimelineMsg struct {
	runID      int
	generation int
}
type streamRestartMsg struct {
	runID      int
	generation int
}

type exportMsg struct {
	path string
	err  error
}
type openAzureMsg struct{ err error }

type model struct {
	rerunLoading          bool
	rerunSourceID         int
	rerunRequestID        uint64
	rerunError            string
	api                   *azuredevops.Client
	keys                  Keymap
	mouseNavigation       bool
	leftWidthPercent      int
	rootFolder            string
	pipelineIDs           []int
	downloadDir           string
	exporting             bool
	pipelines             []azuredevops.Pipeline
	runs                  []azuredevops.Run
	records               []azuredevops.Record
	selectedPipeline      int
	selectedRun           int
	selectedRecord        int
	allPipelines          []azuredevops.Pipeline
	searches              [4]string
	searching             bool
	focus                 int // 0 pipelines, 1 runs, 2 steps, 3 logs
	width, height         int
	viewport              viewport.Model
	err                   string
	logText               string
	logID, logRunID       int
	logCache              map[logKey]string
	runDetailsView        bool
	stageDetails          bool
	diagnosticsView       bool
	diagnostics           []string
	showHelp              bool
	refreshing            bool
	lastRefresh           time.Time
	autoRefresh           bool
	refreshIntervals      [4]time.Duration
	refreshDue            [4]time.Time
	refreshOnlyActiveRuns bool
	liveBusy              bool
	streamGeneration      int
	streamRunID           int
	streamCancel          context.CancelFunc
	streamEvents          chan tea.Msg
	streamBuffers         map[string]string
	streamReconnectAt     time.Time
	presets               []config.Preset
	presetMode            int
	presetQuery           string
	presetSelected        int
	presetDraft           config.Preset
	presetStageBackup     []string
	presetField           int
	presetInput           string
	presetYAML            textarea.Model
	presetYAMLKey         string
	presetYAMLOriginal    any
	presetError           string
	queuedRunID           int
	cancelStageTarget     *stageCancelTarget
	cancelStageBusy       bool
	cancelStageError      string
}

func (m model) Init() tea.Cmd { return tea.Batch(m.fetchPipelines(), tick()) }
func tick() tea.Cmd           { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (m model) fetchPipelines() tea.Cmd {
	return func() tea.Msg {
		items, err := m.api.Pipelines(m.rootFolder, m.pipelineIDs)
		return pipelinesMsg{items, err}
	}
}

// selectRun invalidates the selected run's timeline, log view and SignalR session.
// Call only when the selected run changes, not for a metadata refresh.
func (m *model) selectRun(index int) {
	m.liveBusy = false
	m.stopStream()
	m.selectedRun = index
	m.selectedRecord = 0
	m.records = nil
	m.setLog("")
}

// Changing the selected pipeline invalidates downstream searches and views.
// Keep the pipeline-name filter so users can navigate within their search.
func (m *model) resetPipelineContext() {
	m.searches[1] = ""
	m.searches[2] = ""
	m.searches[3] = ""
	m.runs = nil
	m.stageDetails = false
	m.selectRun(0)
}

// rankMatches delegates query parsing, matching and relevance ranking to fzf.
// The index prefix is excluded from the searchable fields via --nth=2.. .
func rankMatches(query string, values []string) []int {
	indices := make([]int, 0, len(values))
	if strings.TrimSpace(query) == "" {
		for i := range values {
			indices = append(indices, i)
		}
		return indices
	}
	var input strings.Builder
	for i, value := range values {
		fmt.Fprintf(&input, "%d\t%s\n", i, strings.ReplaceAll(value, "\n", " "))
	}
	cmd := exec.Command("fzf", "--filter="+query, "--delimiter=\t", "--nth=2..", "--no-ansi")
	cmd.Stdin = strings.NewReader(input.String())
	var output bytes.Buffer
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		// fzf returns exit status 1 when no items match.
		return indices
	}
	for line := range strings.SplitSeq(strings.TrimSpace(output.String()), "\n") {
		if line == "" {
			continue
		}
		prefix, _, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		i, err := strconv.Atoi(prefix)
		if err == nil && i >= 0 && i < len(values) {
			indices = append(indices, i)
		}
	}
	return indices
}

func (m *model) filterPipelines() {
	currentID := 0
	if len(m.pipelines) > 0 && m.selectedPipeline < len(m.pipelines) {
		currentID = m.pipelines[m.selectedPipeline].ID
	}
	names := make([]string, len(m.allPipelines))
	for i, p := range m.allPipelines {
		names[i] = p.Name
	}
	matches := rankMatches(m.searches[0], names)
	m.pipelines = make([]azuredevops.Pipeline, 0, len(matches))
	for _, i := range matches {
		m.pipelines = append(m.pipelines, m.allPipelines[i])
	}
	m.selectedPipeline = 0
	for i, p := range m.pipelines {
		if p.ID == currentID {
			m.selectedPipeline = i
			break
		}
	}
	newID := 0
	if len(m.pipelines) > 0 {
		newID = m.pipelines[m.selectedPipeline].ID
	}
	if newID != currentID {
		m.resetPipelineContext()
	}
}

func (m model) visibleRuns() []int {
	values := make([]string, len(m.runs))
	for i, r := range m.runs {
		values[i] = fmt.Sprintf("%d %s %s %s %s %s %s %s %s", r.ID, r.BuildNumber, r.Status, runResult(r), branchName(r.SourceBranch), shortSHA(r.SourceVersion), requestedBy(r), r.Reason, strings.Join(r.Tags, " "))
	}
	return rankMatches(m.searches[1], values)
}

func (m model) visibleRecords() []int {
	values := make([]string, len(m.records))
	for i, r := range m.records {
		values[i] = r.Type + " " + r.Name + " " + r.State + " " + r.Result
	}
	return rankMatches(m.searches[2], values)
}

// renderMatch preserves the active/inactive row styling. fzf --filter
// does not expose match offsets, so character highlighting is disabled.
func renderMatch(text string, active, inactive bool) string {
	style := lipgloss.NewStyle()
	if active {
		style = activeSelected
	} else if inactive {
		style = inactiveSelected
	}
	return style.Render(text)
}

// stepIndex moves within the visible (possibly filtered) selection.
func stepIndex(indices []int, current, delta int) int {
	if len(indices) == 0 {
		return current
	}
	pos := -1
	for i, id := range indices {
		if id == current {
			pos = i
			break
		}
	}
	if pos < 0 {
		return indices[0]
	}
	next := pos + delta
	if next < 0 || next >= len(indices) {
		return current
	}
	return indices[next]
}

func (m model) fetchRuns() tea.Cmd {
	if len(m.pipelines) == 0 {
		return nil
	}
	id := m.pipelines[m.selectedPipeline].ID
	return func() tea.Msg { items, err := m.api.Runs(id); return runsMsg{id, items, err} }
}

func (m model) fetchRecords() tea.Cmd {
	if len(m.runs) == 0 {
		return nil
	}
	id := m.runs[m.selectedRun].ID
	return func() tea.Msg { items, err := m.api.Records(id); return recordsMsg{id, items, err} }
}

// exportLogs fetches full logs, not the potentially partial Logs viewport.
func shortSHA(sha string) string {
	if sha == "" {
		return "-------"
	}
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func branchName(branch string) string {
	v := strings.TrimPrefix(branch, "refs/heads/")
	if v == "" {
		return "unknown"
	}
	return v
}

func runResult(r azuredevops.Run) string {
	if r.Result != nil && *r.Result != "" {
		return strings.ToUpper(*r.Result)
	}
	if r.Status != "" {
		return strings.ToUpper(r.Status)
	}
	return "UNKNOWN"
}

func requestedBy(r azuredevops.Run) string {
	if r.RequestedFor.DisplayName == "" {
		return "Unknown"
	}
	return r.RequestedFor.DisplayName
}

func detailTime(t time.Time) string {
	if t.IsZero() {
		return "Unknown"
	}
	return t.Local().Format("2006-01-02 15:04:05 MST")
}

func (m *model) diagnostic(message string) {
	m.diagnostics = append(m.diagnostics, time.Now().Format("15:04:05")+" "+message)
	if len(m.diagnostics) > 200 {
		m.diagnostics = m.diagnostics[len(m.diagnostics)-200:]
	}
	if m.diagnosticsView {
		m.showDiagnosticView()
	}
}

func (m *model) showDiagnosticView() {
	m.viewport.SetContent(ansi.Hardwrap(cleanDisplayText(strings.Join(m.diagnostics, "\n")), max(1, m.viewport.Width), true))
	m.viewport.GotoBottom()
}

func (m *model) changeRightView() {
	m.diagnosticsView = !m.diagnosticsView
	if m.diagnosticsView {
		m.showDiagnosticView()
	} else {
		m.refreshLogView()
	}
}

// applySearch refreshes only the panel affected by the current query.
func (m model) applySearch() (tea.Model, tea.Cmd) {
	switch m.focus {
	case 0:
		m.filterPipelines()
		return m, m.fetchRuns()
	case 1:
		ids := m.visibleRuns()
		if len(ids) > 0 {
			if m.selectedRun != ids[0] {
				m.selectRun(ids[0])
			}
			return m, m.fetchRecords()
		}
	case 2:
		ids := m.visibleRecords()
		if len(ids) > 0 {
			m.selectedRecord = ids[0]
			m.setLog("")
			return m, m.fetchLog()
		}
	case 3:
		if m.diagnosticsView {
			m.showDiagnosticView()
		} else {
			m.refreshLogView()
		}
	}
	return m, nil
}

func (m model) activeRun() bool {
	if len(m.runs) == 0 || m.selectedRun < 0 || m.selectedRun >= len(m.runs) {
		return false
	}
	return strings.EqualFold(m.runs[m.selectedRun].Status, "inProgress")
}

func taskStatus(r azuredevops.Record) string {
	if r.Result != "" {
		return strings.ToUpper(r.Result)
	}
	switch strings.ToLower(r.State) {
	case "inprogress":
		return "IN PROGRESS"
	case "completed":
		return "COMPLETED"
	default:
		return "PENDING"
	}
}

func statusStyle(value string) lipgloss.Style {
	switch value {
	case "IN PROGRESS":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	case "SUCCEEDED":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	case "FAILED":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	default:
		return muted
	}
}

// mousePanel maps terminal coordinates to the four rendered panels.
func (m model) leftWidth() int {
	percent := m.leftWidthPercent
	if percent == 0 {
		percent = 30
	}
	return m.width * percent / 100
}

func (m model) mousePanel(x, y int) int {
	if m.width < 70 || m.height < 20 || x < 0 || y < 0 || x >= m.width || y >= m.height-2 {
		return -1
	}
	if x >= m.leftWidth() {
		return 3
	}
	usable := m.height - 2
	h1 := usable * 20 / 100
	h2 := usable * 40 / 100
	if y < h1 {
		return 0
	}
	if y < h1+h2 {
		return 1
	}
	return 2
}

func (m model) globalKey(msg tea.KeyMsg) string {
	if m.mouseNavigation {
		return msg.String()
	}
	return m.keys.resolve("global", msg.String())
}

// Open the selected pipeline or run in Azure DevOps without leaving the TUI.
// azureRecordURL uses the job/task identifiers shown in Azure DevOps URLs.
// A Stage with multiple Jobs has no unambiguous job-log target, so use Results.
func (m model) mouseEvent(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.showHelp || m.presetMode != presetModeClosed || m.searching || m.rerunLoading || m.rerunError != "" {
		return m, nil
	}
	panel := m.mousePanel(msg.X, msg.Y)
	if panel < 0 {
		return m, nil
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		m.focus = panel
		return m, nil
	}
	if msg.Action != tea.MouseActionPress {
		return m, nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		delta = -1
	case tea.MouseButtonWheelDown:
		delta = 1
	default:
		return m, nil
	}
	if panel == 3 {
		if delta < 0 {
			m.viewport.LineUp(3)
		} else {
			m.viewport.LineDown(3)
		}
		return m, nil
	}
	// Reuse keyboard selection/navigation logic, preserving the focused panel.
	originalFocus := m.focus
	m.focus = panel
	key := tea.KeyMsg{Type: tea.KeyDown}
	if delta < 0 {
		key.Type = tea.KeyUp
	}
	var cmd tea.Cmd
	var next tea.Model
	for range 3 {
		m.mouseNavigation = true
		next, cmd = m.Update(key)
		m = next.(model)
		m.mouseNavigation = false
		if cmd != nil { // Fetch only once after the final selection.
			break
		}
	}
	m.focus = originalFocus
	return m, cmd
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		atBottom := m.viewport.AtBottom()
		m.width = msg.Width
		m.height = msg.Height
		leftW := m.leftWidth()
		m.viewport.Width = max(1, m.width-leftW-2)
		m.viewport.Height = max(1, m.height-5)
		if m.presetMode == presetModeYAML {
			m.presetYAML.SetWidth(max(20, min(90, m.width-12)))
			m.presetYAML.SetHeight(max(3, m.height-12))
		}
		if m.diagnosticsView {
			m.showDiagnosticView()
		} else {
			m.refreshLogViewAtBottom(atBottom)
		}
	case tea.MouseMsg:
		return m.mouseEvent(msg)
	case tea.KeyMsg:
		if m.cancelStageTarget != nil {
			return m.cancelStageKey(msg)
		}
		if m.rerunLoading || m.rerunError != "" {
			if m.keys.resolve("rerunLoading", msg.String()) == "esc" {
				m.rerunLoading = false
				m.rerunError = ""
			}
			return m, nil
		}
		return m.handleKey(msg)
	case openAzureMsg:
		if msg.err != nil {
			m.err = "Open Azure DevOps: " + msg.err.Error()
			m.diagnostic(m.err)
		}
		return m, nil
	case exportMsg:
		m.exporting = false
		if msg.err != nil {
			m.err = "Download failed: " + msg.err.Error()
			m.diagnostic(m.err)
		} else {
			m.err = "Downloaded: " + msg.path
			m.diagnostic(m.err)
		}
		return m, nil
	case stageCanceledMsg:
		if m.cancelStageTarget == nil || m.cancelStageTarget.runID != msg.runID || m.cancelStageTarget.refName != msg.refName {
			return m, nil
		}
		m.cancelStageBusy = false
		if msg.err != nil {
			m.cancelStageError = msg.err.Error()
			return m, nil
		}
		m.cancelStageTarget = nil
		m.cancelStageError = ""
		return m, m.fetchRecords()
	case rerunLoadedMsg:
		if msg.requestID != m.rerunRequestID || !m.rerunLoading {
			return m, nil
		}
		m.rerunLoading = false
		if msg.err != nil {
			m.rerunError = msg.err.Error()
			return m, nil
		}
		m.presetDraft = msg.draft
		m.presetSelected = -1
		m.presetField = 0
		m.presetError = ""
		m.presetMode = presetModeEditor
		return m, nil
	case presetQueuedMsg:
		m.presetMode = presetModeClosed
		m.presetDraft = config.Preset{}
		if msg.err != nil {
			m.err = "Preset queue failed: " + msg.err.Error()
			m.diagnostic(m.err)
			return m, nil
		}
		m.err = ""
		m.queuedRunID = msg.runID
		m.diagnostic(fmt.Sprintf("Queued pipeline %d, run %d", msg.pipelineID, msg.runID))
		for i, p := range m.pipelines {
			if p.ID == msg.pipelineID {
				m.selectedPipeline = i
				m.resetPipelineContext()
				return m, m.fetchRuns()
			}
		}
		return m, m.fetchPipelines()
	case pipelinesMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			m.diagnostic("Pipelines: " + m.err)
			m.refreshing = false
			m.liveBusy = false
			break
		}
		m.err = ""
		m.allPipelines = msg.items
		m.diagnostic(fmt.Sprintf("Pipelines loaded: %d", len(msg.items)))
		if len(m.pipelineIDs) == 0 {
			sort.Slice(m.allPipelines, func(i, j int) bool {
				return strings.ToLower(m.allPipelines[i].Name) < strings.ToLower(m.allPipelines[j].Name)
			})
		}
		m.filterPipelines()
		return m, m.fetchRuns()
	case runsMsg:
		return m.handleRuns(msg)
	case recordsMsg:
		return m.handleRecords(msg)
	case parentLogsMsg:
		return m.handleParentLogs(msg)
	case logMsg:
		return m.handleLog(msg)
	case streamMsg:
		return m.handleStream(msg)
	case streamTimelineMsg:
		return m.handleStreamTimeline(msg)
	case streamRestartMsg:
		return m, nil
	case tickMsg:
		if !m.autoRefresh || m.liveBusy || m.refreshing {
			return m, tick()
		}
		now := time.Now()
		if m.streamRunID == 0 && !m.streamReconnectAt.IsZero() && !now.Before(m.streamReconnectAt) && len(m.runs) > 0 && m.selectedRun < len(m.runs) {
			m.streamReconnectAt = time.Time{}
			return m, tea.Batch(m.startStream(m.runs[m.selectedRun].ID), tick())
		}
		for panel, interval := range m.refreshIntervals {
			if interval <= 0 || now.Before(m.refreshDue[panel]) {
				continue
			}
			if panel == 1 && !m.activeRun() && m.refreshOnlyActiveRuns {
				continue
			}
			m.refreshDue[panel] = now.Add(interval)
			switch panel {
			case 0:
				return m, tea.Batch(m.fetchPipelines(), tick())
			case 1:
				if len(m.pipelines) > 0 {
					m.liveBusy = true
					return m, tea.Batch(m.fetchRuns(), tick())
				}
			case 2:
				if len(m.runs) > 0 {
					return m, tea.Batch(m.fetchRecords(), tick())
				}
			}
		}
		return m, tick()
	}
	return m, nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

var (
	title            = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	activeSelected   = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("10")).Bold(true)
	inactiveSelected = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	muted            = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

func truncateDetails(text string, width, height int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, line := range lines {
		lines[i] = truncateLabel(line, max(1, width))
	}
	return strings.Join(lines, "\n")
}

func (m model) helpPopup(width, height int) string {
	content := strings.Join([]string{
		"KEYBOARD SHORTCUTS",
		"",
		fmt.Sprintf("%s / %s / %s / %s Focus panels", m.keys.label("global", "focus1"), m.keys.label("global", "focus2"), m.keys.label("global", "focus3"), m.keys.label("global", "focus4")),
		"Mouse     Click panel to focus; wheel to navigate/scroll",
		fmt.Sprintf("%s Cancel selected Run (panel 2)", m.keys.label("runs", "cancel")),
		fmt.Sprintf("%s Cancel selected Stage (panel 3)", m.keys.label("stages", "cancel")),
		fmt.Sprintf("%s / %s Confirm / dismiss cancel popup", m.keys.label("cancelDialog", "confirm"), m.keys.label("cancelDialog", "cancel")),
		fmt.Sprintf("%s Next panel", m.keys.label("global", "nextPanel")),
		fmt.Sprintf("%s Previous panel", m.keys.label("global", "previousPanel")),
		fmt.Sprintf("%s Next item / scroll logs", m.keys.label("global", "down")),
		fmt.Sprintf("%s Previous item / scroll logs", m.keys.label("global", "up")),
		fmt.Sprintf("%s Open selected item / accept search", m.keys.label("global", "confirm")),
		fmt.Sprintf("%s Search active panel (fzf)", m.keys.label("global", "search")),
		fmt.Sprintf("%s Clear search / close help", m.keys.label("global", "cancel")),
		fmt.Sprintf("%s Clear typed search phrase", m.keys.label("search", "clearInput")),
		fmt.Sprintf("%s Delete last search character", m.keys.label("search", "backspace")),
		fmt.Sprintf("%s / %s Switch tabs in panels 2, 3, 4", m.keys.label("global", "previousView"), m.keys.label("global", "nextView")),
		"          2: Runs / Details; 3: Stages / Details",
		"          4: Stage Logs / azpipe Logs",
		fmt.Sprintf("%s Export Stage / Job / Task logs", m.keys.label("global", "exportLogs")),
		fmt.Sprintf("%s Open selected pipeline / run in Azure DevOps", m.keys.label("global", "openAzure")),
		fmt.Sprintf("%s Toggle auto-refresh for active run", m.keys.label("global", "autoRefresh")),
		fmt.Sprintf("%s Choose preset", m.keys.label("global", "presets")),
		fmt.Sprintf("%s Jump to first in-progress or failed task", m.keys.label("global", "followTask")),
		fmt.Sprintf("%s Rerun selected Run (panel 2); %s refresh in every panel", m.keys.label("runs", "rerun"), m.keys.label("global", "refresh")),
		fmt.Sprintf("%s / %s Top / bottom of logs (panel 4)", m.keys.label("global", "top"), m.keys.label("global", "bottom")),
		fmt.Sprintf("%s Toggle help", m.keys.label("global", "help")),
		fmt.Sprintf("%s Quit (or close help)", m.keys.label("global", "quit")),
		"",
		fmt.Sprintf("%s / %s / %s to close", m.keys.label("help", "cancel"), m.keys.label("help", "confirm"), m.keys.label("help", "help")),
	}, "\n")
	maxWidth := max(1, width-6)
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = truncateLabel(line, maxWidth)
	}
	popup := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2).
		Foreground(lipgloss.Color("15")).Background(lipgloss.Color("235")).
		Render(strings.Join(lines, "\n"))
	return popup
}

func (m model) overlayHelp(base string, width, height int) string {
	popup := m.helpPopup(width, height)
	pw := lipgloss.Width(popup)
	ph := lipgloss.Height(popup)
	if pw > width || ph > height {
		return base
	}
	// Overlay at the center, preserving the underlying TUI.
	background := strings.Split(base, "\n")
	foreground := strings.Split(popup, "\n")
	x := max(0, (width-pw)/2)
	y := max(0, (height-ph)/2)
	for row, line := range foreground {
		index := y + row
		if index >= len(background) {
			break
		}
		// ANSI-safe clipping is handled by Lip Gloss width calculation.
		left := lipgloss.NewStyle().MaxWidth(x).Render(background[index])
		background[index] = lipgloss.NewStyle().Width(x).Render(left) + line
	}
	return strings.Join(background, "\n")
}

func (m model) View() string {
	if m.width < 70 || m.height < 20 {
		return "azpipe tui: terminal must be at least 70x20\n[" + m.keys.label("global", "quit") + "] Quit"
	}
	// All dimensions below are OUTER dimensions, including borders and footer.
	// lipgloss Width/Height apply to content, so subtract the two border cells.
	footerH := 2
	usableH := m.height - footerH
	leftW := m.leftWidth()
	rightW := m.width - leftW
	h1 := usableH * 20 / 100
	h2 := usableH * 40 / 100
	h3 := usableH - h1 - h2
	ps := make([]string, len(m.pipelines))
	for i, p := range m.pipelines {
		ps[i] = fmt.Sprintf("%s (%d)", p.Name, p.ID)
	}
	left := lipgloss.JoinVertical(lipgloss.Left,
		m.list("Pipelines", 0, m.selectedPipeline, ps, leftW, h1),
		m.runsPanel(leftW, h2),
		m.stepsPanel(leftW, h3))
	logTitle := "4 Stage Logs"
	if m.diagnosticsView {
		logTitle = "4 Logs"
	}
	if m.focus == 3 {
		logTitle = "[" + logTitle + "]"
	}
	right := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Width(max(1, rightW-2)).Height(max(1, usableH-2)).Render(title.Render(logTitle) + "\n" + m.viewport.View())
	footer := fmt.Sprintf("%s-%s panel  %s/%s views  %s search  %s presets  %s auto  %s export  %s refresh  %s help  %s quit", m.keys.label("global", "focus1"), m.keys.label("global", "focus4"), m.keys.label("global", "previousView"), m.keys.label("global", "nextView"), m.keys.label("global", "search"), m.keys.label("global", "presets"), m.keys.label("global", "autoRefresh"), m.keys.label("global", "exportLogs"), m.keys.label("global", "refresh"), m.keys.label("global", "help"), m.keys.label("global", "quit"))
	if m.searching {
		footer = "Search panel " + fmt.Sprint(m.focus+1) + ": " + m.searches[m.focus] + "_  " + m.keys.label("search", "confirm") + " accept  " + m.keys.label("search", "cancel") + " clear  " + m.keys.label("search", "clearInput") + " erase"
	}
	footer = truncateLabel(footer, m.width)
	detail := fmt.Sprintf("Folder: %s | Pipelines: %d | Panel %d filter: %s", m.rootFolder, len(m.pipelines), m.focus+1, m.searches[m.focus])
	if m.autoRefresh {
		detail += " | AUTO: ON"
	} else {
		detail += " | AUTO: OFF"
	}
	if m.refreshing {
		detail = "Refreshing pipelines, runs and timeline..."
	} else if !m.lastRefresh.IsZero() {
		detail += " | Refreshed: " + m.lastRefresh.Format("15:04:05")
	}
	if m.err != "" {
		detail = "Error: " + m.err
	}
	detail = truncateLabel(detail, m.width)
	base := lipgloss.JoinHorizontal(lipgloss.Top, left, right) + "\n" + muted.Render(footer) + "\n" + muted.Render(detail)
	if m.showHelp {
		return m.overlayHelp(base, m.width, m.height)
	}
	if m.cancelStageTarget != nil {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, m.cancelStagePopup())
	}
	if m.rerunLoading || m.rerunError != "" {
		message := "Loading original run..."
		if m.rerunError != "" {
			message = "Rerun unavailable: " + m.rerunError + " (" + m.keys.label("rerunLoading", "cancel") + " to close)"
		}
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, message)
	}
	if m.presetMode > presetModeClosed {
		popup := "Queueing preset..."
		if m.presetMode != presetModeQueueing {
			popup = m.presetPopup()
		}
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, popup)
	}
	return base
}

func Run(org, project string) error {
	if _, err := exec.LookPath("fzf"); err != nil {
		return fmt.Errorf("fzf is required for TUI search: install with brew install fzf: %w", err)
	}
	cfg, err := loadPresets()
	if err != nil {
		return err
	}
	if org == "" {
		org = cfg.Organization
	}
	if project == "" {
		project = cfg.Project
	}
	if org == "" || project == "" {
		return fmt.Errorf("configure organization and project in ~/.config/azpipe/config.yaml or pass --org and --project")
	}
	c, e := azuredevops.New(org, project)
	if e != nil {
		return e
	}
	folder := cfg.RootFolder
	keys, err := loadKeymap()
	if err != nil {
		return err
	}
	m := model{streamBuffers: make(map[string]string), api: c, keys: keys, leftWidthPercent: cfg.TUI.LeftWidthPercent, rootFolder: folder, pipelineIDs: cfg.Pipelines, downloadDir: cfg.Logs.DownloadDir, viewport: viewport.New(80, 12), autoRefresh: true, presets: cfg.Presets}
	if cfg.Refresh == nil {
		m.refreshIntervals[1] = 3 * time.Second
		m.refreshOnlyActiveRuns = true
	} else {
		values := [4]int{cfg.Refresh.Pipelines, cfg.Refresh.Runs, cfg.Refresh.Tasks, 0}
		for i, n := range values {
			m.refreshIntervals[i] = time.Duration(n) * time.Second
		}
	}
	now := time.Now()
	for i, d := range m.refreshIntervals {
		m.refreshDue[i] = now.Add(d)
	}
	_, e = tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	return e
}
