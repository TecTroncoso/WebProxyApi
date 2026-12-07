package management

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/pluginhost"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/util"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/proxyutil"
	log "github.com/sirupsen/logrus"
)

// RefreshModelDefinitions triggers an immediate on-demand refresh of the model catalogs.
func (h *Handler) RefreshModelDefinitions(c *gin.Context) {
	var sources registry.CatalogSources
	var compatProviders []config.OpenAICompatibility
	var googleKeyEntries []googleNativeKeyEntry
	home := false
	proxyURL := ""
	if h != nil {
		h.mu.Lock()
		if h.cfg != nil {
			sources = h.cfg.Models
			home = h.cfg.Home.Enabled
			proxyURL = h.cfg.ProxyURL
			compatProviders = append(compatProviders, h.cfg.OpenAICompatibility...)
			for _, entry := range h.cfg.GeminiKey {
				googleKeyEntries = append(googleKeyEntries, googleNativeKeyEntry{provider: "gemini", key: entry})
			}
			for _, entry := range h.cfg.InteractionsKey {
				googleKeyEntries = append(googleKeyEntries, googleNativeKeyEntry{provider: "gemini-interactions", key: entry})
			}
		}
		h.mu.Unlock()
	}

	if errValidate := sources.Validate(); errValidate != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"ok":    false,
			"error": errValidate.Error(),
		})
		return
	}

	result, errRefresh := registry.RefreshModelCatalogsWithPolicyAndProxy(c.Request.Context(), sources, home, proxyURL)
	if errRefresh != nil {
		c.JSON(http.StatusBadGateway, gin.H{
			"ok":                false,
			"error":             errRefresh.Error(),
			"catalog":           result.Catalog,
			"codex_catalog":     result.CodexCatalog,
			"devin_catalog":     result.DevinCatalog,
			"sources":           result.Sources,
			"catalogs":          result.Catalogs,
			"changed_providers": result.ChangedProviders,
		})
		return
	}

	h.refreshOpenAICompatibilityModelLimits(c.Request.Context(), compatProviders, proxyURL)
	h.refreshGoogleNativeModelLimits(c.Request.Context(), googleKeyEntries, proxyURL)

	c.JSON(http.StatusOK, gin.H{
		"ok":                true,
		"status":            "ok",
		"catalog":           result.Catalog,
		"codex_catalog":     result.CodexCatalog,
		"devin_catalog":     result.DevinCatalog,
		"sources":           result.Sources,
		"catalogs":          result.Catalogs,
		"changed_providers": result.ChangedProviders,
	})
}

// GetStaticModelDefinitions returns static model metadata for a given channel.
// Channel is provided via path param (:channel) or query param (?channel=...).
func (h *Handler) GetStaticModelDefinitions(c *gin.Context) {
	channel := strings.TrimSpace(c.Param("channel"))
	if channel == "" {
		channel = strings.TrimSpace(c.Query("channel"))
	}
	if channel == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "channel is required"})
		return
	}

	normalizedChannel := strings.ToLower(channel)
	models := registry.GetStaticModelDefinitionsByChannel(normalizedChannel)
	fromStatic := len(models) > 0
	fromPluginStatic := false
	isV8 := c.GetBool(ConfigV8ContextKey)
	var candidates []*registry.ModelInfo
	if isV8 && normalizedChannel == "antigravity" {
		candidates = registry.GetGlobalRegistry().GetModelCandidatesByProvider("antigravity")
	}
	if !fromStatic && len(candidates) == 0 {
		models, fromPluginStatic = h.pluginModelDefinitionsByChannel(channel)
	}
	if (fromStatic || fromPluginStatic) && isV8 && (normalizedChannel == "copilot" || normalizedChannel == "devin") {
		// Expose the same IDs used for OAuth rules before aliases and credential prefixes.
		prefix := normalizedChannel + "/"
		for _, model := range models {
			if model == nil {
				continue
			}
			id := strings.TrimSpace(model.ID)
			if id != "" && !strings.HasPrefix(id, prefix) {
				model.ID = prefix + id
			}
		}
	}
	if isV8 && len(candidates) > 0 {
		models = mergeModelDefinitionCandidates(models, candidates)
	}
	if len(models) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown channel", "channel": channel})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"channel": normalizedChannel,
		"models":  models,
	})
}

