package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"azpipe/internal/config"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPresetModeValues(t *testing.T) {
	cases := []struct {
		name string
		mode int
		want int
	}{
		{"closed", presetModeClosed, 0},
		{"search", presetModeSearch, 1},
		{"details", presetModeDetails, 2},
		{"queueing", presetModeQueueing, 3},
		{"editor", presetModeEditor, 4},
		{"input", presetModeInput, 5},
		{"stages", presetModeStages, 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mode != tc.want {
				t.Fatalf("mode=%d, want %d", tc.mode, tc.want)
			}
		})
	}
}

func TestConfiguredPresetRequiresProdConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		selected    []string
		wantConfirm bool
	}{
		{"prod", []string{"Prod"}, true},
		{"mixed case", []string{"prePROD"}, true},
		{"dev", []string{"Dev"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := model{
				keys: defaultKeymap(), presetMode: presetModeDetails, presetSelected: 0,
				presetDraft: config.Preset{Name: "sample", Pipeline: 1, Stages: []string{"Dev", "Prod", "prePROD"}, SelectedStages: tc.selected},
			}
			next, cmd := m.presetKeys(tea.KeyMsg{Type: tea.KeyEnter})
			got := next.(model)
			if tc.wantConfirm {
				if got.presetMode != presetModeConfirmProd || cmd != nil {
					t.Fatalf("queued without confirmation: mode=%d", got.presetMode)
				}
				next, cmd = got.presetKeys(tea.KeyMsg{Type: tea.KeyEnter})
				if cmd != nil || next.(model).presetMode != presetModeConfirmProd {
					t.Fatal("blank confirmation queued")
				}
				got.presetInput = "RUN-PROD"
				next, cmd = got.presetKeys(tea.KeyMsg{Type: tea.KeyEnter})
				if cmd == nil || next.(model).presetMode != presetModeQueueing {
					t.Fatal("valid confirmation did not queue")
				}
			} else if got.presetMode != presetModeQueueing || cmd == nil {
				t.Fatal("dev preset did not queue")
			}
		})
	}
}

func TestPresetPopupShowsMultilineParameters(t *testing.T) {
	m := model{
		width: 120, keys: defaultKeymap(), presetMode: presetModeEditor,
		presetDraft: config.Preset{Name: "example", Pipeline: 1, Stages: []string{"Dev"}, SelectedStages: []string{"Dev"}, Parameters: map[string]any{"environments": []string{"DEV", "TEST", "PROD"}}, Variables: map[string]string{"branch": "main"}},
	}
	for _, mode := range []int{presetModeEditor, presetModeDetails} {
		m.presetMode = mode
		text := m.presetPopup()
		for _, want := range []string{"- DEV", "    - TEST", "    - PROD", "main"} {
			if !strings.Contains(text, want) {
				t.Fatalf("mode %d missing %q in %q", mode, want, text)
			}
		}
		if strings.Contains(text, "[hidden]") {
			t.Fatalf("mode %d hides parameters", mode)
		}
	}
	m.presetMode = presetModeInput
	m.presetField = 4 // First parameter after Name, Pipeline, Branch and Stages.
	m.presetInput = "[DEV, TEST, PROD]"
	if text := m.presetPopup(); !strings.Contains(text, "[DEV, TEST, PROD]_") {
		t.Fatalf("input not visible: %q", text)
	}
}

