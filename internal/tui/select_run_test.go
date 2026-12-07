package tui

import "testing"

func TestSelectRunResetsDependentState(t *testing.T) {
	m := model{selectedRun: 1, selectedRecord: 3, liveBusy: true, streamRunID: 42, streamBuffers: map[string]string{"task": "line"}, logText: "old"}
	m.selectRun(2)
	if m.selectedRun != 2 || m.selectedRecord != 0 || m.liveBusy || m.streamRunID != 0 || len(m.streamBuffers) != 0 || m.logText != "" {
		t.Fatal("run selection did not reset dependent state")
	}
}