func mergeModelDefinitionCandidates(base, candidates []*registry.ModelInfo) []*registry.ModelInfo {
	if len(candidates) == 0 {
		return base
	}
	seen := make(map[string]struct{}, len(base)+len(candidates))
	for _, model := range base {
		if model == nil {
			continue
		}
		if key := strings.ToLower(strings.TrimSpace(model.ID)); key != "" {
			seen[key] = struct{}{}
		}
	}
	merged := append([]*registry.ModelInfo(nil), base...)
	for _, candidate := range candidates {
		if candidate == nil {
			continue
		}
		id := strings.TrimSpace(candidate.ID)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		candidate.ID = id
		merged = append(merged, candidate)
	}
	return merged
}

func (h *Handler) pluginModelDefinitionsByChannel(channel string) ([]*registry.ModelInfo, bool) {
	var host *pluginhost.Host
	if h != nil {
		h.mu.Lock()
		host = h.pluginHost
		h.mu.Unlock()
	}
	if host != nil {
		if models := host.ModelsForProvider(channel); len(models) > 0 {
			return models, true
		}
	}
	models := registry.GetGlobalRegistry().GetAvailableModelsByProvider(channel)
	if len(models) > 1 {
		sort.Slice(models, func(i, j int) bool {
			if models[i] == nil {
				return models[j] != nil
			}
			if models[j] == nil {
				return false
			}
			return models[i].ID < models[j].ID
		})
	}
	return models, false
}

func (h *Handler) refreshOpenAICompatibilityModelLimits(ctx context.Context, compats []config.OpenAICompatibility, proxyURL string) {
	if len(compats) == 0 {
		return
	}
	transport, _, errBuild := proxyutil.BuildHTTPTransport(proxyURL)
	if errBuild != nil {
		log.Warnf("management: openai-compatibility model context refresh skipped: %v", errBuild)
		return
	}
	client := &http.Client{}
	if transport != nil {
		client.Transport = transport
		defer transport.CloseIdleConnections()
	}
	// Lazily fetched models.dev catalog hints (Nvidia fallback only); the
	// catalog is public and fetched at refresh time, never hardcoded.
	var modelsDevNvidiaHints map[string]registry.ModelContextLimitHint
	modelsDevNvidiaFetched := false
	for i := range compats {
		compat := &compats[i]
		if compat.Disabled || strings.TrimSpace(compat.BaseURL) == "" {
			continue
		}
		apiKey := ""
		for _, entry := range compat.APIKeyEntries {
			if strings.TrimSpace(entry.APIKey) != "" {
				apiKey = strings.TrimSpace(entry.APIKey)
				break
			}
		}
		hints, errFetch := fetchOpenAICompatibilityModelLimits(ctx, client, compat, apiKey)
		if errFetch != nil {
			log.Warnf("management: openai-compatibility model context refresh failed for provider %s: %v", compat.Name, errFetch)
			continue
		}
		// integrate.api.nvidia.com omits context limits for some models
		// (for example minimaxai/minimax-m3.1-flash and z-ai/glm-5.3-flash)
		// even though build.nvidia.com publishes them. Its catalog API is
		// session-gated, so fall back to the public models.dev catalog
		// (fetched dynamically on each refresh) for still-missing models.
		// Values reported by the provider itself always win.
		if isNvidiaIntegrateBase(compat.BaseURL) && compatModelsMissingContextHints(compat, hints) {
			if !modelsDevNvidiaFetched {
				modelsDevNvidiaFetched = true
				catalogHints, errCatalog := fetchModelsDevProviderLimits(ctx, client, modelsDevCatalogURL, "nvidia")
				if errCatalog != nil {
					log.Warnf("management: models.dev catalog fetch for provider %s failed: %v", compat.Name, errCatalog)
				} else {
					modelsDevNvidiaHints = catalogHints
				}
			}
			if len(modelsDevNvidiaHints) > 0 {
				aliasPairs := make([]modelAliasPair, 0, len(compat.Models))
				for _, model := range compat.Models {
					aliasPairs = append(aliasPairs, modelAliasPair{name: model.Name, alias: model.Alias})
				}
				fillMissingModelLimitHints(hints, modelsDevNvidiaHints, aliasPairs)
			}
		}
		if len(hints) == 0 {
			continue
		}
		updated := registry.GetGlobalRegistry().ApplyProviderModelLimits(util.OpenAICompatibleProviderKey(compat.Name), hints)
		if updated > 0 {
			log.Infof("management: openai-compatibility model context refresh updated %d model(s) for provider %s", updated, compat.Name)
		}
	}
}

