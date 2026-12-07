package tui

import (
	"sort"

	"azpipe/internal/azuredevops"
)

func timelineTree(items []azuredevops.Record) ([]azuredevops.Record, map[string]string) {
	byID := map[string]azuredevops.Record{}
	for _, r := range items {
		byID[r.ID] = r
	}
	parent := map[string]string{}
	stages := []azuredevops.Record{}
	for _, r := range items {
		if r.Type == "Stage" {
			stages = append(stages, r)
		}
	}
	for _, r := range items {
		if r.ParentID != "" && r.ParentID != r.ID {
			if _, ok := byID[r.ParentID]; ok {
				parent[r.ID] = r.ParentID
				continue
			}
		}
		if r.Type != "Job" {
			continue
		}
		candidates := []azuredevops.Record{}
		for _, stage := range stages {
			if stage.StartTime.IsZero() || r.StartTime.IsZero() {
				continue
			}
			if r.StartTime.Before(stage.StartTime) {
				continue
			}
			if !stage.FinishTime.IsZero() && r.StartTime.After(stage.FinishTime) {
				continue
			}
			candidates = append(candidates, stage)
		}
		if len(candidates) == 1 {
			parent[r.ID] = candidates[0].ID
		}
	}
	children := map[string][]azuredevops.Record{}
	for _, r := range items {
		children[parent[r.ID]] = append(children[parent[r.ID]], r)
	}
	for key := range children {
		sort.SliceStable(children[key], func(i, j int) bool {
			x, y := children[key][i], children[key][j]
			if x.Order != y.Order {
				return x.Order < y.Order
			}
			if !x.StartTime.Equal(y.StartTime) && !x.StartTime.IsZero() && !y.StartTime.IsZero() {
				return x.StartTime.Before(y.StartTime)
			}
			return false
		})
	}
	// Stage roots first, then any records that cannot be linked reliably.
	roots := children[""]
	sort.SliceStable(roots, func(i, j int) bool {
		if roots[i].Type == "Stage" && roots[j].Type != "Stage" {
			return true
		}
		if roots[i].Type != "Stage" && roots[j].Type == "Stage" {
			return false
		}
		return roots[i].Order < roots[j].Order
	})
	children[""] = roots
	result := make([]azuredevops.Record, 0, len(items))
	visited := map[string]bool{}
	var walk func(string)
	walk = func(id string) {
		for _, r := range children[id] {
			if visited[r.ID] {
				continue
			}
			visited[r.ID] = true
			result = append(result, r)
			walk(r.ID)
		}
	}
	walk("")
	for _, r := range items {
		if !visited[r.ID] {
			result = append(result, r)
		}
	}
	return result, parent
}

// isDescendant reports whether child belongs below ancestor in the resolved
// Timeline hierarchy. It also terminates if the source contains a parent cycle.
func isDescendant(parents map[string]string, child, ancestor string) bool {
	if child == "" || ancestor == "" || child == ancestor {
		return false
	}
	seen := map[string]bool{}
	for id := parents[child]; id != "" && !seen[id]; id = parents[id] {
		if id == ancestor {
			return true
		}
		seen[id] = true
	}
	return false
}
