// Package config loads and validates named Azure DevOps pipeline presets.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Preset struct {
	Name           string            `yaml:"name"`
	Pipeline       int               `yaml:"pipeline"`
	Branch         string            `yaml:"branch"`
	Stages         []string          `yaml:"stages"`
	SelectedStages []string          `yaml:"selectedStages"`
	Parameters     map[string]any    `yaml:"parameters"`
	Variables      map[string]string `yaml:"variables"`
}
type RefreshConfig struct {
	Pipelines int `yaml:"pipelines"`
	Runs      int `yaml:"runs"`
	Tasks     int `yaml:"tasks"`
}
type LogsConfig struct {
	DownloadDir string `yaml:"downloadDir"`
}
type TUIConfig struct {
	LeftWidthPercent int `yaml:"leftWidthPercent"`
}
type Config struct {
	Organization string         `yaml:"organization"`
	Project      string         `yaml:"project"`
	Presets      []Preset       `yaml:"presets"`
	Pipelines    []int          `yaml:"pipelines"`
	RootFolder   string         `yaml:"rootFolder"`
	Refresh      *RefreshConfig `yaml:"refresh"`
	Logs         LogsConfig     `yaml:"logs"`
	TUI          TUIConfig      `yaml:"tui"`
}

func Load() (Config, error) {
	var c Config
	home, err := os.UserHomeDir()
	if err != nil {
		return c, err
	}
	path := filepath.Join(home, ".config", "azpipe", "config.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = yaml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if c.TUI.LeftWidthPercent != 0 && (c.TUI.LeftWidthPercent < 20 || c.TUI.LeftWidthPercent > 70) {
		return c, fmt.Errorf("tui.leftWidthPercent must be between 20 and 70")
	}
	if c.Refresh != nil {
		intervals := []int{c.Refresh.Pipelines, c.Refresh.Runs, c.Refresh.Tasks}
		for i, n := range intervals {
			if n < 0 {
				return c, fmt.Errorf("refresh interval %d must not be negative", i+1)
			}
		}
	}
	for _, id := range c.Pipelines {
		if id <= 0 {
			return c, fmt.Errorf("pipeline ID must be positive: %d", id)
		}
	}
	names := map[string]bool{}
	for i := range c.Presets {
		p := &c.Presets[i]
		if strings.TrimSpace(p.Name) == "" || p.Pipeline <= 0 {
			return c, fmt.Errorf("preset %d: name and positive pipeline ID required", i+1)
		}
		if names[strings.ToLower(p.Name)] {
			return c, fmt.Errorf("duplicate preset name: %s", p.Name)
		}
		names[strings.ToLower(p.Name)] = true
		if p.Branch == "" {
			p.Branch = "master"
		}
		if err := p.ValidateStages(); err != nil {
			return c, fmt.Errorf("preset %s: %w", p.Name, err)
		}
	}
	return c, nil
}

// EffectiveStages validates the selection; omitted selectedStages means all available stages.
func (p Preset) EffectiveStages() ([]string, error) {
	if len(p.Stages) == 0 {
		return nil, fmt.Errorf("stages must contain at least one stage")
	}
	allowed := map[string]bool{}
	for _, stage := range p.Stages {
		if strings.TrimSpace(stage) == "" || allowed[stage] {
			return nil, fmt.Errorf("empty or duplicate stage %q", stage)
		}
		allowed[stage] = true
	}
	selected := p.SelectedStages
	if selected == nil {
		selected = p.Stages
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("select at least one stage")
	}
	seen := map[string]bool{}
	for _, stage := range selected {
		if !allowed[stage] || seen[stage] {
			return nil, fmt.Errorf("unknown or duplicate selected stage %q", stage)
		}
		seen[stage] = true
	}
	return append([]string(nil), selected...), nil
}
func (p Preset) ValidateStages() error { _, err := p.EffectiveStages(); return err }
