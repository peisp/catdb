package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/settings"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func settingsAIApp(t *testing.T) (*core.App, *fakeAgentSettings, *settings.SettingsWindow, *ui.Tester) {
	t.Helper()
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{
			{ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic, DefaultModel: "claude-x"},
			{ID: "p2", Name: "DeepSeek", Type: llmconfig.TypeOpenAICompat, DefaultModel: "deepseek-chat"},
		},
		defaults: services.AgentDefaults{ProviderID: "p2", Model: "deepseek-chat"},
		runtime:  llmconfig.DefaultSettings(),
	}
	return settingsAIAppWith(t, f)
}

func settingsAIAppWith(t *testing.T, f *fakeAgentSettings) (*core.App, *fakeAgentSettings, *settings.SettingsWindow, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	a.Deps.AgentSettings = f
	sw := settings.NewSettingsWindow(a)
	// Render only the AI section: the full settings view touches the updater
	// plugin, which unit tests do not start.
	tt := ui.NewTester(func() {
		sw.Ctx = ui.Current()
		ui.Column().Children(sw.Ai.Section)
		sw.LoadAI()
	}, 560, 900)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if sw.Ai.Loaded.Peek() {
			break
		}
	}
	if !sw.Ai.Loaded.Peek() {
		t.Fatal("AI settings did not load")
	}
	tt.Frame()
	return a, f, sw, tt
}

func TestSettingsAIListsProviders(t *testing.T) {
	_, _, sw, tt := settingsAIApp(t)
	for _, want := range []string{locales.SettingsAiProviders(), "DeepSeek · OpenAI",
		locales.SettingsAiLimits(), locales.SettingsAiPrivacy()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in settings: %q", want, tt.Texts())
		}
	}
	if sw.Ai.CurrentID != "p2" {
		t.Fatalf("selected provider = %q, want the default p2", sw.Ai.CurrentID)
	}
	if sw.Ai.Model.Peek() != "deepseek-chat" {
		t.Fatalf("form model = %q", sw.Ai.Model.Peek())
	}
}

func TestSettingsAISavesProviderAndDefaults(t *testing.T) {
	_, f, sw, tt := settingsAIApp(t)
	ai := sw.Ai

	ai.NewProvider()
	ai.Name.Set("Local")
	ai.Base.Set("http://localhost:11434/v1")
	ai.Model.Set("llama3")
	ai.Key.Set("sk-test")
	ai.SaveProvider()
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

	ai.DefaultPick.Set("Claude · Anthropic")
	ai.DefaultModel.Set("claude-y")
	ai.SaveDefaults()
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
	ai := sw.Ai
	ai.Privacy.Set(false)
	ai.MaxIter.Set("5")
	ai.StmtTimeout.Set("30")
	ai.TxTimeout.Set("120")
	ai.ResultRows.Set("10")
	ai.TokenBudget.Set("1000")
	ai.CompactAuto.Set(false)
	ai.CompactThreshold.Set("0.5")
	ai.SaveLimits()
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
	sw.Ai.Deleting = "DeepSeek"
	sw.Ai.DeleteProvider()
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

func TestSettingsAuditListAndPaging(t *testing.T) {
	rows := int64(3)
	ms := int64(12)
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{{ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic, DefaultModel: "m"}},
		defaults:  services.AgentDefaults{ProviderID: "p1", Model: "m"},
		runtime:   llmconfig.DefaultSettings(),
		auditPages: []services.AuditPage{{
			Entries: []storage.AgentAuditEntry{{
				ID: "a1", ConnID: "1", Class: "UPDATE", SQL: "UPDATE t SET x = 1", Status: "ok",
				Rows: &rows, DurationMS: &ms,
			}},
			HasMore: true,
		}, {
			Entries: []storage.AgentAuditEntry{{ID: "a2", ConnID: "1", Class: "SELECT", SQL: "SELECT 1", Status: "ok"}},
		}},
	}
	_, _, sw, tt := settingsAIAppWith(t, f)
	ai := sw.Ai
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(ai.AuditEntries.Peek()) > 0 {
			break
		}
	}
	entries := ai.AuditEntries.Peek()
	if len(entries) != 1 || entries[0].ID != "a1" {
		t.Fatalf("audit entries = %+v", entries)
	}
	if !tt.HasText("Agent Audit") || !tt.HasText(locales.AgentSettingsAuditColSql()) {
		t.Fatalf("audit section not rendered: %q", tt.Texts())
	}
	if !ai.AuditHasMore.Peek() {
		t.Fatal("has more should be true")
	}

	ai.LoadAudit(1)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ai.AuditPage == 1 && !ai.AuditLoading.Peek() {
			break
		}
	}
	t.Logf("after load: page=%d entries=%d loading=%v queries=%+v", ai.AuditPage, len(ai.AuditEntries.Peek()), ai.AuditLoading.Peek(), f.auditQueries)
	if ai.AuditPage != 1 || len(ai.AuditEntries.Peek()) != 1 || ai.AuditEntries.Peek()[0].ID != "a2" {
		t.Fatalf("page 2 = %d %+v queries=%+v", ai.AuditPage, ai.AuditEntries.Peek(), f.auditQueries)
	}
	lastQuery := f.auditQueries[len(f.auditQueries)-1]
	if lastQuery.Offset != settings.AuditPageSize || lastQuery.Limit != settings.AuditPageSize {
		t.Fatalf("query = %+v", lastQuery)
	}
}

