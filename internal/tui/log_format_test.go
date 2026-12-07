package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/viewport"
)

func TestCleanLogForDisplay(t *testing.T) {
	cases := []struct{ name, input, want string }{
		{"empty", "", ""},
		{"colors and reset", "\x1b[32mOK\x1b[0m / \x1b[31mNot response\x1b[m", "\x1b[32mOK\x1b[0m / \x1b[31mNot response\x1b[m"},
		{"truecolor", "\x1b[38:2::255:0:0mtext\x1b[0m", "\x1b[38:2::255:0:0mtext\x1b[0m"},
		{"unicode and whitespace", "\u0301zażółć\tA\r\nB\rC\a", "\u0301zażółć A\nB C"},
		{"non SGR CSI", "a\x1b[2Jb\x1b[?25lc\x1b[?1md", "abcd"},
		{"OSC", "a\x1b]0;title\ab\x1b]0;title\x1b\\c", "abc"},
		{"DCS", "a\x1bP1qdata\x1b\\b", "ab"},
		{"truncated CSI", "a\x1b[32", "a"},
		{"truncated OSC", "a\x1b]0;title", "a"},
		{"trailing escape", "a\x1b", "a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanLogForDisplay(tc.input); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStageLogViewPreservesSourceSGR(t *testing.T) {
	line := "##[error] Result: \x1b[31mNot response\x1b[0m"
	m := model{viewport: viewport.New(80, 3), logText: "2026-12-10T20:04:11Z " + line}
	m.refreshLogViewAtBottom(false)
	if got := m.viewport.View(); !strings.Contains(got, line) {
		t.Fatalf("source line missing from viewport: %q", got)
	}
}
