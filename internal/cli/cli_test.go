package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParams(t *testing.T) {
	cases := []struct {
		name     string
		values   []string
		variable bool
		want     map[string]any
		wantErr  bool
	}{
		{name: "plain", values: []string{"name=hello=world"}, want: map[string]any{"name": "hello=world"}},
		{name: "bool", values: []string{"enabled=true:bool"}, want: map[string]any{"enabled": true}},
		{name: "integer", values: []string{"count=42:int"}, want: map[string]any{"count": int64(42)}},
		{name: "variable", values: []string{"env=dev"}, variable: true, want: map[string]any{"env": map[string]any{"value": "dev"}}},
		{name: "missing separator", values: []string{"broken"}, wantErr: true},
		{name: "empty key", values: []string{"=value"}, wantErr: true},
		{name: "invalid bool", values: []string{"flag=yes:bool"}, wantErr: true},
		{name: "invalid integer", values: []string{"count=abc:int"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := params(tc.values, tc.variable)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error=%v, wantErr=%t", err, tc.wantErr)
			}
			if err == nil && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%#v, want=%#v", got, tc.want)
			}
		})
	}
}

func TestResolveConnection(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "azpipe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("organization: from-config\nproject: config-project\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ org, project, wantOrg, wantProject string }{
		{"", "", "from-config", "config-project"},
		{"explicit", "", "explicit", "config-project"},
		{"", "explicit", "from-config", "explicit"},
		{"explicit", "override", "explicit", "override"},
	} {
		org, project, err := resolveConnection(tc.org, tc.project)
		if err != nil || org != tc.wantOrg || project != tc.wantProject {
			t.Fatalf("resolveConnection(%q,%q)=(%q,%q,%v)", tc.org, tc.project, org, project, err)
		}
	}
}

func TestResolveConnectionMissingConfig(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, _, err := resolveConnection("", "")
	if err == nil || !strings.Contains(err.Error(), "organization and project required") {
		t.Fatalf("unexpected error: %v", err)
	}
}
