// Package azuredevops provides Azure DevOps authentication and REST API access.
package azuredevops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Microsoft Entra azureDevOpsResourceID ID for Azure DevOps.
// https://learn.microsoft.com/en-us/azure/devops/cli/entra-tokens
const azureDevOpsResourceID = "499b84ac-1321-427f-aa17-267ca6975798"

type Pipeline struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
}
type Run struct {
	ID            int       `json:"id"`
	BuildNumber   string    `json:"buildNumber"`
	Status        string    `json:"status"`
	Result        *string   `json:"result"`
	SourceBranch  string    `json:"sourceBranch"`
	SourceVersion string    `json:"sourceVersion"`
	Tags          []string  `json:"tags"`
	QueueTime     time.Time `json:"queueTime"`
	StartTime     time.Time `json:"startTime"`
	FinishTime    time.Time `json:"finishTime"`
	Reason        string    `json:"reason"`
	RequestedFor  struct {
		DisplayName string `json:"displayName"`
	} `json:"requestedFor"`
}
type Record struct {
	ID         string    `json:"id"`
	ParentID   string    `json:"parentId"`
	Order      int       `json:"order"`
	StartTime  time.Time `json:"startTime"`
	FinishTime time.Time `json:"finishTime"`
	Type       string    `json:"type"`
	Name       string    `json:"name"`
	Identifier string    `json:"identifier"`
	State      string    `json:"state"`
	Result     string    `json:"result"`
	Log        *struct {
		ID int `json:"id"`
	} `json:"log"`
}
type Client struct {
	Org, Project, Token string
	HTTP                *http.Client
}

func Authenticate() (string, error) {
	cmd := exec.Command("az", "account", "get-access-token", "--resource", azureDevOpsResourceID, "--query", "accessToken", "-o", "tsv")
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("azure CLI authentication: %w: %s", err, strings.TrimSpace(string(b)))
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", errors.New("azure CLI returned empty token")
	}
	return t, nil
}

// apiURL builds a project-scoped REST URL and preserves explicit API versions.
func (a *Client) apiURL(path string) string {
	endpoint := fmt.Sprintf("https://dev.azure.com/%s/%s/_apis/%s", url.PathEscape(a.Org), url.PathEscape(a.Project), path)
	if strings.Contains(path, "api-version=") {
		return endpoint
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	return endpoint + separator + "api-version=7.1"
}

// doRequest handles project-scoped HTTP requests. Callers retain their own
// response decoding and status-specific error messages.
func (a *Client) doRequest(ctx context.Context, method, path string, body any) ([]byte, http.Header, int, error) {
	var input io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, nil, 0, err
		}
		input = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.apiURL(path), input)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, nil, 0, err
	}
	return data, resp.Header, resp.StatusCode, nil
}

func (a *Client) get(path string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, _, status, err := a.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(data)))
	}
	if text, ok := out.(*string); ok {
		*text = string(data)
		return nil
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("empty JSON response from %s (HTTP %d)", a.apiURL(path), status)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode JSON from %s: %w", a.apiURL(path), err)
	}
	return nil
}

