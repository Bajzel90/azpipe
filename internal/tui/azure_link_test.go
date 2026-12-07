package tui

import (
	"net/url"
	"testing"

	"azpipe/internal/azuredevops"
)

func TestAzureRecordURL(t *testing.T) {
	stage := azuredevops.Record{ID: "stage", Type: "Stage"}
	job := azuredevops.Record{ID: "job", ParentID: "stage", Type: "Job"}
	task := azuredevops.Record{ID: "task", ParentID: "job", Type: "Task"}
	base := "https://dev.azure.com/org/project"
	cases := []struct {
		record          azuredevops.Record
		records         []azuredevops.Record
		view, job, task string
	}{
		{task, []azuredevops.Record{stage, job, task}, "logs", "job", "task"},
		{job, []azuredevops.Record{stage, job, task}, "logs", "job", ""},
		{stage, []azuredevops.Record{stage, job, task}, "logs", "job", ""},
		{stage, []azuredevops.Record{stage, job, {ID: "job2", ParentID: "stage", Type: "Job"}}, "results", "", ""},
	}
	for _, tc := range cases {
		parsed, err := url.Parse(azureRecordURL(base, 42, tc.record, tc.records))
		if err != nil {
			t.Fatal(err)
		}
		q := parsed.Query()
		if q.Get("buildId") != "42" || q.Get("view") != tc.view || q.Get("j") != tc.job || q.Get("t") != tc.task {
			t.Errorf("wrong link: %s", parsed.String())
		}
	}
}