func TestSettingsAuditFilterAndClear(t *testing.T) {
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{{ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic, DefaultModel: "m"}},
		defaults:  services.AgentDefaults{ProviderID: "p1", Model: "m"},
		runtime:   llmconfig.DefaultSettings(),
	}
	_, _, sw, tt := settingsAIAppWith(t, f)
	ai := sw.Ai

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !ai.AuditLoading.Peek() {
			break
		}
	}
	before := len(f.auditQueries)
	ai.AuditPick.Set("Local MySQL")
	ai.PickAuditConn()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(f.auditQueries) > before {
			break
		}
	}
	if ai.AuditConnID != "1" {
		t.Fatalf("audit conn = %q", ai.AuditConnID)
	}
	last := f.auditQueries[len(f.auditQueries)-1]
	if last.ConnID != "1" {
		t.Fatalf("query conn = %q queries=%+v", last.ConnID, f.auditQueries)
	}

	ai.Retention.Set("7")
	ai.ClearAudit()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ai.Runtime.AuditRetentionDays == 7 {
			break
		}
	}
	if ai.Runtime.AuditRetentionDays != 7 || !f.runtimeSaved {
		t.Fatalf("retention = %d saved=%v", ai.Runtime.AuditRetentionDays, f.runtimeSaved)
	}
}

func TestSettingsPricingRowsAndSave(t *testing.T) {
	runtime := llmconfig.DefaultSettings()
	runtime.Pricing = map[string]llmconfig.ModelPricing{
		"claude-x": {InputPer1M: 3, OutputPer1M: 15, CacheReadPer1M: 0.3},
	}
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{{ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic, DefaultModel: "claude-x"}},
		defaults:  services.AgentDefaults{ProviderID: "p1", Model: "claude-x"},
		runtime:   runtime,
	}
	_, _, sw, tt := settingsAIAppWith(t, f)
	ai := sw.Ai
	if len(ai.Pricing.Peek()) != 1 {
		t.Fatalf("pricing rows = %d", len(ai.Pricing.Peek()))
	}
	if !tt.HasText("Model Pricing") {
		t.Fatalf("pricing section missing: %q", tt.Texts())
	}
	row := ai.Pricing.Peek()[0]
	if row.Input.Peek() != "3" || row.Output.Peek() != "15" {
		t.Fatalf("row prices = %s/%s", row.Input.Peek(), row.Output.Peek())
	}
	row.Cache.Set("0.5")
	ai.AddPricingRow()
	next := ai.Pricing.Peek()[1]
	next.Model.Set("local")
	next.Input.Set("1.5")
	ai.SavePricing()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if f.runtimeSaved {
			break
		}
	}
	if !f.runtimeSaved {
		t.Fatal("pricing was not saved")
	}
	got := f.runtime.Pricing
	if got["claude-x"].CacheReadPer1M != 0.5 || got["local"].InputPer1M != 1.5 {
		t.Fatalf("pricing = %+v", got)
	}
}

func TestSettingsAISaveKeepsModels(t *testing.T) {
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{{
			ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic,
			DefaultModel: "claude-x",
			Models:       []llm.ModelInfo{{ID: "claude-x", ContextWindow: 200000, SupportsTools: true}},
		}},
		defaults: services.AgentDefaults{ProviderID: "p1", Model: "claude-x"},
		runtime:  llmconfig.DefaultSettings(),
	}
	_, f, sw, tt := settingsAIAppWith(t, f)
	ai := sw.Ai
	ai.LoadProvider(f.providers[0])
	ai.Model.Set("claude-y")
	ai.SaveProvider()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(f.saved) > 0 {
			break
		}
	}
	if len(f.saved) != 1 {
		t.Fatalf("saved = %+v", f.saved)
	}
	models := f.saved[0].Models
	if len(models) != 2 || models[0].ID != "claude-x" || models[0].ContextWindow != 200000 {
		t.Fatalf("models lost: %+v", models)
	}
	if models[1].ID != "claude-y" {
		t.Fatalf("new default model not added: %+v", models)
	}
}

func TestSettingsAIFetchModels(t *testing.T) {
	f := &fakeAgentSettings{
		providers: []llmconfig.ProviderConfig{{ID: "p1", Name: "Claude", Type: llmconfig.TypeAnthropic, DefaultModel: "old"}},
		defaults:  services.AgentDefaults{ProviderID: "p1", Model: "old"},
		runtime:   llmconfig.DefaultSettings(),
		models: []llm.ModelInfo{
			{ID: "a", ContextWindow: 1000, SupportsTools: true},
			{ID: "b"},
		},
	}
	_, _, sw, tt := settingsAIAppWith(t, f)
	ai := sw.Ai
	ai.LoadProvider(f.providers[0])
	ai.FetchModels()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(ai.Models.Peek()) == 2 {
			break
		}
	}
	if got := settings.ModelIDs(ai.Models.Peek()); len(got) != 2 || got[0] != "a" {
		t.Fatalf("models = %+v", got)
	}
	if ai.Model.Peek() != "a" {
		t.Fatalf("default model = %q", ai.Model.Peek())
	}
	if summary := settings.ModelSummary(ai.Models.Peek(), "a"); summary == "" {
		t.Fatal("model summary is empty")
	}
}
