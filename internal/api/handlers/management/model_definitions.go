package management

import (
	"context"
	"fmt"
	"io"
	"net/http"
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
	home := false
	proxyURL := ""
	if h != nil {
		h.mu.Lock()
		if h.cfg != nil {
			sources = h.cfg.Models
			home = h.cfg.Home.Enabled
			proxyURL = h.cfg.ProxyURL
			compatProviders = append(compatProviders, h.cfg.OpenAICompatibility...)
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
	doc := ojson.NewDoc(body)
	data := doc.Get("data")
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
			ContextLength:       firstPositiveContextLimit(intField(item, "context_length", "max_model_len", "max_context_length", "context_window", "max_context_window"), int(limits.Get("context").Int())),
			InputTokenLimit:     firstPositiveContextLimit(intField(item, "inputTokenLimit", "input_token_limit", "max_input_tokens"), int(limits.Get("input").Int())),
			OutputTokenLimit:    firstPositiveContextLimit(intField(item, "outputTokenLimit", "output_token_limit", "max_output_tokens"), int(limits.Get("output").Int())),
			MaxCompletionTokens: firstPositiveContextLimit(intField(item, "max_completion_tokens", "outputTokenLimit", "output_token_limit", "max_output_tokens"), int(limits.Get("output").Int())),
		}
		if hint.ContextLength == 0 && hint.InputTokenLimit == 0 && hint.MaxCompletionTokens == 0 && hint.OutputTokenLimit == 0 {
			return true
		}
		hints[id] = hint
		return true
	})
	for _, model := range compat.Models {
		hint, okHint := hints[strings.TrimSpace(model.Name)]
		if okHint && strings.TrimSpace(model.Alias) != "" {
			hints[strings.TrimSpace(model.Alias)] = hint
		}
	}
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