func (a *Client) Pipelines(rootFolder string, ids []int) ([]Pipeline, error) {
	if len(ids) > 0 {
		result := make([]Pipeline, 0, len(ids))
		seen := map[int]bool{}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			var d struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
				Path string `json:"path"`
			}
			if err := a.get(fmt.Sprintf("build/definitions/%d", id), &d); err != nil {
				return nil, fmt.Errorf("pipeline %d: %w", id, err)
			}
			result = append(result, Pipeline{ID: d.ID, Name: d.Name, Folder: d.Path})
		}
		return result, nil
	}
	if strings.TrimSpace(rootFolder) == "" {
		return nil, fmt.Errorf("configure rootFolder or pipelines to list pipelines")
	}
	rootFolder = strings.Trim(strings.ReplaceAll(rootFolder, "/", `\`), `\`)
	rootPath := `\` + rootFolder
	rootKey := strings.ToLower(rootFolder)
	// Query the requested folder directly instead of relying on a partial
	// organization-wide list. Enumerate nested folders separately.
	folders := []string{rootPath}
	discovered := map[string]bool{rootKey: true}
	for i := 0; i < len(folders); i++ {
		parent := folders[i]
		var folderResponse struct {
			Value []struct {
				Path string `json:"path"`
			} `json:"value"`
		}
		if _, err := a.getPage("build/folders/"+url.PathEscape(parent)+"?api-version=7.1-preview.2", &folderResponse); err != nil {
			return nil, fmt.Errorf("list folders under %s: %w", parent, err)
		}
		parentKey := strings.ToLower(strings.Trim(strings.ReplaceAll(parent, "/", `\`), `\`))
		for _, f := range folderResponse.Value {
			normalized := strings.ToLower(strings.Trim(strings.ReplaceAll(f.Path, "/", `\`), `\`))
			if normalized == parentKey || !strings.HasPrefix(normalized, parentKey+`\`) || discovered[normalized] {
				continue
			}
			discovered[normalized] = true
			folders = append(folders, f.Path)
		}
	}
	result := []Pipeline{}
	seen := map[int]bool{}
	seenFolders := map[string]bool{}
	for _, folder := range folders {
		canonical := strings.ToLower(strings.Trim(strings.ReplaceAll(folder, "/", ``), ``))
		if seenFolders[canonical] {
			continue
		}
		seenFolders[canonical] = true
		continuation := ""
		for {
			path := "build/definitions?path=" + url.QueryEscape(folder) + "&$top=100"
			if continuation != "" {
				path += "&continuationToken=" + url.QueryEscape(continuation)
			}
			var response struct {
				Value []struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
					Path string `json:"path"`
				} `json:"value"`
			}
			next, err := a.getPage(path, &response)
			if err != nil {
				return nil, fmt.Errorf("definitions in %s: %w", folder, err)
			}
			for _, d := range response.Value {
				normalized := strings.ToLower(strings.Trim(strings.ReplaceAll(d.Path, "/", ``), ``))
				if normalized != canonical || seen[d.ID] {
					continue
				}
				seen[d.ID] = true
				result = append(result, Pipeline{ID: d.ID, Name: d.Name, Folder: d.Path})
			}
			if next == "" {
				break
			}
			if next == continuation {
				return nil, fmt.Errorf("repeated continuation token for %s", folder)
			}
			continuation = next
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("no definitions found in %s or its %d subfolders", rootFolder, len(seenFolders)-1)
	}
	return result, nil
}

func (a *Client) getPage(path string, out any) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	data, headers, status, err := a.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(data)))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return "", fmt.Errorf("decode definitions: %w", err)
	}
	return headers.Get("x-ms-continuationtoken"), nil
}

func (a *Client) Runs(id int) ([]Run, error) {
	var v struct {
		Value []Run `json:"value"`
	}
	err := a.get(fmt.Sprintf("build/builds?definitions=%d&$top=30&queryOrder=queueTimeDescending", id), &v)
	return v.Value, err
}

func (a *Client) Records(id int) ([]Record, error) {
	var v struct {
		Records []Record `json:"records"`
	}
	err := a.get(fmt.Sprintf("build/builds/%d/timeline", id), &v)
	return v.Records, err
}

func (a *Client) Log(id, logID int) (string, error) {
	var text string
	err := a.get(fmt.Sprintf("build/builds/%d/logs/%d", id, logID), &text)
	return text, err
}

func New(org, project string) (*Client, error) {
	t, e := Authenticate()
	if e != nil {
		return nil, e
	}
	return &Client{Org: org, Project: project, Token: t, HTTP: &http.Client{Timeout: 25 * time.Second}}, nil
}

func (a *Client) Request(method, path string, body any) ([]byte, error) {
	data, _, status, err := a.doRequest(context.Background(), method, path, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", status, string(data))
	}
	return data, nil
}

// QueuePreset queues a run using typed YAML parameters without changing them.
func (a *Client) QueuePreset(pipelineID int, branch string, stages []string, parameters map[string]any, variables map[string]string) (int, error) {
	vars := map[string]any{}
	for key, value := range variables {
		vars[key] = map[string]any{"value": value}
	}
	body := presetRunBody(branch, parameters, vars)
	if len(stages) > 0 {
		skip, err := a.StagesToSkip(pipelineID, body, stages)
		if err != nil {
			return 0, err
		}
		body["stagesToSkip"] = skip
	}
	raw, err := a.Request("POST", fmt.Sprintf("pipelines/%d/runs", pipelineID), body)
	if err != nil {
		return 0, err
	}
	var result struct {
		ID int `json:"id"`
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return 0, err
	}
	if result.ID <= 0 {
		return 0, fmt.Errorf("queue response missing run ID")
	}
	return result.ID, nil
}

func presetRunBody(branch string, parameters map[string]any, vars map[string]any) map[string]any {
	if parameters == nil {
		parameters = map[string]any{}
	}
	return map[string]any{"resources": map[string]any{"repositories": map[string]any{"self": map[string]any{"refName": "refs/heads/" + branch}}}, "templateParameters": parameters, "variables": vars}
}

// PreviewRerunStages returns the stage IDs from the expanded pipeline YAML.
func (a *Client) PreviewRerunStages(pipelineID int, branch string, parameters map[string]any) ([]string, error) {
	return a.previewStageIDs(pipelineID, presetRunBody(branch, parameters, map[string]any{}))
}

// StagesToSkip resolves stage names against the expanded YAML of this run.
func (a *Client) StagesToSkip(pipelineID int, body map[string]any, stages []string) ([]string, error) {
	if len(stages) == 0 {
		return nil, fmt.Errorf("select at least one stage")
	}
	available, err := a.previewStageIDs(pipelineID, body)
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	for _, stage := range stages {
		if stage == "" || selected[stage] {
			return nil, fmt.Errorf("empty or duplicate stage %q", stage)
		}
		selected[stage] = true
	}
	found := map[string]int{}
	skip := []string{}
	for _, stage := range available {
		if selected[stage] {
			found[stage]++
		} else {
			skip = append(skip, stage)
		}
	}
	for _, stage := range stages {
		if found[stage] != 1 {
			return nil, fmt.Errorf("stage %q not found uniquely in pipeline %d", stage, pipelineID)
		}
	}
	return skip, nil
}

func (a *Client) previewStageIDs(pipelineID int, body map[string]any) ([]string, error) {
	raw, err := a.Request("POST", fmt.Sprintf("pipelines/%d/preview", pipelineID), body)
	if err != nil {
		return nil, err
	}
	var preview struct {
		FinalYAML string `json:"finalYaml"`
	}
	if err = json.Unmarshal(raw, &preview); err != nil {
		return nil, err
	}
	var expanded struct {
		Stages []struct {
			Stage string `yaml:"stage"`
		} `yaml:"stages"`
	}
	if err = yaml.Unmarshal([]byte(preview.FinalYAML), &expanded); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(expanded.Stages))
	for _, item := range expanded.Stages {
		ids = append(ids, item.Stage)
	}
	return ids, nil
}

// RunConfiguration retrieves the exact template parameters and repository ref
// recorded by the selected pipeline run. Missing parameters are not guessed.
func (a *Client) RunConfiguration(runID int) (int, string, map[string]any, error) {
	var build struct {
		Definition struct {
			ID int `json:"id"`
		} `json:"definition"`
		SourceBranch string `json:"sourceBranch"`
	}
	if err := a.get(fmt.Sprintf("build/builds/%d", runID), &build); err != nil {
		return 0, "", nil, err
	}
	if build.Definition.ID <= 0 {
		return 0, "", nil, fmt.Errorf("run %d has no pipeline definition", runID)
	}
	var run struct {
		TemplateParameters map[string]any `json:"templateParameters"`
		Resources          struct {
			Repositories map[string]struct {
				RefName string `json:"refName"`
			} `json:"repositories"`
		} `json:"resources"`
	}
	if err := a.get(fmt.Sprintf("pipelines/%d/runs/%d", build.Definition.ID, runID), &run); err != nil {
		return 0, "", nil, fmt.Errorf("load run parameters: %w", err)
	}
	if run.TemplateParameters == nil {
		return 0, "", nil, fmt.Errorf("run %d does not expose templateParameters; rerun canceled to avoid losing parameters", runID)
	}
	ref := build.SourceBranch
	if self, ok := run.Resources.Repositories["self"]; ok && self.RefName != "" {
		ref = self.RefName
	}
	branch, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok || branch == "" {
		return 0, "", nil, fmt.Errorf("run %d does not have a supported branch ref", runID)
	}
	return build.Definition.ID, branch, run.TemplateParameters, nil
}

// CancelStage cancels a single stage without canceling the entire build.
func (a *Client) CancelStage(runID int, stageRefName string) error {
	if runID <= 0 || stageRefName == "" {
		return fmt.Errorf("invalid run ID or stage reference")
	}
	_, err := a.Request(http.MethodPatch, fmt.Sprintf("build/builds/%d/stages/%s", runID, url.PathEscape(stageRefName)), map[string]string{"state": "cancel"})
	return err
}

func (a *Client) CancelRun(runID int) error {
	if runID <= 0 {
		return fmt.Errorf("invalid run ID")
	}
	_, err := a.Request(http.MethodPatch, fmt.Sprintf("build/builds/%d", runID), map[string]string{"status": "cancelling"})
	return err
}
