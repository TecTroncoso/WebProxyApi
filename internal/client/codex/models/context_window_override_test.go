package models

import "testing"

func TestBuildResponseForClientTemplateUsesDiscoveredContextWindow(t *testing.T) {
	resp := BuildResponseForClient([]map[string]any{
		{"id": "gpt-6-sol", "context_length": 1048576},
	}, nil, false, "0.153.4")

	models, _ := resp["models"].([]map[string]any)
	var entry map[string]any
	for _, model := range models {
		if model["slug"] == "gpt-6-sol" {
			entry = model
			break
		}
	}
	if entry == nil {
		t.Fatalf("missing gpt-6-sol entry in %v", resp["models"])
	}
	if got := intModelValue(entry, "context_window"); got != 1048576 {
		t.Fatalf("context_window = %d, want discovered 1048576 (template 272000 must not win)", got)
	}
	if got := intModelValue(entry, "max_context_window"); got != 1048576 {
		t.Fatalf("max_context_window = %d, want at least discovered 1048576", got)
	}
}

func TestBuildResponseForClientTemplateExplicitMaxContextOverrideWins(t *testing.T) {
	resp := BuildResponseForClient([]map[string]any{
		{"id": "gpt-6-sol", "context_length": 1048576, "max_context_length": 524288},
	}, nil, false, "0.153.4")

	models, _ := resp["models"].([]map[string]any)
	var entry map[string]any
	for _, model := range models {
		if model["slug"] == "gpt-6-sol" {
			entry = model
			break
		}
	}
	if entry == nil {
		t.Fatalf("missing gpt-6-sol entry in %v", resp["models"])
	}
	if got := intModelValue(entry, "context_window"); got != 524288 {
		t.Fatalf("context_window = %d, want explicit override 524288", got)
	}
	if got := intModelValue(entry, "max_context_window"); got != 524288 {
		t.Fatalf("max_context_window = %d, want explicit override 524288", got)
	}
}
