package registry

import "testing"

func TestGetAvailableModelsExposesInputAndOutputLimitsAcrossFormats(t *testing.T) {
	r := newTestModelRegistry()
	r.RegisterClient("client-1", "gemini", []*ModelInfo{
		{
			ID:               "gemini-2.5-pro",
			Name:             "models/gemini-2.5-pro",
			OwnedBy:          "google",
			Type:             "gemini",
			InputTokenLimit:  1048576,
			OutputTokenLimit: 65536,
		},
		{
			ID:               "copilot-like",
			OwnedBy:          "github",
			Type:             "copilot",
			ContextLength:    1000000,
			InputTokenLimit:  936000,
			OutputTokenLimit: 64000,
		},
		{
			ID:               "max-only",
			OwnedBy:          "compat",
			Type:             "openai-compatibility",
			MaxContextLength: 524288,
		},
	})

	claudeModels := r.GetAvailableModels("claude")
	claudeByID := make(map[string]map[string]any, len(claudeModels))
	for _, model := range claudeModels {
		claudeByID[model["id"].(string)] = model
	}
	if got := claudeByID["gemini-2.5-pro"]["max_input_tokens"]; got != 1048576 {
		t.Fatalf("claude gemini max_input_tokens = %v, want 1048576", got)
	}
	if got := claudeByID["gemini-2.5-pro"]["max_tokens"]; got != 65536 {
		t.Fatalf("claude gemini max_tokens = %v, want 65536", got)
	}
	if got := claudeByID["copilot-like"]["max_input_tokens"]; got != 936000 {
		t.Fatalf("claude copilot max_input_tokens = %v, want 936000", got)
	}
	if got := claudeByID["max-only"]["max_input_tokens"]; got != 524288 {
		t.Fatalf("claude max-only max_input_tokens = %v, want 524288", got)
	}

	openAIModels := r.GetAvailableModels("openai")
	openAIByID := make(map[string]map[string]any, len(openAIModels))
	for _, model := range openAIModels {
		openAIByID[model["id"].(string)] = model
	}
	if got := openAIByID["gemini-2.5-pro"]["context_length"]; got != 1048576 {
		t.Fatalf("openai gemini context_length = %v, want 1048576", got)
	}
	if got := openAIByID["gemini-2.5-pro"]["max_completion_tokens"]; got != 65536 {
		t.Fatalf("openai gemini max_completion_tokens = %v, want 65536", got)
	}
	if got := openAIByID["copilot-like"]["context_length"]; got != 1000000 {
		t.Fatalf("openai copilot context_length = %v, want 1000000", got)
	}
	if got := openAIByID["max-only"]["context_length"]; got != 524288 {
		t.Fatalf("openai max-only context_length = %v, want 524288", got)
	}

	geminiModels := r.GetAvailableModels("gemini")
	geminiByName := make(map[string]map[string]any, len(geminiModels))
	for _, model := range geminiModels {
		geminiByName[model["name"].(string)] = model
	}
	if got := geminiByName["models/gemini-2.5-pro"]["inputTokenLimit"]; got != 1048576 {
		t.Fatalf("gemini inputTokenLimit = %v, want 1048576", got)
	}
	if got := geminiByName["models/gemini-2.5-pro"]["outputTokenLimit"]; got != 65536 {
		t.Fatalf("gemini outputTokenLimit = %v, want 65536", got)
	}
}

func TestApplyProviderModelLimitsFillsOnlyZeroFields(t *testing.T) {
	r := newTestModelRegistry()
	r.RegisterClient("client-1", "openai-compatible-test", []*ModelInfo{
		{
			ID:              "alias-model",
			MetadataModelID: "upstream-model",
			OwnedBy:         "test",
			Type:            "openai-compatibility",
		},
		{
			ID:               "configured-model",
			MetadataModelID:  "configured-upstream",
			OwnedBy:          "test",
			Type:             "openai-compatibility",
			ContextLength:    111111,
			MaxContextLength: 111111,
		},
		{
			ID:              "static-model",
			MetadataModelID: "static-upstream",
			OwnedBy:         "test",
			Type:            "openai-compatibility",
			ContextLength:   111111,
		},
	})

	updated := r.ApplyProviderModelLimits("openai-compatible-test", map[string]ModelContextLimitHint{
		"upstream-model": {
			ContextLength:       1048576,
			InputTokenLimit:     936000,
			OutputTokenLimit:    64000,
			MaxCompletionTokens: 64000,
		},
		"configured-upstream": {
			ContextLength:   222222,
			InputTokenLimit: 200000,
		},
		"static-upstream": {
			ContextLength: 333333,
		},
	})
	if updated != 3 {
		t.Fatalf("updated = %d, want 3", updated)
	}

	models := r.GetAvailableModelsByProvider("openai-compatible-test")
	byID := make(map[string]*ModelInfo, len(models))
	for _, model := range models {
		byID[model.ID] = model
	}
	if got := byID["alias-model"]; got == nil || got.ContextLength != 1048576 || got.InputTokenLimit != 936000 || got.MaxCompletionTokens != 64000 {
		t.Fatalf("alias-model limits = %+v, want discovered limits", got)
	}
	if got := byID["configured-model"]; got == nil || got.ContextLength != 111111 || got.InputTokenLimit != 200000 {
		t.Fatalf("configured-model limits = %+v, want explicit context preserved and input filled", got)
	}
	if got := byID["static-model"]; got == nil || got.ContextLength != 333333 {
		t.Fatalf("static-model limits = %+v, want provider-discovered context to supersede static enrichment", got)
	}

	// The canonical listing (handler /v1/models) must expose the discovered
	// limits too; per-provider copies alone are invisible there.
	canonicalByID := make(map[string]map[string]any)
	for _, model := range r.GetAvailableModels("openai") {
		if id, ok := model["id"].(string); ok {
			canonicalByID[id] = model
		}
	}
	if got := canonicalByID["alias-model"]; got == nil || got["context_length"] != 1048576 || got["max_completion_tokens"] != 64000 {
		t.Fatalf("canonical alias-model = %#v, want discovered context/max completion", got)
	}
	if got := canonicalByID["configured-model"]; got == nil || got["context_length"] != 111111 {
		t.Fatalf("canonical configured-model = %#v, want explicit context preserved", got)
	}
	if got := canonicalByID["static-model"]; got == nil || got["context_length"] != 333333 {
		t.Fatalf("canonical static-model = %#v, want discovered context to supersede static enrichment", got)
	}
}
