package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type keyList []string

func (k *keyList) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		var s string
		if err := n.Decode(&s); err != nil {
			return err
		}
		*k = []string{s}
	case yaml.SequenceNode:
		var v []string
		if err := n.Decode(&v); err != nil {
			return err
		}
		*k = v
	default:
		return fmt.Errorf("expected a key or list of keys")
	}
	return nil
}

type Keymap struct {
	bindings map[string]map[string][]string
}

func defaultKeymap() Keymap {
	return Keymap{bindings: map[string]map[string][]string{
		"global":        {"focus1": {"1"}, "focus2": {"2"}, "focus3": {"3"}, "focus4": {"4"}, "previousView": {"["}, "nextView": {"]"}, "search": {"/"}, "cancel": {"esc"}, "presets": {"p"}, "help": {"?"}, "quit": {"q", "ctrl+c"}, "nextPanel": {"tab"}, "previousPanel": {"shift+tab"}, "down": {"j", "down"}, "up": {"k", "up"}, "confirm": {"enter"}, "exportLogs": {"e"}, "openAzure": {"o"}, "refresh": {"ctrl+r"}, "autoRefresh": {"a"}, "followTask": {"f"}, "top": {"g"}, "bottom": {"G"}},
		"runs":          {"cancel": {"c"}, "rerun": {"r"}},
		"stages":        {"cancel": {"c"}},
		"cancelDialog":  {"confirm": {"enter"}, "cancel": {"esc"}},
		"rerunLoading":  {"cancel": {"esc"}},
		"preset":        {"cancel": {"esc"}, "edit": {"e"}, "confirm": {"enter"}, "down": {"down"}, "up": {"up"}, "clearInput": {"ctrl+u"}, "backspace": {"backspace"}},
		"presetEditor":  {"cancel": {"esc"}, "save": {"ctrl+s"}, "down": {"down", "j"}, "up": {"up", "k"}, "edit": {"enter"}},
		"stageSelector": {"cancel": {"esc"}, "confirm": {"enter"}, "down": {"down", "j"}, "up": {"up", "k"}, "toggleStage": {"space"}},
		"input":         {"cancel": {"esc"}, "confirm": {"enter"}, "backspace": {"backspace", "ctrl+h"}, "clearInput": {"ctrl+u"}},
		"search":        {"confirm": {"enter"}, "cancel": {"esc"}, "backspace": {"backspace", "ctrl+h"}, "clearInput": {"ctrl+u"}},
		"help":          {"help": {"?"}, "cancel": {"esc"}, "confirm": {"enter"}, "quit": {"q"}},
	}}
}

func normalizeKey(k string) string {
	if k == " " {
		return "space"
	}
	k = strings.TrimSpace(k)
	if len([]rune(k)) == 1 {
		return k
	}
	return strings.ToLower(k)
}

func (k Keymap) resolve(scope, key string) string {
	key = normalizeKey(key)
	defaults := defaultKeymap().bindings[scope]
	for action, keys := range k.bindings[scope] {
		if slices.Contains(keys, key) {
			return defaults[action][0]
		}
	}
	for action, keys := range defaults {
		for _, binding := range keys {
			if binding == key {
				if slices.Contains(k.bindings[scope][action], key) {
					return key
				}
				return "__unbound__"
			}
		}
	}
	return key
}

func (k Keymap) label(scope, action string) string {
	return strings.Join(k.bindings[scope][action], " / ")
}

// Validate rejects collisions between actions available in the same UI context.
// Popup scopes are exclusive; panel scopes also inherit global actions.
func (k Keymap) Validate() error {
	for scope, actions := range k.bindings {
		seen := map[string]string{}
		check := func(owner string, bindings map[string][]string) error {
			for action, keys := range bindings {
				for _, key := range keys {
					key = normalizeKey(key)
					if previous, ok := seen[key]; ok && previous != owner+"."+action {
						return fmt.Errorf("keymap conflict in %s: key %q is assigned to %s and %s.%s", scope, key, previous, owner, action)
					}
					seen[key] = owner + "." + action
				}
			}
			return nil
		}
		if scope == "runs" || scope == "stages" {
			if err := check("global", k.bindings["global"]); err != nil {
				return err
			}
		}
		if err := check(scope, actions); err != nil {
			return err
		}
	}
	return nil
}

func loadKeymap() (Keymap, error) {
	km := defaultKeymap()
	home, err := os.UserHomeDir()
	if err != nil {
		return km, err
	}
	path := filepath.Join(home, ".config", "azpipe", "keymap.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return km, km.Validate()
	}
	if err != nil {
		return km, err
	}
	var overrides map[string]map[string]keyList
	if err = yaml.Unmarshal(data, &overrides); err != nil {
		return km, fmt.Errorf("%s: %w", path, err)
	}
	for scope, actions := range overrides {
		defaults, ok := km.bindings[scope]
		if !ok {
			return km, fmt.Errorf("unknown keymap context %q", scope)
		}
		for action, keys := range actions {
			if _, ok := defaults[action]; !ok {
				return km, fmt.Errorf("unknown keymap action %s.%s", scope, action)
			}
			if len(keys) == 0 {
				return km, fmt.Errorf("empty keymap action %s.%s", scope, action)
			}
			normalized := make([]string, 0, len(keys))
			for _, key := range keys {
				key = normalizeKey(key)
				if key == "" || strings.ContainsAny(key, " \n\t") {
					return km, fmt.Errorf("invalid key %q", key)
				}
				normalized = append(normalized, key)
			}
			defaults[action] = normalized
		}
	}
	if err := km.Validate(); err != nil {
		return km, err
	}
	return km, nil
}
