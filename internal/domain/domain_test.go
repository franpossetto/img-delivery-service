package domain

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPresetConfigStepsSerialization(t *testing.T) {
	t.Run("backward compatible without steps", func(t *testing.T) {
		rawYAML := `
keep_original: true
variants:
  - name: thumb
    width: 200
    height: 200
    fit: cover
    format: webp
    quality: 80
`
		var preset PresetConfig
		if err := yaml.Unmarshal([]byte(rawYAML), &preset); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		if len(preset.Steps) != 0 {
			t.Fatalf("expected 0 steps, got %d", len(preset.Steps))
		}

		outYAML, err := yaml.Marshal(preset)
		if err != nil {
			t.Fatalf("yaml.Marshal failed: %v", err)
		}
		if strings.Contains(string(outYAML), "steps:") {
			t.Fatalf("expected steps to be omitted from YAML, got:\n%s", outYAML)
		}

		outJSON, err := json.Marshal(preset)
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		if strings.Contains(string(outJSON), `"steps"`) {
			t.Fatalf("expected steps to be omitted from JSON, got: %s", outJSON)
		}
	})

	t.Run("yaml and json round-trip with asset steps", func(t *testing.T) {
		rawYAML := `
keep_original: false
steps:
  - id: guard-1
    type: guard_bounds
    enabled: true
    timeout_ms: 500
    on_error: fail
    params:
      min_width: 100
      max_width: 4000
variants:
  - name: card
    width: 800
    height: 600
    fit: contain
    format: avif
    quality: 75
`
		var fromYAML PresetConfig
		if err := yaml.Unmarshal([]byte(rawYAML), &fromYAML); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		if len(fromYAML.Steps) != 1 {
			t.Fatalf("expected 1 step, got %d", len(fromYAML.Steps))
		}
		step := fromYAML.Steps[0]
		if step.ID != "guard-1" || step.Type != "guard_bounds" || !step.Enabled || step.TimeoutMS != 500 || step.OnError != StepOnErrorFail {
			t.Fatalf("unexpected step fields: %+v", step)
		}

		var params struct {
			MinWidth int `json:"min_width"`
			MaxWidth int `json:"max_width"`
		}
		if err := json.Unmarshal(step.Params, &params); err != nil {
			t.Fatalf("json.Unmarshal step.Params failed: %v", err)
		}
		if params.MinWidth != 100 || params.MaxWidth != 4000 {
			t.Fatalf("unexpected step params: %+v", params)
		}

		// Round-trip through JSON and back to YAML.
		jsonBytes, err := json.Marshal(fromYAML)
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		var fromJSON PresetConfig
		if err := json.Unmarshal(jsonBytes, &fromJSON); err != nil {
			t.Fatalf("json.Unmarshal failed: %v", err)
		}
		if len(fromJSON.Steps) != 1 || fromJSON.Steps[0].ID != "guard-1" {
			t.Fatalf("unexpected JSON round-trip steps: %+v", fromJSON.Steps)
		}

		reYAML, err := yaml.Marshal(fromJSON)
		if err != nil {
			t.Fatalf("yaml.Marshal failed: %v", err)
		}
		var roundTripped PresetConfig
		if err := yaml.Unmarshal(reYAML, &roundTripped); err != nil {
			t.Fatalf("yaml.Unmarshal round-trip failed: %v", err)
		}
		if len(roundTripped.Steps) != 1 || string(roundTripped.Steps[0].Params) == "" {
			t.Fatalf("unexpected YAML round-trip steps: %+v", roundTripped.Steps)
		}
	})
}
