package management

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
)

func TestOpenAICompatibilityContextRefreshAppliesDiscoveredLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %s, want /v1/models", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Fatalf("Authorization = %q, want Bearer test-key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"upstream-a","context_length":1048576,"max_completion_tokens":65536},
			{"id":"upstream-b","max_model_len":524288,"inputTokenLimit":262144,"capabilities":{"limits":{"output":32768}}}
		]}`))
	}))
	defer server.Close()

	reg := registry.GetGlobalRegistry()
	const clientID = "openai-context-refresh-test-client"
	providerKey := util.OpenAICompatibleProviderKey("Test Provider")
	reg.RegisterClient(clientID, providerKey, []*registry.ModelInfo{
		{ID: "alias-a", MetadataModelID: "upstream-a", OwnedBy: "test", Type: "openai-compatibility"},
		{ID: "alias-b", MetadataModelID: "upstream-b", OwnedBy: "test", Type: "openai-compatibility", ContextLength: 111111},
	})
	t.Cleanup(func() { reg.UnregisterClient(clientID) })

	compat := &config.OpenAICompatibility{
		Name:    "Test Provider",
		BaseURL: server.URL + "/v1",
		APIKeyEntries: []config.OpenAICompatibilityAPIKey{
			{APIKey: "test-key"},
		},
		Models: []config.OpenAICompatibilityModel{
			{Name: "upstream-a", Alias: "alias-a"},
			{Name: "upstream-b", Alias: "alias-b"},
		},
	}

	hints, errFetch := fetchOpenAICompatibilityModelLimits(context.Background(), server.Client(), compat, "test-key")
	if errFetch != nil {
		t.Fatalf("fetchOpenAICompatibilityModelLimits() error = %v", errFetch)
	}
	if got := hints["upstream-a"]; got.ContextLength != 1048576 || got.MaxCompletionTokens != 65536 {
		t.Fatalf("upstream-a hint = %+v, want context/max completion from provider", got)
	}
	if got := hints["upstream-b"]; got.ContextLength != 524288 || got.InputTokenLimit != 262144 || got.OutputTokenLimit != 32768 {
		t.Fatalf("upstream-b hint = %+v, want max_model_len/input/output limits", got)
	}
	if got := hints["alias-a"]; got.ContextLength != 1048576 {
		t.Fatalf("alias-a hint = %+v, want mirrored from upstream-a", got)
	}

	updated := reg.ApplyProviderModelLimits(providerKey, hints)
	if updated != 2 {
		t.Fatalf("ApplyProviderModelLimits() = %d, want 2", updated)
	}

	byID := make(map[string]*registry.ModelInfo)
	for _, model := range reg.GetAvailableModelsByProvider(providerKey) {
		byID[model.ID] = model
	}
	if got := byID["alias-a"]; got == nil || got.ContextLength != 1048576 || got.MaxCompletionTokens != 65536 {
		t.Fatalf("alias-a after refresh = %+v, want context/max completion filled", got)
	}
	if got := byID["alias-b"]; got == nil || got.ContextLength != 524288 || got.InputTokenLimit != 262144 || got.OutputTokenLimit != 32768 {
		t.Fatalf("alias-b after refresh = %+v, want provider-discovered context to supersede prior value and input/output filled", got)
	}

	// The standard handler listing is built from the canonical registration
	// info, so refreshed limits must be visible there as context_length.
	canonicalByID := make(map[string]map[string]any)
	for _, model := range reg.GetAvailableModels("openai") {
		if id, ok := model["id"].(string); ok {
			canonicalByID[id] = model
		}
	}
	if got := canonicalByID["alias-a"]; got == nil || got["context_length"] != 1048576 || got["max_completion_tokens"] != 65536 {
		t.Fatalf("canonical alias-a after refresh = %#v, want provider context_length/max_completion_tokens", got)
	}
	if got := canonicalByID["alias-b"]; got == nil || got["context_length"] != 524288 {
		t.Fatalf("canonical alias-b after refresh = %#v, want provider context_length", got)
	}
}
