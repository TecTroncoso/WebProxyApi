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

func entryBySlug(t *testing.T, resp map[string]any, slug string) map[string]any {
	t.Helper()
	models, _ := resp["models"].([]map[string]any)
	for _, model := range models {
		if model["slug"] == slug {
			return model
		}
	}
	t.Fatalf("missing %s entry in %v", slug, resp["models"])
	return nil
}

func TestBuildResponseForClientCPAOmitsUnknownNonTemplateContextWindow(t *testing.T) {
	resp := BuildResponseForClient([]map[string]any{
		{"id": "totally-unknown-model-xyz"},
	}, nil, false, "cpa")

	entry := entryBySlug(t, resp, "totally-unknown-model-xyz")
	if _, ok := entry["context_window"]; ok {
		t.Fatalf("context_window = %v, want absent for unknown context in cpa catalog (template default must not leak)", entry["context_window"])
	}
	if _, ok := entry["max_context_window"]; ok {
		t.Fatalf("max_context_window = %v, want absent for unknown context in cpa catalog", entry["max_context_window"])
	}
}

func TestBuildResponseForClientCodexKeepsTemplateFallbackContextWindow(t *testing.T) {
	resp := BuildResponseForClient([]map[string]any{
		{"id": "totally-unknown-model-xyz"},
	}, nil, false, "0.153.4")

	entry := entryBySlug(t, resp, "totally-unknown-model-xyz")
	if got := intModelValue(entry, "context_window"); got <= 0 {
		t.Fatalf("context_window = %d, want template fallback preserved for real Codex clients", got)
	}
}

func TestBuildResponseForClientCPAKeepsKnownContextWindow(t *testing.T) {
	resp := BuildResponseForClient([]map[string]any{
		{"id": "totally-unknown-model-xyz", "context_length": 262144},
	}, nil, false, "cpa")

	entry := entryBySlug(t, resp, "totally-unknown-model-xyz")
	if got := intModelValue(entry, "context_window"); got != 262144 {
		t.Fatalf("context_window = %d, want known 262144 in cpa catalog", got)
	}
	if got := intModelValue(entry, "max_context_window"); got != 262144 {
		t.Fatalf("max_context_window = %d, want known 262144 in cpa catalog", got)
	}
}
