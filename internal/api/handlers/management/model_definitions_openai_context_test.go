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

func TestGoogleNativeModelLimitsDiscoveryAppliesToInteractionsModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" {
			t.Fatalf("path = %s, want /v1beta/models", r.URL.Path)
		}
		// Google native models.list treats Authorization: Bearer as an OAuth
		// credential and rejects an API key carried that way.
		if got := r.Header.Get("Authorization"); got != "" {
			t.Fatalf("Authorization = %q, want empty for native Google models.list", got)
		}
		if got := r.Header.Get("x-goog-api-key"); got != "test-key" {
			t.Fatalf("x-goog-api-key = %q, want test-key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-4-hydrogen","inputTokenLimit":1048576,"outputTokenLimit":65536}],"nextPageToken":"tok2"}`))
			return
		}
		_, _ = w.Write([]byte(`{"models":[{"name":"models/gemma-4-31b-it","inputTokenLimit":262144,"outputTokenLimit":32768}]}`))
	}))
	defer server.Close()

	reg := registry.GetGlobalRegistry()
	const clientID = "google-native-context-refresh-test-client"
	const providerKey = "gemini-interactions"
	reg.RegisterClient(clientID, providerKey, []*registry.ModelInfo{
		{ID: "gemini-4-hydrogen", OwnedBy: "google", Type: providerKey},
		{ID: "gemma-4-31b-it", OwnedBy: "google", Type: providerKey},
		{ID: "hydrogen-alias", MetadataModelID: "gemini-4-hydrogen", OwnedBy: "google", Type: providerKey},
	})
	t.Cleanup(func() { reg.UnregisterClient(clientID) })

	hints, errFetch := fetchGoogleNativeModelLimits(context.Background(), server.Client(), server.URL, "test-key", nil, []modelAliasPair{
		{name: "gemini-4-hydrogen", alias: "hydrogen-alias"},
	})
	if errFetch != nil {
		t.Fatalf("fetchGoogleNativeModelLimits() error = %v", errFetch)
	}
	if got := hints["gemini-4-hydrogen"]; got.InputTokenLimit != 1048576 || got.OutputTokenLimit != 65536 || got.MaxCompletionTokens != 65536 {
		t.Fatalf("gemini-4-hydrogen hint = %+v, want native input/output limits", got)
	}
	if got := hints["gemma-4-31b-it"]; got.InputTokenLimit != 262144 || got.OutputTokenLimit != 32768 {
		t.Fatalf("gemma-4-31b-it hint = %+v, want second-page native limits", got)
	}
	if got := hints["hydrogen-alias"]; got.InputTokenLimit != 1048576 {
		t.Fatalf("hydrogen-alias hint = %+v, want mirrored from gemini-4-hydrogen", got)
	}

	updated := reg.ApplyProviderModelLimits(providerKey, hints)
	if updated != 3 {
		t.Fatalf("ApplyProviderModelLimits() = %d, want 3", updated)
	}

	canonicalByID := make(map[string]map[string]any)
	for _, model := range reg.GetAvailableModels("openai") {
		if id, ok := model["id"].(string); ok {
			canonicalByID[id] = model
		}
	}
	if got := canonicalByID["gemini-4-hydrogen"]; got == nil || got["context_length"] != 1048576 || got["max_completion_tokens"] != 65536 {
		t.Fatalf("canonical gemini-4-hydrogen = %#v, want native limits", got)
	}
	if got := canonicalByID["gemma-4-31b-it"]; got == nil || got["context_length"] != 262144 {
		t.Fatalf("canonical gemma-4-31b-it = %#v, want native context_length from input limit", got)
	}
}

func TestParseModelLimitHintsReadsNestedNIMFeaturesAndMaxModelLen(t *testing.T) {
	hints, errParse := parseModelLimitHints([]byte(`{"data":[
		{"id":"nim-featured","features":{"context_window":262144,"max_output_tokens":32768}},
		{"id":"vllm-maxlen","max_model_len":131072},
		{"id":"nim-metadata","metadata":{"context_window":524288}}
	]}`), nil)
	if errParse != nil {
		t.Fatalf("parseModelLimitHints() error = %v", errParse)
	}
	if got := hints["nim-featured"]; got.ContextLength != 262144 || got.MaxCompletionTokens != 32768 {
		t.Fatalf("nim-featured hint = %+v, want nested features context/output", got)
	}
	if got := hints["vllm-maxlen"]; got.ContextLength != 131072 {
		t.Fatalf("vllm-maxlen hint = %+v, want max_model_len as context", got)
	}
	if got := hints["nim-metadata"]; got.ContextLength != 524288 {
		t.Fatalf("nim-metadata hint = %+v, want nested metadata context_window", got)
	}
}

func TestModelsDevProviderLimitsFillMissingNvidiaHints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"nvidia":{"models":{
			"minimaxai/minimax-m3.1-flash":{"id":"minimaxai/minimax-m3.1-flash","limit":{"context":262144,"output":262144}},
			"z-ai/glm-5.3-flash":{"id":"z-ai/glm-5.3-flash","limit":{"context":1000000,"output":131072}},
			"moonshotai/kimi-k3.1-pro":{"id":"moonshotai/kimi-k3.1-pro","limit":{"context":1048576,"output":65536}}
		}}}`))
	}))
	defer server.Close()

	catalogHints, errFetch := fetchModelsDevProviderLimits(context.Background(), server.Client(), server.URL, "nvidia")
	if errFetch != nil {
		t.Fatalf("fetchModelsDevProviderLimits() error = %v", errFetch)
	}
	if got := catalogHints["minimaxai/minimax-m3.1-flash"]; got.ContextLength != 262144 || got.MaxCompletionTokens != 262144 {
		t.Fatalf("minimax catalog hint = %+v, want context/output 262144", got)
	}
	if got := catalogHints["z-ai/glm-5.3-flash"]; got.ContextLength != 1000000 || got.OutputTokenLimit != 131072 {
		t.Fatalf("glm catalog hint = %+v, want context 1000000 output 131072", got)
	}

	// Provider-reported values win; only missing fields are filled, and the
	// filled upstream hint is mirrored to the configured alias.
	hints := map[string]registry.ModelContextLimitHint{
		"moonshotai/kimi-k3.1-pro": {ContextLength: 1048576},
	}
	fillMissingModelLimitHints(hints, catalogHints, []modelAliasPair{
		{name: "z-ai/glm-5.3-flash", alias: "glm-alias"},
	})
	if got := hints["moonshotai/kimi-k3.1-pro"]; got.ContextLength != 1048576 || got.MaxCompletionTokens != 65536 {
		t.Fatalf("kimi merged hint = %+v, want provider context kept and output filled", got)
	}
	if got := hints["z-ai/glm-5.3-flash"]; got.ContextLength != 1000000 || got.MaxCompletionTokens != 131072 {
		t.Fatalf("glm merged hint = %+v, want catalog limits filled", got)
	}
	if got := hints["glm-alias"]; got.ContextLength != 1000000 {
		t.Fatalf("glm-alias hint = %+v, want mirrored from upstream name", got)
	}
}
