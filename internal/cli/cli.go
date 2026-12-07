// Package cli implements azpipe command-line operations.
package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"azpipe/internal/azuredevops"
	"azpipe/internal/config"
)

type multi []string

func (m *multi) String() string { return strings.Join(*m, ",") }

func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func params(values []string, variable bool) (map[string]any, error) {
	result := map[string]any{}
	for _, item := range values {
		key, value, ok := strings.Cut(item, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid KEY=VALUE: %s", item)
		}
		if variable {
			result[key] = map[string]any{"value": value}
			continue
		}
		if before, ok0 := strings.CutSuffix(value, ":bool"); ok0 {
			v := before
			if v != "true" && v != "false" {
				return nil, fmt.Errorf("invalid bool: %s", item)
			}
			result[key] = v == "true"
		} else if before0, ok1 := strings.CutSuffix(value, ":int"); ok1 {
			v := before0
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil || strconv.FormatInt(n, 10) != v {
				return nil, fmt.Errorf("invalid int: %s", item)
			}
			result[key] = n
		} else {
			result[key] = value
		}
	}
	return result, nil
}

func status(c *azuredevops.Client, id int) (string, string, error) {
	b, e := c.Request("GET", fmt.Sprintf("build/builds/%d", id), nil)
	if e != nil {
		return "", "", e
	}
	var v struct {
		Status string `json:"status"`
		Result string `json:"result"`
	}
	if e = json.Unmarshal(b, &v); e != nil {
		return "", "", e
	}
	result := v.Result
	if result == "" {
		result = "pending"
	}
	return v.Status, result, nil
}

// monitor watches run status. Live logs use SignalR in followBuild instead.
func monitor(c *azuredevops.Client, id, interval int) error {
	for {
		state, result, err := status(c, id)
		if err != nil {
			return err
		}
		fmt.Printf("Run: %d | Status: %s | Result: %s\n", id, state, result)
		if state == "completed" {
			if result != "succeeded" {
				return fmt.Errorf("run completed: %s", result)
			}
			return nil
		}
		time.Sleep(time.Duration(interval) * time.Second)
	}
}

// followBuild streams logs over SignalR and checks only run status over REST.
func Run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: azpipe PIPELINE_ID [options] | status|watch|steps|logs|follow RUN_ID | tui")
	}
	if args[0] == "preset" {
		return runPreset(args[1:])
	}
	command := "run"
	idText := args[0]
	args = args[1:]
	switch idText {
	case "status", "watch", "steps", "logs", "follow":
		command = idText
		if len(args) == 0 {
			return errors.New("missing RUN_ID")
		}
		idText = args[0]
		args = args[1:]
	}
	id, e := strconv.Atoi(idText)
	if e != nil || id <= 0 {
		return fmt.Errorf("invalid ID: %s", idText)
	}
	logID := 0
	if command == "logs" {
		if len(args) == 0 {
			return errors.New("missing LOG_ID")
		}
		logID, e = strconv.Atoi(args[0])
		if e != nil || logID < 0 {
			return errors.New("invalid LOG_ID")
		}
		args = args[1:]
	}
	fs := flag.NewFlagSet("azpipe", flag.ContinueOnError)
	org := fs.String("org", "", "")
	project := fs.String("project", "", "")
	branch := fs.String("branch", "master", "")
	stagesFlag := fs.String("stages", "", "")
	follow := fs.Bool("follow", false, "")
	interval := fs.Int("interval", 10, "")
	var ps, vs multi
	fs.Var(&ps, "param", "")
	fs.Var(&vs, "var", "")
	if e = fs.Parse(args); e != nil {
		return e
	}
	if len(fs.Args()) != 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if *interval < 1 {
		return errors.New("interval must be positive")
	}
	resolvedOrg, resolvedProject, err := resolveConnection(*org, *project)
	if err != nil {
		return err
	}
	c, e := azuredevops.New(resolvedOrg, resolvedProject)
	if e != nil {
		return e
	}
	switch command {
	case "status":
		state, result, e := status(c, id)
		if e == nil {
			fmt.Printf("Run: %d | Status: %s | Result: %s\n", id, state, result)
		}
		return e
	case "watch":
		return monitor(c, id, *interval)
	case "follow":
		return followBuild(c, id)
	case "steps":
		records, e := c.Records(id)
		if e != nil {
			return e
		}
		fmt.Println("TYPE\tNAME\tSTATE\tRESULT\tLOG_ID")
		for _, r := range records {
			if r.Type != "Stage" && r.Type != "Job" && r.Type != "Task" {
				continue
			}
			logID := "-"
			if r.Log != nil {
				logID = strconv.Itoa(r.Log.ID)
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%s\n", r.Type, r.Name, r.State, r.Result, logID)
		}
		return nil
	case "logs":
		text, e := c.Log(id, logID)
		if e == nil {
			fmt.Print(text)
		}
		return e
	}
	p, e := params(ps, false)
	if e != nil {
		return e
	}
	v, e := params(vs, true)
	if e != nil {
		return e
	}
	body := map[string]any{"resources": map[string]any{"repositories": map[string]any{"self": map[string]any{"refName": "refs/heads/" + *branch}}}, "templateParameters": p, "variables": v}
	if *stagesFlag != "" {
		selected := strings.Split(*stagesFlag, ",")
		skip, e := c.StagesToSkip(id, body, selected)
		if e != nil {
			return e
		}
		body["stagesToSkip"] = skip
		if err := confirmProd(selected); err != nil {
			return err
		}
	}
	raw, e := c.Request("POST", fmt.Sprintf("pipelines/%d/runs", id), body)
	if e != nil {
		return e
	}
	var response struct {
		ID    int    `json:"id"`
		URL   string `json:"url"`
		Links struct {
			Web struct {
				Href string `json:"href"`
			} `json:"web"`
		} `json:"_links"`
	}
	if e = json.Unmarshal(raw, &response); e != nil {
		return e
	}
	if response.ID <= 0 {
		return errors.New("queue response missing run ID")
	}
	link := response.Links.Web.Href
	if link == "" {
		link = response.URL
	}
	fmt.Printf("Run: %d\nURL: %s\n", response.ID, link)
	if *follow {
		return followBuild(c, response.ID)
	}
	return nil
}

