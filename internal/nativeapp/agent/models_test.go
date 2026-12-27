package agent

import (
	"testing"

	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
)

func TestAgentRefreshesModelsFromSettings(t *testing.T) {
	w := NewAgentPanel(&core.App{}, "", "")
	w.Draft.Set(true)
	providers := []llmconfig.ProviderConfig{
		{ID: "local", DefaultModel: "first"},
		{ID: "remote", DefaultModel: "second"},
	}
	w.applyProviders(providers, services.AgentDefaults{ProviderID: "local"})
	if !w.Ready.Peek() || !w.hasModels.Peek() || w.modelName.Peek() != "first" {
		t.Fatal("first saved model unavailable")
	}
	w.setModel("remote", "second")
	w.applyProviders(providers, services.AgentDefaults{ProviderID: "local", Model: "new"})
	if w.modelName.Peek() != "second" {
		t.Fatal("settings refresh replaced the draft's explicit choice")
	}
	w.applyProviders(providers[:1], services.AgentDefaults{})
	if w.Ready.Peek() || !w.hasModels.Peek() {
		t.Fatal("removed service should block sending but allow another model to be selected")
	}
	w.setModel("local", "first")
	if !w.Ready.Peek() {
		t.Fatal("remaining model unavailable")
	}
	w.applyProviders(nil, services.AgentDefaults{})
	if w.Ready.Peek() || w.hasModels.Peek() {
		t.Fatal("last deletion should return to the settings link")
	}
}
