package tui

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	stageLogTimestamp       = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})(?:[ \t]+|$)`)
	stageLogServerSeparator = regexp.MustCompile(`^\s*={3,}\s+[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)+\s+={3,}\s*$`)
)

func formatStageLogs(text string, keepTimestamps bool) string {
	lines := make([]string, 0, strings.Count(text, "\n")+1)
	for line := range strings.SplitSeq(text, "\n") {
		lineWithoutTimestamp := stageLogTimestamp.ReplaceAllString(line, "")
		if strings.TrimSpace(lineWithoutTimestamp) == "" || stageLogServerSeparator.MatchString(lineWithoutTimestamp) {
			continue
		}
		if !keepTimestamps {
			line = lineWithoutTimestamp
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

var stageLogTaskHeader = regexp.MustCompile(`^(=== (?:Task|Job|Stage): .* \[)([^\]]+)(\] ===)$`)

func styleStageLogHeaders(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		match := stageLogTaskHeader.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		status := strings.ToUpper(strings.TrimSpace(match[2]))
		color := lipgloss.Color("7")
		switch status {
		case "SUCCEEDED":
			color = lipgloss.Color("10")
		case "FAILED", "CANCELED", "CANCELLED":
			color = lipgloss.Color("9")
		case "IN PROGRESS", "INPROGRESS":
			color = lipgloss.Color("11")
		case "SKIPPED":
			color = lipgloss.Color("8")
		}
		bold := lipgloss.NewStyle().Bold(true)
		marker := lipgloss.NewStyle().Bold(true).Foreground(color).Render("[" + match[2] + "]")
		lines[i] = bold.Render(strings.TrimSuffix(match[1], " [")) + " " + marker + bold.Render(match[3][1:])
	}
	return strings.Join(lines, "\n")
}

// Highlighting does not modify the raw log cache or exported .log files.
// Azure DevOps output is mostly plain text, not PowerShell source code.
// diagnosticKind recognizes Azure DevOps log markers independently of terminal colors.
func diagnosticKind(line string) string {
	if stageLogTaskHeader.MatchString(line) {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(line))
	switch {
	case strings.HasPrefix(lower, "##[error]") || strings.HasPrefix(lower, "##[error") ||
		strings.HasPrefix(lower, "[error]") || strings.HasPrefix(lower, "error:") ||
		strings.HasPrefix(lower, "exception:") || strings.HasPrefix(lower, "[system.") ||
		strings.Contains(lower, "exception]") || strings.HasPrefix(lower, "+ categoryinfo") ||
		strings.HasPrefix(lower, "+ fullyqualifiederrorid") ||
		strings.Contains(lower, "failed for") || strings.Contains(lower, "error encrypting") ||
		strings.Contains(lower, "could not get value") || strings.Contains(lower, "non-zero exit code"):
		return "error"
	case strings.HasPrefix(lower, "##[warning]") || strings.HasPrefix(lower, "[warning]") || strings.HasPrefix(lower, "warning:"):
		return "warning"
	case strings.HasPrefix(lower, "##[section]") || strings.HasPrefix(lower, "##[command]") ||
		strings.HasPrefix(lower, "##[group]") || strings.HasPrefix(lower, "##[endgroup]"):
		return "section"
	case strings.HasPrefix(lower, "##[debug]"):
		return "debug"
	case strings.HasPrefix(lower, "##[success]") || strings.HasPrefix(lower, "[success]") ||
		strings.HasPrefix(lower, "success:"):
		return "success"
	}
	return ""
}

func highlightStageDiagnostics(text string) string {
	lines := strings.Split(text, "\n")
	styles := map[string]lipgloss.Style{
		"error":   lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Bold(true),
		"warning": lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		"success": lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		"section": lipgloss.NewStyle().Foreground(lipgloss.Color("12")).Bold(true),
		"debug":   lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	}
	for i, line := range lines {
		if strings.Contains(line, "\x1b[") {
			continue // Source SGR takes precedence over fallback highlighting.
		}
		if style, ok := styles[diagnosticKind(line)]; ok {
			lines[i] = style.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}
func (m *model) refreshLogView() { m.refreshLogViewAtBottom(true) }
func (m *model) refreshLogViewAtBottom(followBottom bool) {
	if m.diagnosticsView {
		return
	}
	text := formatStageLogs(cleanLogForDisplay(m.logText), false)
	if query := strings.ToLower(m.searches[3]); query != "" {
		lines := []string{}
		all := strings.Split(text, "\n")
		plain := make([]string, len(all))
		for i, line := range all {
			plain[i] = ansi.Strip(line)
		}
		hits := rankMatches(query, plain)
		sort.Ints(hits) // Preserve log chronology instead of relevance order.
		for _, i := range hits {
			lines = append(lines, all[i])
		}
		text = strings.Join(lines, "\n")
	}
	m.viewport.SetContent(ansi.Hardwrap(styleStageLogHeaders(highlightStageDiagnostics(text)), max(1, m.viewport.Width), true))
	if followBottom {
		m.viewport.GotoBottom()
	}
}

// cleanLogForDisplay keeps only SGR from source logs. The decoder owns
// sequence boundaries; no terminal commands are forwarded as plain text.
func cleanLogForDisplay(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out strings.Builder
	parser := ansi.NewParser()
	state := byte(ansi.NormalState)
	for len(text) > 0 {
		seq, width, n, next := ansi.DecodeSequence(text, state, parser)
		if n == 0 && state == next {
			break
		}
		if state == ansi.NormalState && next == ansi.NormalState {
			switch {
			case ansi.HasCsiPrefix(seq) && parser.Command() == 'm':
				// Normalize either CSI encoding to ESC [ and never replay controls
				// that may have appeared inside a malformed source sequence.
				params := seq[1:]
				if seq[0] == '\x1b' {
					params = seq[2:]
				}
				if body, ok := strings.CutSuffix(params, "m"); ok && strings.IndexFunc(body, func(r rune) bool {
					return r != ';' && r != ':' && (r < '0' || r > '9')
				}) < 0 {
					out.WriteString("\x1b[")
					out.WriteString(params)
				}
			case seq == "\n":
				out.WriteByte('\n')
			case seq == "\t" || seq == "\r":
				out.WriteByte(' ')
			case width > 0 || (len(seq) > 1 && seq[0] >= utf8.RuneSelf && utf8.ValidString(seq)):
				for _, r := range seq {
					if !unicode.IsControl(r) {
						out.WriteRune(r)
					}
				}
			}
		}
		text = text[n:]
		state = next
	}
	return out.String()
}

func cleanDisplayText(text string) string {
	text = ansi.Strip(text)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch r {
		case '\n':
			return r
		case '\t', '\r':
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func truncateLabel(text string, maxWidth int) string {
	if maxWidth < 1 {
		return ""
	}
	text = strings.ReplaceAll(cleanDisplayText(text), "\n", " ")
	return ansi.Truncate(text, maxWidth, "…")
}

// timelineTree builds the display hierarchy without modifying Azure DevOps IDs.
// Some timelines return Job records without a Stage parentId. In that case,
// correlate jobs with stages by their execution intervals when unambiguous.
