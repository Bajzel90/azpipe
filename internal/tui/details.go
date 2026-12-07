package tui

import (
	"fmt"
	"strings"
	"time"
)

func (m model) runDetails() string {
	if len(m.runs) == 0 || m.selectedRun < 0 || m.selectedRun >= len(m.runs) {
		return "No run selected"
	}
	r := m.runs[m.selectedRun]
	duration := "Unknown"
	if !r.StartTime.IsZero() && !r.FinishTime.IsZero() {
		duration = r.FinishTime.Sub(r.StartTime).Round(time.Second).String()
	}
	return fmt.Sprintf("RUN DETAILS\n\nRun ID:       %d\nBuild:        %s\nStatus:       %s\nResult:       %s\nBranch:       %s\nCommit SHA:   %s\nTriggered by: %s\nReason:       %s\nQueued:       %s\nStarted:      %s\nFinished:     %s\nDuration:     %s\nTags:         %s", r.ID, r.BuildNumber, r.Status, runResult(r), branchName(r.SourceBranch), r.SourceVersion, requestedBy(r), r.Reason, detailTime(r.QueueTime), detailTime(r.StartTime), detailTime(r.FinishTime), duration, strings.Join(r.Tags, ", "))
}

func (m model) stageDetailsText() string {
	if len(m.records) == 0 || m.selectedRecord < 0 || m.selectedRecord >= len(m.records) {
		return "No stage, job or task selected"
	}
	rec := m.records[m.selectedRecord]
	duration := "Unknown"
	if !rec.StartTime.IsZero() && !rec.FinishTime.IsZero() {
		duration = rec.FinishTime.Sub(rec.StartTime).Round(time.Second).String()
	}
	logID := "None"
	if rec.Log != nil {
		logID = fmt.Sprint(rec.Log.ID)
	}
	return fmt.Sprintf("%s DETAILS\n\nName: %s\nID: %s\nParent ID: %s\nState: %s\nResult: %s\nStarted: %s\nFinished: %s\nDuration: %s\nLog ID: %s", strings.ToUpper(rec.Type), rec.Name, rec.ID, rec.ParentID, rec.State, rec.Result, detailTime(rec.StartTime), detailTime(rec.FinishTime), duration, logID)
}
