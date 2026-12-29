package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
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
	tt := ui.NewTester(sw.View, 780, 640)
	if err := tt.Click(locales.SettingsAiProviders()); err != nil {
		t.Fatal(err)
	}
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
		locales.SettingsAiDefaults(), locales.SettingsAiFetchModels()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in settings: %q", want, tt.Texts())
		}
	}
	if sw.Ai.DefaultPick.Peek() != "p2" {
		t.Fatalf("selected provider = %q, want the default p2", sw.Ai.DefaultPick.Peek())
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
		if tt.HasText(locales.AgentProviderSaved()) {
			break
		}
	}
	if len(f.saved) != 1 {
		t.Fatalf("saved = %+v", f.saved)
	}
	if f.saved[0].Name != "Local" || f.saved[0].DefaultModel != "llama3" {
		t.Fatalf("saved provider = %+v", f.saved[0])
	}
	if len(f.keys) != 1 || f.keys[0] != "p3:sk-test" {
		t.Fatalf("keys = %+v", f.keys)
	}

	if tt.HasExactText("sk-test") {
		t.Fatal("credential visible before reveal")
	}
	if err := tt.Click(locales.CommonShowCredential()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for !tt.HasText("sk-test") && time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
	}
	if !tt.HasText("sk-test") {
		t.Fatal("saved API key was not displayed after reload")
	}

	if ai.DefaultPick.Peek() != "p2" || ai.DefaultModel.Peek() != "deepseek-chat" || ai.Name.Peek() != "Local" {
		t.Fatal("editing a new provider replaced the default selection")
	}
	ai.DefaultPick.Set("p1")
	ai.DefaultModel.Set("claude-y")
	ai.SaveDefaults()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText(locales.SettingsAiDefaultsSaved()) {
			break
		}
	}
	if f.defaults.ProviderID != "p1" || f.defaults.Model != "claude-y" {
		t.Fatalf("defaults = %+v", f.defaults)
	}
}

func TestSettingsAISavesLimits(t *testing.T) {
	_, f, sw, tt := settingsAIApp(t)
	if err := tt.Click(locales.SettingsAiLimits()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ai := sw.Ai
	ai.Privacy.Set(false)
	ai.MaxIter.Set("5")
	ai.StmtTimeout.Set("30")
	ai.TxTimeout.Set("120")
	ai.ResultRows.Set("10")
	ai.TokenBudget.Set("1000")
	ai.CompactAuto.Set(false)
	ai.CompactThreshold.Set("0.5")
	tt.Key(ui.Cmd, ui.KeyS)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText(locales.SettingsAiLimitsSaved()) {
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
		if tt.HasText(locales.SettingsAiDeleted()) {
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
	if err := tt.Click(locales.AgentSettingsAuditTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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

	if err := tt.Click(locales.AgentSettingsAuditNext()); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ai.AuditPage.Peek() == 1 && !ai.AuditLoading.Peek() {
			break
		}
	}
	t.Logf("after load: page=%d entries=%d loading=%v queries=%+v", ai.AuditPage.Peek(), len(ai.AuditEntries.Peek()), ai.AuditLoading.Peek(), f.auditQueries)
	if ai.AuditPage.Peek() != 1 || len(ai.AuditEntries.Peek()) != 1 || ai.AuditEntries.Peek()[0].ID != "a2" {
		t.Fatalf("page 2 = %d %+v queries=%+v", ai.AuditPage.Peek(), ai.AuditEntries.Peek(), f.auditQueries)
	}
	if !tt.HasText(locales.AgentSettingsAuditPage("2")) {
		t.Fatalf("page indicator: %v", tt.Texts())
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
	if err := tt.Click(locales.AgentSettingsAuditTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ai := sw.Ai

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !ai.AuditLoading.Peek() {
			break
		}
	}
	before := len(f.auditQueries)
	ai.AuditPick.Set("1")
	ai.PickAuditConn()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !ai.AuditLoading.Peek() && len(f.auditQueries) > before {
			break
		}
	}
	if ai.AuditPick.Peek() != "1" {
		t.Fatalf("audit conn = %q", ai.AuditPick.Peek())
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
	if err := tt.Click(locales.AgentSettingsPricingTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	if err := tt.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText(locales.AgentSettingsPricingSaved()) {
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
		if tt.HasText(locales.AgentProviderSaved()) {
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

func TestSettingsNavigationPreservesDraftAndRejectsInvalidInput(t *testing.T) {
	_, f, sw, tt := settingsAIApp(t)
	ai := sw.Ai
	ai.Name.Set("draft provider")
	tt.Resize(680, 460)
	visit := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	visit(locales.SettingsAiLimits())
	ai.CompactThreshold.Set("NaN")
	ai.SaveLimits()
	tt.Frame()
	if !tt.HasText(locales.SettingsAiInvalidLimits()) {
		t.Fatal("invalid compaction threshold accepted")
	}
	visit(locales.AgentSettingsPricingTitle())
	ai.AddPricingRow()
	row := ai.Pricing.Peek()[0]
	row.Model.Set("m")
	row.Input.Set("-1")
	ai.SavePricing()
	tt.Frame()
	if !tt.HasText(locales.SettingsAiInvalidPrice()) {
		t.Fatal("negative price accepted")
	}
	visit(locales.AgentSettingsAuditTitle())
	ai.Retention.Set("0")
	visit(locales.AgentSettingsAuditClear())
	if !tt.HasText(locales.SettingsAiInvalidDays()) || tt.HasText(locales.AgentSettingsAuditClearConfirmTitle()) {
		t.Fatal("invalid retention reached destructive confirmation")
	}
	visit(locales.SettingsAiProviders())
	if ai.Name.Peek() != "draft provider" || f.runtimeSaved {
		t.Fatal("navigation lost a draft or invalid settings were saved")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("reactive issues: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestSettingsSystemLanguageAndLazyAI(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	prefs := a.Deps.Settings.(*fakeSettings)
	prefs.locale = "zh-CN"
	sw := settings.NewSettingsWindow(a)
	tt := ui.NewTester(sw.View, 680, 460)
	if err := tt.Click(locales.SettingsEnglish()); err != nil {
		t.Fatal(err)
	}
	if prefs.locale != "en-US" {
		t.Fatal("language selection not saved")
	}
	if err := tt.Click(locales.SettingsLanguageSystem()); err != nil {
		t.Fatal(err)
	}
	if prefs.locale != "" || sw.Ai.Loaded.Peek() {
		t.Fatalf("locale=%q, AI loaded=%v", prefs.locale, sw.Ai.Loaded.Peek())
	}
}

func TestSettingsAppearanceAndSidebar(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	prefs := a.Deps.Settings.(*fakeSettings)
	sw := settings.NewSettingsWindow(a)
	tt := ui.NewTester(sw.View, 680, 460)
	if tt.HasText(locales.SettingsTitle()) {
		t.Fatal("window title repeated in sidebar")
	}
	if err := tt.Click(locales.SettingsThemeLight()); err != nil {
		t.Fatal(err)
	}
	if prefs.theme != bridge.ThemeLight {
		t.Fatalf("theme=%q after click", prefs.theme)
	}
	tt.Key(0, ui.KeyRight)
	if prefs.theme != bridge.ThemeDark || !tt.Checked(locales.SettingsThemeDark()) {
		t.Fatalf("theme=%q after arrow", prefs.theme)
	}
	if err := tt.Click(locales.SettingsTabAbout()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.SettingsTabGeneral()); err != nil {
		t.Fatal(err)
	}
	if !tt.Checked(locales.SettingsThemeDark()) {
		t.Fatal("theme selection lost during navigation")
	}
}
