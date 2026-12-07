package tui

import (
	"strings"
	"testing"
)

func TestKeymapValidate(t *testing.T) {
	cases := []struct {
		name               string
		scope, action, key string
		wantError          bool
	}{
		{"defaults", "", "", "", false},
		{"runs conflicts with refresh", "runs", "rerun", "ctrl+r", true},
		{"runs conflicts with export", "runs", "rerun", "e", true},
		{"same panel conflict", "runs", "rerun", "c", true},
		{"stage conflicts with export", "stages", "cancel", "e", true},
		{"popup may reuse global", "cancelDialog", "confirm", "e", false},
		{"different panels may reuse", "stages", "cancel", "c", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			km := defaultKeymap()
			if tc.scope != "" {
				km.bindings[tc.scope][tc.action] = []string{tc.key}
			}
			err := km.Validate()
			if (err != nil) != tc.wantError {
				t.Fatalf("Validate()=%v, want error=%t", err, tc.wantError)
			}
			if tc.wantError && !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("error does not identify key: %v", err)
			}
		})
	}
}

func TestRefreshAndRerunBindings(t *testing.T) {
	km := defaultKeymap()
	if err := km.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := km.resolve("global", "ctrl+r"); got != "ctrl+r" {
		t.Fatalf("refresh: %q", got)
	}
	if got := km.resolve("runs", "r"); got != "r" {
		t.Fatalf("rerun: %q", got)
	}
}
