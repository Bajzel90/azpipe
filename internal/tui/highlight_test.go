package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHighlightStageDiagnostics(t *testing.T) {
	cases := []struct{ line, kind string }{
		{"##[error]Non-zero exit code: -1", "error"},
		{"[809003] Error encrypting value.", "error"},
		{"[System.Security.Cryptography.CryptographicException] Failed", "error"},
		{"##[section]Finishing: Example Pipeline", "section"},
		{"##[warning]Check configuration", "warning"},
		{"##[debug]Verbose output", "debug"},
		{"success: done", "success"},
		{"ordinary output", ""},
		{"=== Task: Deploy [succeeded] ===", ""},
	}
	for _, tc := range cases {
		if got := diagnosticKind(tc.line); got != tc.kind {
			t.Errorf("%q: kind=%q, want %q", tc.line, got, tc.kind)
		}
		if got := ansi.Strip(highlightStageDiagnostics(tc.line)); got != tc.line {
			t.Errorf("changed text: %q", got)
		}
	}
}