func TestPresetYAMLTypePreservation(t *testing.T) {
	original := "- name: DEV\r\n  server: one\r\n"
	unchanged, err := parsePresetYAML(presetYAMLText(original), original)
	if err != nil || unchanged != original {
		t.Fatalf("string changed: %#v, %v", unchanged, err)
	}
	changed, err := parsePresetYAML("- name: TEST\n  server: two", original)
	if err != nil || changed != "- name: TEST\n  server: two" {
		t.Fatalf("string type lost: %#v, %v", changed, err)
	}
	structured, err := parsePresetYAML("- name: TEST\n  server: two", []any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := structured.([]any); !ok {
		t.Fatalf("list type lost: %T", structured)
	}
	if _, err := parsePresetYAML("[broken", []any{}); err == nil {
		t.Fatal("invalid YAML accepted")
	}
}

func TestPresetYAMLCancelDoesNotChangeDraft(t *testing.T) {
	m := model{
		keys: defaultKeymap(), presetMode: presetModeYAML,
		presetDraft: config.Preset{Parameters: map[string]any{"environments": "original"}},
	}
	m.presetYAMLKey = "environments"
	next, _ := m.presetKeys(tea.KeyMsg{Type: tea.KeyEsc})
	got := next.(model)
	if got.presetMode != presetModeEditor || got.presetDraft.Parameters["environments"] != "original" {
		t.Fatal("cancel changed parameter")
	}
}

func TestPresetYAMLLoadsAllLines(t *testing.T) {
	var lines []string
	for i := range 80 {
		lines = append(lines, fmt.Sprintf("- name: environment-%d", i))
	}
	original := strings.Join(lines, "\n")
	m := model{
		width: 100, height: 30, keys: defaultKeymap(), presetMode: presetModeEditor,
		presetField: 4,
		presetDraft: config.Preset{Parameters: map[string]any{"environments": original}},
	}
	next, _ := m.presetKeys(tea.KeyMsg{Type: tea.KeyEnter})
	got := next.(model)
	if got.presetMode != presetModeYAML {
		t.Fatalf("editor mode: %d", got.presetMode)
	}
	if got.presetYAML.Value() != original {
		t.Fatalf("document truncated: got %d bytes, want %d", len(got.presetYAML.Value()), len(original))
	}
	if got.presetYAML.LineCount() != len(lines) {
		t.Fatalf("lines: %d, want %d", got.presetYAML.LineCount(), len(lines))
	}
	got.presetYAML.SetValue(original + "\n- name: final")
	next, _ = got.presetKeys(tea.KeyMsg{Type: tea.KeyCtrlS})
	got = next.(model)
	if got.presetMode != presetModeEditor || got.presetDraft.Parameters["environments"] != original+"\n- name: final" {
		t.Fatal("saving did not preserve all lines")
	}
}

func TestPresetParameterEditorByType(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{"hello", "input"},
		{"- name: DEV", "input"},
		{"one\ntwo", "yaml"},
		{true, "toggle"},
		{int(42), "input"},
		{float64(1.5), "input"},
		{[]any{"a"}, "yaml"},
		{map[string]any{"a": 1}, "yaml"},
	}
	for _, tc := range cases {
		if got := presetParameterEditor(tc.value); got != tc.want {
			t.Errorf("%T: got %s, want %s", tc.value, got, tc.want)
		}
	}
}

func TestPresetScalarPreservesType(t *testing.T) {
	cases := []struct {
		input    string
		original any
		want     any
	}{
		{"true", "false", "true"},
		{"123", int(1), int(123)},
		{"2.5", float64(1), float64(2.5)},
		{"- name: DEV", "old", "- name: DEV"},
	}
	for _, tc := range cases {
		got, err := parsePresetScalar(tc.input, tc.original)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %#v, %v", tc.input, got, err)
		}
	}
	for _, tc := range []struct {
		input    string
		original any
	}{{"abc", 1}, {"9999999999999999999999999999", int64(1)}, {"NaN-text", float64(1)}} {
		if _, err := parsePresetScalar(tc.input, tc.original); err == nil {
			t.Errorf("accepted %q", tc.input)
		}
	}
}

func TestPresetBooleanToggle(t *testing.T) {
	m := model{
		keys: defaultKeymap(), presetMode: presetModeEditor, presetField: 4,
		presetDraft: config.Preset{Parameters: map[string]any{"enabled": true}},
	}
	next, _ := m.presetKeys(tea.KeyMsg{Type: tea.KeyEnter})
	got := next.(model)
	if got.presetMode != presetModeEditor || got.presetDraft.Parameters["enabled"] != false {
		t.Fatal("boolean did not toggle")
	}
}