func fetchOpenAICompatibilityModelLimits(ctx context.Context, client *http.Client, compat *config.OpenAICompatibility, apiKey string) (map[string]registry.ModelContextLimitHint, error) {
	if client == nil {
		client = http.DefaultClient
	}
	baseURL := strings.TrimSuffix(strings.TrimSpace(compat.BaseURL), "/")
	url := baseURL + "/models"
	if strings.HasSuffix(strings.ToLower(baseURL), "/models") {
		url = baseURL
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, errNewRequest := http.NewRequestWithContext(fetchCtx, http.MethodGet, url, nil)
	if errNewRequest != nil {
		return nil, errNewRequest
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "CLIProxyAPI model context refresh")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	for name, value := range compat.Headers {
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if name == "" || value == "" || strings.EqualFold(name, "Authorization") {
			continue
		}
		req.Header.Set(name, value)
	}
	resp, errDo := client.Do(req)
	if errDo != nil {
		return nil, errDo
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.Debugf("management: close openai-compatibility model list body: %v", errClose)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, errRead := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if errRead != nil {
		return nil, errRead
	}
	aliasPairs := make([]modelAliasPair, 0, len(compat.Models))
	for _, model := range compat.Models {
		aliasPairs = append(aliasPairs, modelAliasPair{name: model.Name, alias: model.Alias})
	}
	return parseModelLimitHints(body, aliasPairs)
}

// modelAliasPair mirrors a configured upstream name and its client alias so
// provider-reported limits can be keyed by both.
type modelAliasPair struct {
	name  string
	alias string
}

// parseModelLimitHints extracts context/output limit hints from a model-list
// payload. OpenAI-compatible endpoints use a `data` array; the native Google
// models.list endpoint uses `models` with `models/`-prefixed names.
func parseModelLimitHints(body []byte, models []modelAliasPair) (map[string]registry.ModelContextLimitHint, error) {
	doc := ojson.NewDoc(body)
	data := doc.Get("data")
	if !data.IsArray() {
		data = doc.Get("models")
	}
	if !data.IsArray() {
		data = doc.Get("@this")
	}
	if !data.IsArray() {
		return nil, fmt.Errorf("models response missing data array")
	}
	intField := func(item ojson.Result, keys ...string) int {
		for _, key := range keys {
			value := item.Get(key).Int()
			if value > 0 {
				return int(value)
			}
		}
		return 0
	}
	hints := make(map[string]registry.ModelContextLimitHint)
	data.ForEach(func(_, item ojson.Result) bool {
		id := strings.TrimSpace(item.Get("id").String())
		if id == "" {
			id = strings.TrimSpace(item.Get("name").String())
			id = strings.TrimPrefix(id, "models/")
		}
		if id == "" {
			return true
		}
		limits := item.Get("capabilities.limits")
		hint := registry.ModelContextLimitHint{
			// Top-level fields cover OpenAI-compatible and vLLM-style lists.
			// Nested features/metadata/context_window covers NIM-style
			// metadata payloads (self-hosted NIM /v1/models and metadata).
			ContextLength:       firstPositiveContextLimit(intField(item, "context_length", "max_model_len", "max_context_length", "context_window", "max_context_window", "features.context_window", "features.max_model_len", "features.context_length", "metadata.context_window", "metadata.max_model_len"), int(limits.Get("context").Int())),
			InputTokenLimit:     firstPositiveContextLimit(intField(item, "inputTokenLimit", "input_token_limit", "max_input_tokens", "features.input_token_limit", "features.max_input_tokens"), int(limits.Get("input").Int())),
			OutputTokenLimit:    firstPositiveContextLimit(intField(item, "outputTokenLimit", "output_token_limit", "max_output_tokens", "features.max_output_tokens"), int(limits.Get("output").Int())),
			MaxCompletionTokens: firstPositiveContextLimit(intField(item, "max_completion_tokens", "outputTokenLimit", "output_token_limit", "max_output_tokens", "features.max_output_tokens"), int(limits.Get("output").Int())),
		}
		if hint.ContextLength == 0 && hint.InputTokenLimit == 0 && hint.MaxCompletionTokens == 0 && hint.OutputTokenLimit == 0 {
			return true
		}
		hints[id] = hint
		return true
	})
	for _, model := range models {
		hint, okHint := hints[strings.TrimSpace(model.name)]
		if okHint && strings.TrimSpace(model.alias) != "" {
			hints[strings.TrimSpace(model.alias)] = hint
		}
	}
	return hints, nil
}

// googleNativeKeyEntry pairs a Gemini/Interactions API-key config entry with
// the registry provider key its models were registered under.
type googleNativeKeyEntry struct {
	provider string
	key      config.GeminiKey
}

func (h *Handler) refreshGoogleNativeModelLimits(ctx context.Context, entries []googleNativeKeyEntry, proxyURL string) {
	if len(entries) == 0 {
		return
	}
	transport, _, errBuild := proxyutil.BuildHTTPTransport(proxyURL)
	if errBuild != nil {
		log.Warnf("management: google native model context refresh skipped: %v", errBuild)
		return
	}
	client := &http.Client{}
	if transport != nil {
		client.Transport = transport
		defer transport.CloseIdleConnections()
	}
	for _, entry := range entries {
		apiKey := strings.TrimSpace(entry.key.APIKey)
		if apiKey == "" {
			continue
		}
		baseURL := strings.TrimSpace(entry.key.BaseURL)
		if baseURL != "" {
			if parsed, errParse := url.Parse(baseURL); errParse == nil && parsed.Host != "" && !strings.EqualFold(parsed.Host, "generativelanguage.googleapis.com") {
				continue
			}
		}
		aliasPairs := make([]modelAliasPair, 0, len(entry.key.Models))
		for _, model := range entry.key.Models {
			aliasPairs = append(aliasPairs, modelAliasPair{name: model.Name, alias: model.Alias})
		}
		hints, errFetch := fetchGoogleNativeModelLimits(ctx, client, baseURL, apiKey, entry.key.Headers, aliasPairs)
		if errFetch != nil {
			log.Warnf("management: google native model context refresh failed for provider %s: %v", entry.provider, errFetch)
			continue
		}
		if len(hints) == 0 {
			continue
		}
		updated := registry.GetGlobalRegistry().ApplyProviderModelLimits(entry.provider, hints)
		if updated > 0 {
			log.Infof("management: google native model context refresh updated %d model(s) for provider %s", updated, entry.provider)
		}
	}
}

// fetchGoogleNativeModelLimits lists models through the native Google
// models.list endpoint (`v1beta/models`), which reports inputTokenLimit and
// outputTokenLimit per model. Google treats an Authorization: Bearer header
// as an OAuth credential, so the API key is sent only as x-goog-api-key.
// Pagination is followed via nextPageToken.
func fetchGoogleNativeModelLimits(ctx context.Context, client *http.Client, baseURL string, apiKey string, headers map[string]string, models []modelAliasPair) (map[string]registry.ModelContextLimitHint, error) {
	if client == nil {
		client = http.DefaultClient
	}
	endpoint := "https://generativelanguage.googleapis.com/v1beta/models"
	if trimmed := strings.TrimSpace(baseURL); trimmed != "" {
		if parsed, errParse := url.Parse(trimmed); errParse == nil && parsed.Host != "" {
			scheme := parsed.Scheme
			if scheme == "" {
				scheme = "https"
			}
			endpoint = scheme + "://" + parsed.Host + "/v1beta/models"
		}
	}
	hints := make(map[string]registry.ModelContextLimitHint)
	pageToken := ""
	for page := 0; page < 5; page++ {
		pageURL := endpoint + "?pageSize=1000"
		if pageToken != "" {
			pageURL += "&pageToken=" + url.QueryEscape(pageToken)
		}
		fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		req, errNewRequest := http.NewRequestWithContext(fetchCtx, http.MethodGet, pageURL, nil)
		if errNewRequest != nil {
			cancel()
			return nil, errNewRequest
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "CLIProxyAPI model context refresh")
		if apiKey != "" {
			req.Header.Set("x-goog-api-key", apiKey)
		}
		for name, value := range headers {
			name = strings.TrimSpace(name)
			value = strings.TrimSpace(value)
			if name == "" || value == "" || strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "x-goog-api-key") {
				continue
			}
			req.Header.Set(name, value)
		}
		resp, errDo := client.Do(req)
		if errDo != nil {
			cancel()
			return nil, errDo
		}
		body, errRead := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		errClose := resp.Body.Close()
		cancel()
		if errRead != nil {
			return nil, errRead
		}
		if errClose != nil {
			log.Debugf("management: close google native model list body: %v", errClose)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("status %d", resp.StatusCode)
		}
		pageHints, errParse := parseModelLimitHints(body, models)
		if errParse != nil {
			return nil, errParse
		}
		for id, hint := range pageHints {
			hints[id] = hint
		}
		pageToken = strings.TrimSpace(ojson.NewDoc(body).Get("nextPageToken").String())
		if pageToken == "" {
			break
		}
	}
	return hints, nil
}

// modelsDevCatalogURL is the public models.dev catalog document, fetched
// dynamically at refresh time (never bundled or hardcoded per model).
const modelsDevCatalogURL = "https://models.dev/api.json"

func isNvidiaIntegrateBase(baseURL string) bool {
	parsed, errParse := url.Parse(strings.TrimSpace(baseURL))
	return errParse == nil && strings.EqualFold(parsed.Host, "integrate.api.nvidia.com")
}

func compatModelsMissingContextHints(compat *config.OpenAICompatibility, hints map[string]registry.ModelContextLimitHint) bool {
	if compat == nil {
		return false
	}
	for _, model := range compat.Models {
		for _, id := range []string{strings.TrimSpace(model.Name), strings.TrimSpace(model.Alias)} {
			if id == "" {
				continue
			}
			hint, okHint := hints[id]
			if !okHint || (hint.ContextLength <= 0 && hint.InputTokenLimit <= 0) {
				return true
			}
		}
	}
	return false
}

// fillMissingModelLimitHints fills zero-valued hint fields from catalog
// hints and mirrors upstream names to configured aliases. Provider-reported
// values already present in hints are never overwritten.
func fillMissingModelLimitHints(hints map[string]registry.ModelContextLimitHint, catalogHints map[string]registry.ModelContextLimitHint, models []modelAliasPair) {
	if hints == nil || len(catalogHints) == 0 {
		return
	}
	for id, catalogHint := range catalogHints {
		existing, okHint := hints[id]
		if !okHint {
			hints[id] = catalogHint
			continue
		}
		if existing.ContextLength <= 0 {
			existing.ContextLength = catalogHint.ContextLength
		}
		if existing.InputTokenLimit <= 0 {
			existing.InputTokenLimit = catalogHint.InputTokenLimit
		}
		if existing.OutputTokenLimit <= 0 {
			existing.OutputTokenLimit = catalogHint.OutputTokenLimit
		}
		if existing.MaxCompletionTokens <= 0 {
			existing.MaxCompletionTokens = catalogHint.MaxCompletionTokens
		}
		hints[id] = existing
	}
	for _, model := range models {
		hint, okHint := hints[strings.TrimSpace(model.name)]
		if okHint && strings.TrimSpace(model.alias) != "" {
			if _, exists := hints[strings.TrimSpace(model.alias)]; !exists {
				hints[strings.TrimSpace(model.alias)] = hint
			}
		}
	}
}

// fetchModelsDevProviderLimits downloads the public models.dev catalog and
// returns context/output limit hints for one provider id, keyed by model id.
func fetchModelsDevProviderLimits(ctx context.Context, client *http.Client, catalogURL string, providerID string) (map[string]registry.ModelContextLimitHint, error) {
	if client == nil {
		client = http.DefaultClient
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, errNewRequest := http.NewRequestWithContext(fetchCtx, http.MethodGet, catalogURL, nil)
	if errNewRequest != nil {
		return nil, errNewRequest
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "CLIProxyAPI model context refresh")
	resp, errDo := client.Do(req)
	if errDo != nil {
		return nil, errDo
	}
	defer func() {
		if errClose := resp.Body.Close(); errClose != nil {
			log.Debugf("management: close models.dev catalog body: %v", errClose)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, errRead := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if errRead != nil {
		return nil, errRead
	}
	doc := ojson.NewDoc(body)
	models := doc.Get(providerID).Get("models")
	if !models.IsObject() {
		return nil, fmt.Errorf("models.dev catalog missing provider %s models", providerID)
	}
	hints := make(map[string]registry.ModelContextLimitHint)
	models.ForEach(func(key, item ojson.Result) bool {
		id := strings.TrimSpace(item.Get("id").String())
		if id == "" {
			id = strings.TrimSpace(key.String())
		}
		if id == "" {
			return true
		}
		limit := item.Get("limit")
		contextLimit := int(limit.Get("context").Int())
		outputLimit := int(limit.Get("output").Int())
		if contextLimit <= 0 && outputLimit <= 0 {
			return true
		}
		hints[id] = registry.ModelContextLimitHint{
			ContextLength:       contextLimit,
			OutputTokenLimit:    outputLimit,
			MaxCompletionTokens: outputLimit,
		}
		return true
	})
	return hints, nil
}

func firstPositiveContextLimit(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}
