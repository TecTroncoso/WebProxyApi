package management

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
)

func TestGetStaticModelDefinitionsV8MergesDiscoveredAntigravityCandidatesLeavingV0Unchanged(t *testing.T) {
	reg := registry.GetGlobalRegistry()
	const clientID = "issue-8839-mgmt-ag"
	reg.UnregisterClient(clientID)
	t.Cleanup(func() { reg.UnregisterClient(clientID) })

	if _, ok := reg.ReplaceClientModelsWithCandidates(clientID, "antigravity", reg.ClientRegistrationEpoch(clientID), nil, []*registry.ModelInfo{
		{ID: "gemini-4-hydrogen-xhigh", DisplayName: "Should Not Clobber Static"},
		{ID: "gemini-4-hydrogen-low", DisplayName: "Gemini 4 Hydrogen (Low)", Type: "antigravity", OwnedBy: "antigravity"},
		{ID: "gemini-4-hydrogen-sonar", DisplayName: "Gemini 4 Hydrogen Sonar", Type: "antigravity", OwnedBy: "antigravity"},
	}); !ok {
		t.Fatal("ReplaceClientModelsWithCandidates failed")
	}

	h := NewHandlerWithoutConfigFilePath(&config.Config{AuthDir: t.TempDir()}, nil)
	invoke := func(v8 bool) []registry.ModelInfo {
		t.Helper()
		gin.SetMode(gin.TestMode)
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		if v8 {
			ctx.Set(ConfigV8ContextKey, true)
		}
		ctx.Params = gin.Params{{Key: "channel", Value: "Antigravity"}}
		ctx.Request = httptest.NewRequest(http.MethodGet, "/v8/management/routing/model-definitions/Antigravity", nil)
		h.GetStaticModelDefinitions(ctx)
		if rec.Code != http.StatusOK {
			t.Fatalf("v8=%t status=%d body=%s", v8, rec.Code, rec.Body.String())
		}
		var body struct {
			Models []registry.ModelInfo `json:"models"`
		}
		if errUnmarshal := json.Unmarshal(rec.Body.Bytes(), &body); errUnmarshal != nil {
			t.Fatalf("unmarshal: %v", errUnmarshal)
		}
		return body.Models
	}

	v8Models := invoke(true)
	v0Models := invoke(false)
	staticModels := registry.GetStaticModelDefinitionsByChannel("antigravity")
	if len(v0Models) != len(staticModels) {
		t.Fatalf("v0 len=%d, want static len=%d", len(v0Models), len(staticModels))
	}
	if len(v8Models) != len(staticModels)+2 {
		t.Fatalf("v8 len=%d, want %d", len(v8Models), len(staticModels)+2)
	}
	for i := range staticModels {
		if v8Models[i].ID != staticModels[i].ID || v8Models[i].DisplayName != staticModels[i].DisplayName {
			t.Fatalf("v8Models[%d] = (%q, %q), want static (%q, %q)", i, v8Models[i].ID, v8Models[i].DisplayName, staticModels[i].ID, staticModels[i].DisplayName)
		}
	}
	if v8Models[len(staticModels)].ID != "gemini-4-hydrogen-low" || v8Models[len(staticModels)+1].ID != "gemini-4-hydrogen-sonar" {
		t.Fatalf("appended candidates = [%q, %q], want [gemini-4-hydrogen-low, gemini-4-hydrogen-sonar]",
			v8Models[len(staticModels)].ID, v8Models[len(staticModels)+1].ID)
	}
}
