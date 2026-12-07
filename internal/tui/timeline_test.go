package tui

import (
	"testing"
	"time"

	"azpipe/internal/azuredevops"
)

func TestTimelineTreeInfersUnambiguousJobParent(t *testing.T) {
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	records := []azuredevops.Record{
		{ID: "stage", Type: "Stage", StartTime: start, FinishTime: start.Add(time.Hour)},
		{ID: "job", Type: "Job", StartTime: start.Add(time.Minute)},
		{ID: "task", Type: "Task", ParentID: "job", StartTime: start.Add(2 * time.Minute)},
	}
	_, parents := timelineTree(records)
	if parents["job"] != "stage" {
		t.Fatalf("job parent=%q", parents["job"])
	}
	if parents["task"] != "job" {
		t.Fatalf("task parent=%q", parents["task"])
	}
}

func TestIsDescendant(t *testing.T) {
	cases := []struct {
		name            string
		parents         map[string]string
		child, ancestor string
		want            bool
	}{
		{"direct", map[string]string{"task": "job"}, "task", "job", true},
		{"nested", map[string]string{"task": "job", "job": "stage"}, "task", "stage", true},
		{"unrelated", map[string]string{"task": "job"}, "task", "other", false},
		{"same record", map[string]string{"task": "job"}, "task", "task", false},
		{"cycle", map[string]string{"a": "b", "b": "a"}, "a", "other", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isDescendant(tc.parents, tc.child, tc.ancestor); got != tc.want {
				t.Fatalf("got %t, want %t", got, tc.want)
			}
		})
	}
}
