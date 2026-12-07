package tui

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"azpipe/internal/config"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"gopkg.in/yaml.v3"
)

// Preset modes describe the current step of the preset selection/editor flow.
// Keep the existing values to preserve behavior and compatibility with model state.
const (
	presetModeClosed = iota
	presetModeSearch
	presetModeDetails
	presetModeQueueing
	presetModeEditor
	presetModeInput
	presetModeStages
	presetModeConfirmProd
	presetModeYAML
)

type presetQueuedMsg struct {
	pipelineID, runID int
	err               error
}

func (m model) queuePreset() tea.Cmd {
	p := m.presetDraft
	return func() tea.Msg {
		stages, err := p.EffectiveStages()
		if err != nil {
			return presetQueuedMsg{p.Pipeline, 0, err}
		}
		id, err := m.api.QueuePreset(p.Pipeline, p.Branch, stages, p.Parameters, p.Variables)
		return presetQueuedMsg{p.Pipeline, id, err}
	}
}

func (m model) matchingPresets() []int {
	names := make([]string, len(m.presets))
	for i, p := range m.presets {
		names[i] = p.Name
	}
	return rankMatches(m.presetQuery, names)
}

func (m model) presetPopup() string {
	maxWidth := max(20, m.width-12)
	lines := []string{"RUN PRESET", ""}
	addPlain := func(rows ...string) {
		for _, row := range rows {
			lines = append(lines, truncateLabel(row, maxWidth))
		}
	}
	if m.presetMode == presetModeYAML {
		lines := []string{"EDIT PARAMETER: " + m.presetYAMLKey, "", m.presetYAML.View(), "", "Ctrl+S: apply  Esc: cancel"}
		if m.presetError != "" {
			lines = append(lines, "Error: "+m.presetError)
		}
		return presetPopupTextStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2).Render(strings.Join(lines, "\n"))
	}
	if m.presetMode == presetModeSearch {
		addPlain("Search: "+m.presetQuery, "")
		hits := m.matchingPresets()
		for i, idx := range hits {
			if i >= 12 {
				break
			}
			prefix := "  "
			if idx == m.presetSelected {
				prefix = "> "
			}
			addPlain(prefix + m.presets[idx].Name)
		}
		if len(hits) == 0 {
			addPlain("No matching presets")
		}
		addPlain("", fmt.Sprintf("%s: details  %s: cancel  %s: clear", m.keys.label("preset", "confirm"), m.keys.label("preset", "cancel"), m.keys.label("preset", "clearInput")))
	} else if m.presetMode == presetModeStages {
		addPlain("SELECT STAGES", "")
		for i, stage := range m.presetDraft.Stages {
			cursor := "  "
			if i == m.presetField {
				cursor = "> "
			}
			mark := " "
			if presetStageSelected(m.presetDraft, stage) {
				mark = "x"
			}
			line := presetPopupTextStyle().Render(cursor+"["+mark+"] ") + renderPresetStage(m.presetDraft, stage)
			lines = append(lines, ansi.Truncate(line, maxWidth, "…"))
		}
		if m.presetError != "" {
			addPlain("", m.presetError)
		}
		addPlain("", fmt.Sprintf("%s: toggle  %s: apply  %s: cancel", m.keys.label("stageSelector", "toggleStage"), m.keys.label("stageSelector", "confirm"), m.keys.label("stageSelector", "cancel")))
	} else if m.presetMode == presetModeEditor || m.presetMode == presetModeInput {
		addPlain("EDIT PRESET", "")
		if m.presetSelected < 0 && len(m.presetDraft.SelectedStages) == 0 {
			addPlain("Original stage selection unavailable. Select stages explicitly.", "")
		}
		fields := m.presetFields()
		for i, field := range fields {
			prefix := "  "
			if i == m.presetField {
				prefix = "> "
			}
			if field.name == "Stages" {
				stages := make([]string, 0, len(m.presetDraft.Stages))
				for _, stage := range m.presetDraft.Stages {
					stages = append(stages, renderPresetStage(m.presetDraft, stage))
				}
				textStyle := presetPopupTextStyle()
				line := textStyle.Render(prefix+"Stages: ") + strings.Join(stages, textStyle.Render(", "))
				lines = append(lines, ansi.Truncate(line, maxWidth, "…"))
				continue
			}
			value := field.value
			if strings.HasPrefix(field.name, "Parameter ") {
				value = presetYAMLText(m.presetDraft.Parameters[strings.TrimPrefix(field.name, "Parameter ")])
			}
			if i == m.presetField && m.presetMode == presetModeInput {
				value = m.presetInput + "_"
			}
			if strings.HasPrefix(field.name, "Parameter ") && presetParameterEditor(m.presetDraft.Parameters[strings.TrimPrefix(field.name, "Parameter ")]) == "toggle" {
				value += " (Enter: toggle)"
			}
			rows := strings.Split(value, "\n")
			addPlain(prefix + field.name + ": " + rows[0])
			for _, row := range rows[1:] {
				addPlain("    " + row)
			}
		}
		if m.presetError != "" {
			addPlain("", m.presetError)
		}

		if m.presetMode == presetModeInput {
			addPlain("", fmt.Sprintf("%s: apply  %s: cancel field  %s: clear", m.keys.label("input", "confirm"), m.keys.label("input", "cancel"), m.keys.label("input", "clearInput")))
		} else {
			addPlain("", fmt.Sprintf("%s: edit field  %s: save  %s: discard", m.keys.label("presetEditor", "edit"), m.keys.label("presetEditor", "save"), m.keys.label("presetEditor", "cancel")))
		}
	} else {
		p := m.presetDraft
		addPlain("Name: "+p.Name, fmt.Sprintf("Pipeline: %d", p.Pipeline), "Branch: "+p.Branch, "Stages: "+strings.Join(p.SelectedStages, ", "), "", "Parameters:")
		keys := make([]string, 0, len(p.Parameters))
		for key := range p.Parameters {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			rows := strings.Split(presetYAMLText(p.Parameters[key]), "\n")
			addPlain("  " + key + ": " + rows[0])
			for _, row := range rows[1:] {
				addPlain("    " + row)
			}
		}
		if len(p.Variables) > 0 {
			addPlain("", "Variables:")
			keys = keys[:0]
			for key := range p.Variables {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				addPlain("  " + key + ": " + p.Variables[key])
			}
		}
		if m.presetError != "" {
			addPlain("", m.presetError)
		}
		if m.presetMode == presetModeConfirmProd {
			addPlain("", fmt.Sprintf("Type RUN-PROD and press %s to confirm. %s: back", m.keys.label("input", "confirm"), m.keys.label("input", "cancel")), "> "+m.presetInput+"_")
		} else {
			addPlain("", fmt.Sprintf("%s: queue pipeline  %s: edit  %s: back", m.keys.label("preset", "confirm"), m.keys.label("preset", "edit"), m.keys.label("preset", "cancel")))
		}
	}
	return presetPopupTextStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2).Render(strings.Join(lines, "\n"))
}

