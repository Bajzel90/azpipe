package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"azpipe/internal/azuredevops"

	tea "github.com/charmbracelet/bubbletea"
)

func TestStopStreamInvalidatesSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	m := model{}
	m.streamGeneration = 4
	m.streamRunID = 12
	m.streamCancel = cancel
	m.streamBuffers = map[string]string{"task": "line"}
	m.streamEvents = make(chan tea.Msg, 1)
	m.streamReconnectAt = time.Now().Add(time.Minute)
	m.stopStream()
	if ctx.Err() != context.Canceled {
		t.Fatal("stream context was not canceled")
	}
	if m.streamGeneration != 5 || m.streamRunID != 0 || m.streamCancel != nil || m.streamEvents != nil || len(m.streamBuffers) != 0 || !m.streamReconnectAt.IsZero() {
		t.Fatal("stream state not reset")
	}
}

func TestStaleStreamMessagesAreIgnored(t *testing.T) {
	m := model{streamGeneration: 3, streamRunID: 42, streamBuffers: map[string]string{}}
	cases := []streamMsg{
		{runID: 41, generation: 3, lines: azuredevops.LiveLines{StepRecordID: "task", Lines: []string{"old"}}},
		{runID: 42, generation: 2, lines: azuredevops.LiveLines{StepRecordID: "task", Lines: []string{"old"}}},
	}
	for _, msg := range cases {
		next, cmd := m.handleStream(msg)
		updated := next.(model)
		if cmd != nil || len(updated.streamBuffers) != 0 {
			t.Fatal("stale stream event changed state")
		}
	}
}

func TestBoundedLiveLog(t *testing.T) {
	const limit = 256 * 1024
	if got := boundedLiveLog("short"); got != "short" {
		t.Fatalf("short log changed: %q", got)
	}
	text := strings.Repeat("line\n", 60000)
	got := boundedLiveLog(text)
	if len(got) > limit || !strings.HasSuffix(got, "line\n") || strings.HasPrefix(got, "ine") {
		t.Fatalf("invalid bounded tail: len=%d", len(got))
	}
}
