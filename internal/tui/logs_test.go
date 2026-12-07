package tui

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"azpipe/internal/azuredevops"
)

type logExportTransport func(*http.Request) (*http.Response, error)

func (f logExportTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSaveRecordLogsKeepsTimestampsAndFiltersNoise(t *testing.T) {
	const stamp = "2026-12-10T20:04:20.5555312Z "
	const offsetStamp = "2026-12-10T21:04:21+01:00 "
	const raw = stamp + "##[section]Starting: Check\r\n" +
		stamp + "\x1b[32mOK\x1b[0m\r\n" +
		stamp + "\x1b[0m\r\n" +
		stamp + "=== agent.example.org ===\r\n" +
		offsetStamp + "\x1b[2J\x1b]0;ignored\aDone\tchecking\x00\r\n" +
		"Continuation\r\n"
	client := &azuredevops.Client{Org: "org", Project: "project", HTTP: &http.Client{
		Transport: logExportTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || !strings.HasSuffix(req.URL.Path, "/build/builds/42/logs/27") {
				t.Fatalf("unexpected log request: %s %s", req.Method, req.URL.Path)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(raw))}, nil
		}),
	}}
	record := azuredevops.Record{ID: "task", Type: "Task", Name: "Check", Result: "succeeded"}
	record.Log = &struct {
		ID int `json:"id"`
	}{ID: 27}
	path, err := saveRecordLogs(client, t.TempDir(), "Pipeline", azuredevops.Run{ID: 42}, record, []azuredevops.Record{record})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("export permissions: %04o", info.Mode().Perm())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Pipeline: Pipeline\nRun: 42\nTask: Check\nStatus: succeeded\n\n" +
		"========================================\nTask: Check\nSTATUS: succeeded\nLOG ID: 27\n========================================\n" +
		stamp + "##[section]Starting: Check\n" + stamp + "OK\n" + offsetStamp + "Done checking\nContinuation\n\n"
	if string(got) != want {
		t.Fatalf("export = %q, want %q", got, want)
	}
}