type presetField struct{ name, value string }

func presetStageSelected(p config.Preset, stage string) bool {
	return p.SelectedStages == nil || slices.Contains(p.SelectedStages, stage)
}

func presetPopupTextStyle() lipgloss.Style {
	return lipgloss.NewStyle().Background(lipgloss.Color("235")).Foreground(lipgloss.Color("15"))
}

func renderPresetStage(p config.Preset, stage string) string {
	color := lipgloss.Color("203")
	if presetStageSelected(p, stage) {
		color = lipgloss.Color("114")
	}

	label := strings.ReplaceAll(cleanDisplayText(stage), "\n", " ")
	return presetPopupTextStyle().Foreground(color).Render(label)
}

func (m model) presetFields() []presetField {
	p := m.presetDraft
	fields := []presetField{{"Name", p.Name}, {"Pipeline", strconv.Itoa(p.Pipeline)}, {"Branch", p.Branch}, {"Stages", strings.Join(p.Stages, ", ")}}
	keys := make([]string, 0, len(p.Parameters))
	for key := range p.Parameters {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value, _ := yaml.Marshal(p.Parameters[key])
		fields = append(fields, presetField{"Parameter " + key, strings.TrimSpace(string(value))})
	}
	keys = keys[:0]
	for key := range p.Variables {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fields = append(fields, presetField{"Variable " + key, p.Variables[key]})
	}
	return fields
}

