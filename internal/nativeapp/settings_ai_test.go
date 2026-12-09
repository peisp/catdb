package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/llmconfig"
	"catdb/internal/services"
)

func settingsAIApp(t *testing.T) (*App, *fakeAgentSettings, *settingsWindow, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{})
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{
			{ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic, DefaultModel: "claude-x"},
			{ID: "p2", Name: "DeepSeek", Type: llmconfig.TypeOpenAICompat, DefaultModel: "deepseek-chat"},
		},
		defaults: services.AgentDefaults{ProviderID: "p2", Model: "deepseek-chat"},
		runtime:  llmconfig.DefaultSettings(),
	}
	a.deps.AgentSettings = f
	sw := newSettingsWindow(a)
	// Render only the AI section: the full settings view touches the updater
	// plugin, which unit tests do not start.
	tt := ui.NewTester(func() {
		sw.ctx = ui.Current()
		ui.Column().Children(sw.ai.section)
		sw.loadAI()
	}, 560, 900)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if sw.ai.loaded.Peek() {
			break
		}
	}
	if !sw.ai.loaded.Peek() {
		t.Fatal("AI settings did not load")
	}
	tt.Frame()
	return a, f, sw, tt
}

func TestSettingsAIListsProviders(t *testing.T) {
	_, _, sw, tt := settingsAIApp(t)
	for _, want := range []string{bridge.Tr("settings.ai.providers"), "DeepSeek · OpenAI",
		bridge.Tr("settings.ai.limits"), bridge.Tr("settings.ai.privacy")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in settings: %q", want, tt.Texts())
		}
	}
	if sw.ai.currentID != "p2" {
		t.Fatalf("selected provider = %q, want the default p2", sw.ai.currentID)
	}
	if sw.ai.model.Peek() != "deepseek-chat" {
		t.Fatalf("form model = %q", sw.ai.model.Peek())
	}
}

func TestSettingsAISavesProviderAndDefaults(t *testing.T) {
	_, f, sw, tt := settingsAIApp(t)
	ai := sw.ai

	ai.newProvider()
	ai.name.Set("Local")
	ai.base.Set("http://localhost:11434/v1")
	ai.model.Set("llama3")
	ai.key.Set("sk-test")
	ai.saveProvider()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(f.saved) == 1 {
			break
		}
	}
	if len(f.saved) != 1 {
		t.Fatalf("saved = %+v", f.saved)
	}
	if f.saved[0].Name != "Local" || f.saved[0].DefaultModel != "llama3" {
		t.Fatalf("saved provider = %+v", f.saved[0])
	}
	if len(f.keys) != 1 || f.keys[0] != "p1:sk-test" {
		t.Fatalf("keys = %+v", f.keys)
	}

	ai.defaultPick.Set("Claude · Anthropic")
	ai.defaultModel.Set("claude-y")
	ai.saveDefaults()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if f.defaults.ProviderID == "p1" {
			break
		}
	}
	if f.defaults.ProviderID != "p1" || f.defaults.Model != "claude-y" {
		t.Fatalf("defaults = %+v", f.defaults)
	}
}

func TestSettingsAISavesLimits(t *testing.T) {
	_, f, sw, tt := settingsAIApp(t)
	ai := sw.ai
	ai.privacy.Set(false)
	ai.maxIter.Set("5")
	ai.stmtTimeout.Set("30")
	ai.txTimeout.Set("120")
	ai.resultRows.Set("10")
	ai.tokenBudget.Set("1000")
	ai.compactAuto.Set(false)
	ai.compactThreshold.Set("0.5")
	ai.saveLimits()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if f.runtimeSaved {
			break
		}
	}
	if !f.runtimeSaved {
		t.Fatal("runtime settings were not saved")
	}
	got := f.runtime
	if got.PrivacySendRowData || got.MaxIterations != 5 || got.StmtTimeoutSec != 30 ||
		got.TxIdleTimeoutSec != 120 || got.LLMResultRows != 10 || got.SessionTokenBudget != 1000 ||
		got.CompactAuto || got.CompactThreshold != 0.5 {
		t.Fatalf("runtime = %+v", got)
	}
}

func TestSettingsAIDeletesProvider(t *testing.T) {
	_, f, sw, tt := settingsAIApp(t)
	sw.ai.deleting = "DeepSeek"
	sw.ai.deleteProvider()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(f.deleted) == 1 {
			break
		}
	}
	if len(f.deleted) != 1 || f.deleted[0] != "p2" {
		t.Fatalf("deleted = %+v", f.deleted)
	}
}