// resolveConnection uses explicit CLI values first, then local configuration.
func resolveConnection(org, project string) (string, string, error) {
	if org != "" && project != "" {
		return org, project, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return "", "", err
	}
	if org == "" {
		org = cfg.Organization
	}
	if project == "" {
		project = cfg.Project
	}
	if org == "" || project == "" {
		return "", "", errors.New("organization and project required: set --org/--project or ~/.config/azpipe/config.yaml")
	}
	return org, project, nil
}

func runPreset(args []string) error {
	if len(args) < 2 || args[0] != "run" {
		return errors.New("usage: azpipe preset run NAME [--stages DEV,TEST|all]")
	}
	name := args[1]
	fs := flag.NewFlagSet("preset run", flag.ContinueOnError)
	stages := fs.String("stages", "", "selected stages (comma separated or all)")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if len(fs.Args()) != 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var preset *config.Preset
	for i := range cfg.Presets {
		if cfg.Presets[i].Name == name {
			preset = &cfg.Presets[i]
			break
		}
	}
	if preset == nil {
		return fmt.Errorf("preset %q not found", name)
	}
	selected, err := preset.EffectiveStages()
	if err != nil {
		return err
	}
	if *stages == "all" {
		selected = append([]string(nil), preset.Stages...)
	} else if *stages != "" {
		selected = strings.Split(*stages, ",")
		candidate := *preset
		candidate.SelectedStages = selected
		if err = candidate.ValidateStages(); err != nil {
			return err
		}
	}
	org, project := cfg.Organization, cfg.Project
	if org == "" {
		return fmt.Errorf("organization is required in ~/.config/azpipe/config.yaml")
	}
	if project == "" {
		return fmt.Errorf("project is required in ~/.config/azpipe/config.yaml")
	}
	client, err := azuredevops.New(org, project)
	if err != nil {
		return err
	}
	if err := confirmProd(selected); err != nil {
		return err
	}
	id, err := client.QueuePreset(preset.Pipeline, preset.Branch, selected, preset.Parameters, preset.Variables)
	if err == nil {
		fmt.Printf("Run: %d\n", id)
	}
	return err
}

func confirmProd(stages []string) error {
	for _, stage := range stages {
		if strings.Contains(strings.ToLower(stage), "prod") {
			fmt.Print("Type RUN-PROD to confirm: ")
			input, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if strings.TrimSpace(input) != "RUN-PROD" {
				return errors.New("cancelled")
			}
			return nil
		}
	}
	return nil
}