func (m *model) applyPresetInput() error {
	field := m.presetFields()[m.presetField].name
	value := m.presetInput
	switch field {
	case "Name":
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("name cannot be empty")
		}
		m.presetDraft.Name = value
	case "Pipeline":
		id, err := strconv.Atoi(value)
		if err != nil || id <= 0 {
			return fmt.Errorf("pipeline must be a positive integer")
		}
		m.presetDraft.Pipeline = id
	case "Branch":
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("branch cannot be empty")
		}
		m.presetDraft.Branch = value
	case "Stages":
		return fmt.Errorf("stages are configured in YAML")
	default:
		if strings.HasPrefix(field, "Parameter ") {
			key := strings.TrimPrefix(field, "Parameter ")
			decoded, err := parsePresetScalar(value, m.presetDraft.Parameters[key])
			if err != nil {
				return err
			}
			m.presetDraft.Parameters[key] = decoded
		} else if strings.HasPrefix(field, "Variable ") {
			m.presetDraft.Variables[strings.TrimPrefix(field, "Variable ")] = value
		}
	}
	return nil
}

func (m model) presetKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.presetMode == presetModeConfirmProd {
		switch m.keys.resolve("input", msg.String()) {
		case "esc":
			m.presetMode = presetModeDetails
			m.presetError = ""
		case "enter":
			if m.presetInput == "RUN-PROD" {
				m.presetMode = presetModeQueueing
				return m, m.queuePreset()
			}
			m.presetError = "Production confirmation must match RUN-PROD."
		case "backspace", "ctrl+h":
			chars := []rune(m.presetInput)
			if len(chars) > 0 {
				m.presetInput = string(chars[:len(chars)-1])
			}
		case "ctrl+u":
			m.presetInput = ""
		default:
			if !msg.Alt {
				m.presetInput += string(msg.Runes)
			}
		}
		return m, nil
	}
	if m.presetMode == presetModeStages {
		switch m.keys.resolve("stageSelector", msg.String()) {
		case "up", "k":
			if m.presetField > 0 {
				m.presetField--
			}
		case "down", "j":
			if m.presetField+1 < len(m.presetDraft.Stages) {
				m.presetField++
			}
		case " ", "space":
			stage := m.presetDraft.Stages[m.presetField]
			selected := m.presetDraft.SelectedStages
			index := -1
			for i, value := range selected {
				if value == stage {
					index = i
					break
				}
			}
			if index >= 0 {
				selected = append(selected[:index], selected[index+1:]...)
			} else {
				selected = append(selected, stage)
			}
			m.presetDraft.SelectedStages = selected
			m.presetError = ""
		case "enter":
			if err := m.presetDraft.ValidateStages(); err != nil {
				m.presetError = err.Error()
			} else {
				m.presetMode = presetModeEditor
				m.presetError = ""
			}
		case "esc":
			m.presetDraft.SelectedStages = slices.Clone(m.presetStageBackup)
			m.presetMode = presetModeEditor
			m.presetError = ""
		}
		return m, nil
	}

	if m.presetMode == presetModeYAML {
		switch msg.String() {
		case "esc":
			m.presetMode = presetModeEditor
			m.presetError = ""
			return m, nil
		case "ctrl+s":
			value, err := parsePresetYAML(m.presetYAML.Value(), m.presetYAMLOriginal)
			if err != nil {
				m.presetError = err.Error()
				return m, nil
			}
			m.presetDraft.Parameters[m.presetYAMLKey] = value
			m.presetMode = presetModeEditor
			m.presetError = ""
			return m, nil
		}
		var cmd tea.Cmd
		m.presetYAML, cmd = m.presetYAML.Update(msg)
		return m, cmd
	}
	if m.presetMode == presetModeInput {
		switch m.keys.resolve("input", msg.String()) {
		case "esc":
			m.presetMode = presetModeEditor
			m.presetError = ""
		case "enter":
			if err := m.applyPresetInput(); err != nil {
				m.presetError = err.Error()
			} else {
				m.presetMode = presetModeEditor
				m.presetError = ""
			}
		case "backspace", "ctrl+h":
			chars := []rune(m.presetInput)
			if len(chars) > 0 {
				m.presetInput = string(chars[:len(chars)-1])
			}
		case "ctrl+u":
			m.presetInput = ""
		case "ctrl+s":
			return m, nil
		default:
			if len(msg.Runes) > 0 && !msg.Alt {
				m.presetInput += string(msg.Runes)
			}
		}
		return m, nil
	}
	if m.presetMode == presetModeEditor {
		switch m.keys.resolve("presetEditor", msg.String()) {
		case "esc":
			if m.presetSelected < 0 {
				m.presetMode = presetModeClosed
			} else {
				m.presetDraft = copyPreset(m.presets[m.presetSelected])
				m.presetMode = presetModeDetails
			}
			m.presetError = ""
		case "ctrl+s":
			if err := m.presetDraft.ValidateStages(); err != nil {
				m.presetError = err.Error()
			} else {
				m.presetMode = presetModeDetails
				m.presetError = ""
			}
		case "up", "k":
			if m.presetField > 0 {
				m.presetField--
			}
		case "down", "j":
			if m.presetField+1 < len(m.presetFields()) {
				m.presetField++
			}
		case "enter":
			if m.presetFields()[m.presetField].name == "Stages" {
				m.presetStageBackup = slices.Clone(m.presetDraft.SelectedStages)
				m.presetField = 0
				m.presetMode = presetModeStages
				m.presetError = ""
			} else {
				field := m.presetFields()[m.presetField]
				if strings.HasPrefix(field.name, "Parameter ") && presetParameterEditor(m.presetDraft.Parameters[strings.TrimPrefix(field.name, "Parameter ")]) == "yaml" {
					m.presetYAMLKey = strings.TrimPrefix(field.name, "Parameter ")
					m.presetYAMLOriginal = m.presetDraft.Parameters[m.presetYAMLKey]
					m.presetYAML = textarea.New()
					// textarea.MaxHeight limits stored lines in Bubbles v0.20,
					// not just the visible viewport. Keep the document unrestricted.
					m.presetYAML.MaxHeight = 100000
					m.presetYAML.CharLimit = 0
					m.presetYAML.SetWidth(max(20, min(90, m.width-12)))
					m.presetYAML.SetHeight(max(3, m.height-12))
					m.presetYAML.SetValue(presetYAMLText(m.presetYAMLOriginal))
					m.presetYAML.Focus()
					m.presetMode = presetModeYAML
				} else if strings.HasPrefix(field.name, "Parameter ") {
					key := strings.TrimPrefix(field.name, "Parameter ")
					original := m.presetDraft.Parameters[key]
					if current, ok := original.(bool); ok {
						m.presetDraft.Parameters[key] = !current
					} else {
						m.presetInput = fmt.Sprint(original)
						m.presetMode = presetModeInput
					}
				} else {
					m.presetInput = field.value
					m.presetMode = presetModeInput
				}
				m.presetError = ""
			}
		}
		return m, nil
	}
	switch m.keys.resolve("preset", msg.String()) {
	case "esc":
		if m.presetMode == presetModeDetails {
			if m.presetSelected < 0 {
				m.presetMode = presetModeClosed
			} else {
				m.presetMode = presetModeSearch
			}
			m.presetDraft = config.Preset{}
		} else {
			m.presetMode = presetModeClosed
		}
		return m, nil
	case "e":
		if m.presetMode == presetModeDetails {
			m.presetMode = presetModeEditor
			m.presetField = 0
			m.presetError = ""
			return m, nil
		}
	case "enter":
		if m.presetMode == presetModeSearch {
			if len(m.matchingPresets()) > 0 {
				m.presetDraft = copyPreset(m.presets[m.presetSelected])
				if m.presetDraft.SelectedStages == nil {
					m.presetDraft.SelectedStages = append([]string{}, m.presetDraft.Stages...)
				}
				m.presetMode = presetModeDetails
			}
			return m, nil
		}
		if m.presetSelected < 0 && len(m.presetDraft.SelectedStages) == 0 {
			m.presetError = "Select at least one stage explicitly."
			return m, nil
		}
		stages, err := m.presetDraft.EffectiveStages()
		if err != nil {
			m.presetError = err.Error()
			return m, nil
		}
		for _, stage := range stages {
			if strings.Contains(strings.ToLower(stage), "prod") {
				m.presetInput = ""
				m.presetError = ""
				m.presetMode = presetModeConfirmProd
				return m, nil
			}
		}
		m.presetMode = presetModeQueueing
		return m, m.queuePreset()
	case "down":
		if m.presetMode == presetModeSearch {
			hits := m.matchingPresets()
			for i, id := range hits {
				if id == m.presetSelected && i+1 < len(hits) {
					m.presetSelected = hits[i+1]
					break
				}
			}
		}
	case "up":
		if m.presetMode == presetModeSearch {
			hits := m.matchingPresets()
			for i, id := range hits {
				if id == m.presetSelected && i > 0 {
					m.presetSelected = hits[i-1]
					break
				}
			}
		}
	case "ctrl+u":
		if m.presetMode == presetModeSearch {
			m.presetQuery = ""
			m.presetSelected = 0
		}
	case "backspace":
		if m.presetMode == presetModeSearch {
			chars := []rune(m.presetQuery)
			if len(chars) > 0 {
				m.presetQuery = string(chars[:len(chars)-1])
			}
		}
	default:
		if m.presetMode == presetModeSearch && len(msg.Runes) > 0 {
			m.presetQuery += string(msg.Runes)
		}
	}
	if m.presetMode == presetModeSearch {
		hits := m.matchingPresets()
		if len(hits) > 0 {
			found := false
			for _, id := range hits {
				if id == m.presetSelected {
					found = true
				}
			}
			if !found {
				m.presetSelected = hits[0]
			}
		}
	}
	return m, nil
}

