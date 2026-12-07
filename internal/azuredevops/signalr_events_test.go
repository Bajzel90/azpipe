package azuredevops

import "testing"

func TestSafeSignalREventName(t *testing.T) {
	cases := []struct{ hub, event, want string }{
		{"builddetailhub", "logConsoleLines", "builddetailhub.logConsoleLines"},
		{"builddetailhub", "timelineRecordsUpdated", "builddetailhub.timelineRecordsUpdated"},
		{"builddetailhub", "buildUpdated", "builddetailhub.buildUpdated"},
		{"TaskAgentPoolHub", "notifyAgentRequestQueued", "taskagentpoolhub.notifyAgentRequestQueued"},
		{"builddetailhub", "secret-value", "other (name suppressed)"},
	}
	for _, tc := range cases {
		if got := safeSignalREventName(tc.hub, tc.event); got != tc.want {
			t.Errorf("%s.%s: got %q, want %q", tc.hub, tc.event, got, tc.want)
		}
	}
}
