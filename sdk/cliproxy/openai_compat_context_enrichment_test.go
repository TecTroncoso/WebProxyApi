package cliproxy

import (
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestBuildOpenAICompatibilityConfigModelsEnrichesStaticLimits(t *testing.T) {
	compat := &config.OpenAICompatibility{
		Name: "test-compat",
		Models: []config.OpenAICompatibilityModel{
			{
				Name:  "gemini-2.5-pro",
				Alias: "compat-gemini-pro",
			},
			{
				Name:             "gemini-2.5-flash",
				Alias:            "compat-gemini-flash",
				MaxContextLength: 222222,
			},
		},
	}

	models := buildOpenAICompatibilityConfigModels(compat)
	if len(models) != 2 {
		t.Fatalf("model count = %d, want 2", len(models))
	}
	byID := make(map[string]*ModelInfo, len(models))
	for _, model := range models {
		byID[model.ID] = model
	}

	pro := byID["compat-gemini-pro"]
	if pro == nil {
		t.Fatalf("missing compat-gemini-pro in %v", byID)
	}
	if pro.InputTokenLimit != 1048576 || pro.OutputTokenLimit != 65536 {
		t.Fatalf("compat-gemini-pro limits = input %d output %d, want 1048576/65536", pro.InputTokenLimit, pro.OutputTokenLimit)
	}

	flash := byID["compat-gemini-flash"]
	if flash == nil {
		t.Fatalf("missing compat-gemini-flash in %v", byID)
	}
	if flash.ContextLength != 222222 || flash.MaxContextLength != 222222 {
		t.Fatalf("compat-gemini-flash explicit context = %d/%d, want preserved 222222", flash.ContextLength, flash.MaxContextLength)
	}
	if flash.InputTokenLimit != 1048576 {
		t.Fatalf("compat-gemini-flash input limit = %d, want static 1048576", flash.InputTokenLimit)
	}
}

func TestBuildConfigModelsFallsBackToStaticLimitsAcrossChannels(t *testing.T) {
	// deepseek-v4-pro is published only in the devin catalog (context
	// 1048576), not in the gemini channel; limits must still be enriched.
	models := buildConfigModels([]config.GeminiModel{
		{Name: "deepseek-v4-pro", Alias: "configured-deepseek"},
	}, "google", "gemini", "gemini")

	if len(models) != 1 {
		t.Fatalf("model count = %d, want 1", len(models))
	}
	if models[0].ContextLength != 1048576 {
		t.Fatalf("configured deepseek context = %d, want catalog-wide static 1048576", models[0].ContextLength)
	}
}

func TestBuildConfigModelsEnrichesStaticLimits(t *testing.T) {
	models := buildConfigModels([]config.GeminiModel{
		{Name: "gemini-2.5-pro", Alias: "configured-gemini-pro"},
	}, "google", "gemini", "gemini")

	if len(models) != 1 {
		t.Fatalf("model count = %d, want 1", len(models))
	}
	if models[0].InputTokenLimit != 1048576 || models[0].OutputTokenLimit != 65536 {
		t.Fatalf("configured gemini limits = input %d output %d, want 1048576/65536", models[0].InputTokenLimit, models[0].OutputTokenLimit)
	}
}