// Copy maps so edits never mutate configured presets.
func copyPreset(p config.Preset) config.Preset {
	copy := p
	copy.Stages = append([]string(nil), p.Stages...)
	copy.SelectedStages = slices.Clone(p.SelectedStages)
	copy.Parameters = make(map[string]any, len(p.Parameters))
	for key, value := range p.Parameters {
		copy.Parameters[key] = value
	}
	copy.Variables = make(map[string]string, len(p.Variables))
	for key, value := range p.Variables {
		copy.Variables[key] = value
	}
	return copy
}
func loadPresets() (config.Config, error) { return config.Load() }

// presetYAMLText shows strings as their original YAML text, not as quoted scalars.
func presetYAMLText(value any) string {
	if text, ok := value.(string); ok {
		return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	}
	data, err := yaml.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return strings.TrimSuffix(string(data), "\n")
}

// parsePresetYAML preserves the original string/structured parameter distinction.
func parsePresetYAML(text string, original any) (any, error) {
	if _, ok := original.(string); ok {
		// A string may contain YAML syntax intended for a pipeline string parameter.
		var document any
		if err := yaml.Unmarshal([]byte(text), &document); err != nil {
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
		if text == presetYAMLText(original) {
			return original, nil
		}
		return text, nil
	}
	var decoded any
	if err := yaml.Unmarshal([]byte(text), &decoded); err != nil {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	if decoded == nil {
		return nil, fmt.Errorf("parameter cannot be empty")
	}
	return decoded, nil
}

// presetParameterEditor chooses the editor from the actual Go value, not YAML-looking text.
func presetParameterEditor(value any) string {
	if text, ok := value.(string); ok {
		if strings.ContainsAny(text, "\r\n") {
			return "yaml"
		}
		return "input"
	}
	if value == nil {
		return "input"
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Map, reflect.Slice, reflect.Array:
		return "yaml"
	case reflect.Bool:
		return "toggle"
	default:
		return "input"
	}
}

func parsePresetScalar(text string, original any) (any, error) {
	if original == nil {
		return text, nil
	}
	kind := reflect.ValueOf(original).Kind()
	switch kind {
	case reflect.String:
		return text, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value, err := strconv.ParseInt(text, 10, reflect.TypeOf(original).Bits())
		if err != nil {
			return nil, fmt.Errorf("invalid integer: %w", err)
		}
		result := reflect.New(reflect.TypeOf(original)).Elem()
		result.SetInt(value)
		return result.Interface(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		value, err := strconv.ParseUint(text, 10, reflect.TypeOf(original).Bits())
		if err != nil {
			return nil, fmt.Errorf("invalid unsigned integer: %w", err)
		}
		result := reflect.New(reflect.TypeOf(original)).Elem()
		result.SetUint(value)
		return result.Interface(), nil
	case reflect.Float32, reflect.Float64:
		value, err := strconv.ParseFloat(text, reflect.TypeOf(original).Bits())
		if err != nil {
			return nil, fmt.Errorf("invalid number: %w", err)
		}
		result := reflect.New(reflect.TypeOf(original)).Elem()
		result.SetFloat(value)
		return result.Interface(), nil
	default:
		return nil, fmt.Errorf("unsupported scalar type %T", original)
	}
}
