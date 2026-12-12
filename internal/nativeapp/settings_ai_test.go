package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func settingsAIApp(t *testing.T) (*core.App, *fakeAgentSettings, *settingsWindow, *ui.Tester) {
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

func settingsAIAppWith(t *testing.T, f *fakeAgentSettings) (*core.App, *fakeAgentSettings, *settingsWindow, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	a.Deps.AgentSettings = f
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
	for _, want := range []string{locales.SettingsAiProviders(), "DeepSeek · OpenAI",
		locales.SettingsAiLimits(), locales.SettingsAiPrivacy()} {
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
	ai := sw.ai
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(ai.auditEntries.Peek()) > 0 {
			break
		}
	}
	entries := ai.auditEntries.Peek()
	if len(entries) != 1 || entries[0].ID != "a1" {
		t.Fatalf("audit entries = %+v", entries)
	}
	if !tt.HasText("Agent Audit") || !tt.HasText(locales.AgentSettingsAuditColSql()) {
		t.Fatalf("audit section not rendered: %q", tt.Texts())
	}
	if !ai.auditHasMore.Peek() {
		t.Fatal("has more should be true")
	}

	ai.loadAudit(1)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ai.auditPage == 1 && !ai.auditLoading.Peek() {
			break
		}
	}
	t.Logf("after load: page=%d entries=%d loading=%v queries=%+v", ai.auditPage, len(ai.auditEntries.Peek()), ai.auditLoading.Peek(), f.auditQueries)
	if ai.auditPage != 1 || len(ai.auditEntries.Peek()) != 1 || ai.auditEntries.Peek()[0].ID != "a2" {
		t.Fatalf("page 2 = %d %+v queries=%+v", ai.auditPage, ai.auditEntries.Peek(), f.auditQueries)
	}
	lastQuery := f.auditQueries[len(f.auditQueries)-1]
	if lastQuery.Offset != auditPageSize || lastQuery.Limit != auditPageSize {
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
	ai := sw.ai

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !ai.auditLoading.Peek() {
			break
		}
	}
	before := len(f.auditQueries)
	ai.auditPick.Set("Local MySQL")
	ai.pickAuditConn()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(f.auditQueries) > before {
			break
		}
	}
	if ai.auditConnID != "1" {
		t.Fatalf("audit conn = %q", ai.auditConnID)
	}
	last := f.auditQueries[len(f.auditQueries)-1]
	if last.ConnID != "1" {
		t.Fatalf("query conn = %q queries=%+v", last.ConnID, f.auditQueries)
	}

	ai.retention.Set("7")
	ai.clearAudit()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ai.runtime.AuditRetentionDays == 7 {
			break
		}
	}
	if ai.runtime.AuditRetentionDays != 7 || !f.runtimeSaved {
		t.Fatalf("retention = %d saved=%v", ai.runtime.AuditRetentionDays, f.runtimeSaved)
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
	ai := sw.ai
	if len(ai.pricing.Peek()) != 1 {
		t.Fatalf("pricing rows = %d", len(ai.pricing.Peek()))
	}
	if !tt.HasText("Model Pricing") {
		t.Fatalf("pricing section missing: %q", tt.Texts())
	}
	row := ai.pricing.Peek()[0]
	if row.input.Peek() != "3" || row.output.Peek() != "15" {
		t.Fatalf("row prices = %s/%s", row.input.Peek(), row.output.Peek())
	}
	row.cache.Set("0.5")
	ai.addPricingRow()
	next := ai.pricing.Peek()[1]
	next.model.Set("local")
	next.input.Set("1.5")
	ai.savePricing()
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
	ai := sw.ai
	ai.loadProvider(f.providers[0])
	ai.model.Set("claude-y")
	ai.saveProvider()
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
	ai := sw.ai
	ai.loadProvider(f.providers[0])
	ai.fetchModels()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(ai.models.Peek()) == 2 {
			break
		}
	}
	if got := modelIDs(ai.models.Peek()); len(got) != 2 || got[0] != "a" {
		t.Fatalf("models = %+v", got)
	}
	if ai.model.Peek() != "a" {
		t.Fatalf("default model = %q", ai.model.Peek())
	}
	if summary := modelSummary(ai.models.Peek(), "a"); summary == "" {
		t.Fatal("model summary is empty")
	}
}
