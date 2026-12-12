package settings

import (
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

// settingsAI is the settings window's AI section: provider instances, their
// API keys, the default model, and the Agent runtime limits/privacy switches.
// The Agent panel keeps its compact inline setup; this is the full editor.
type settingsAI struct {
	app *core.App
	sw  *SettingsWindow

	providers []llmconfig.ProviderConfig
	labels    *ui.Signal[[]string]
	pick      *ui.Signal[string]
	CurrentID string
	preferID  string

	Name     *ui.Signal[string]
	Base     *ui.Signal[string]
	Model    *ui.Signal[string]
	Key      *ui.Signal[string]
	Models   *ui.Signal[[]llm.ModelInfo]
	fetching *ui.Signal[bool]
	typeIdx  *ui.Signal[int]
	hasKey   *ui.Signal[bool]
	status   *ui.Signal[string]
	Loaded   *ui.Signal[bool]
	deleteAt *ui.Signal[bool]
	Deleting string

	DefaultPick  *ui.Signal[string]
	DefaultModel *ui.Signal[string]

	Privacy          *ui.Signal[bool]
	MaxIter          *ui.Signal[string]
	StmtTimeout      *ui.Signal[string]
	TxTimeout        *ui.Signal[string]
	ResultRows       *ui.Signal[string]
	TokenBudget      *ui.Signal[string]
	CompactAuto      *ui.Signal[bool]
	CompactThreshold *ui.Signal[string]
	Runtime          llmconfig.AgentSettings

	AuditEntries *ui.Signal[[]storage.AgentAuditEntry]
	AuditHasMore *ui.Signal[bool]
	AuditLoading *ui.Signal[bool]
	AuditPick    *ui.Signal[string]
	AuditConnID  string
	AuditPage    int
	auditStatus  *ui.Signal[string]
	clearAt      *ui.Signal[bool]
	Retention    *ui.Signal[string]

	Pricing   *ui.Signal[[]*pricingRow]
	pricingAt int
}

func newSettingsAI(a *core.App, sw *SettingsWindow) *settingsAI {
	return &settingsAI{
		app:              a,
		sw:               sw,
		labels:           ui.NewSignalFunc[[]string](nil, slices.Equal[[]string]),
		pick:             ui.NewSignal(""),
		Name:             ui.NewSignal(""),
		Base:             ui.NewSignal(""),
		Model:            ui.NewSignal(""),
		Key:              ui.NewSignal(""),
		Models:           ui.NewSignalFunc[[]llm.ModelInfo](nil, equalModelInfos),
		fetching:         ui.NewSignal(false),
		typeIdx:          ui.NewSignal(0),
		hasKey:           ui.NewSignal(false),
		status:           ui.NewSignal(""),
		Loaded:           ui.NewSignal(false),
		deleteAt:         ui.NewSignal(false),
		DefaultPick:      ui.NewSignal(""),
		DefaultModel:     ui.NewSignal(""),
		Privacy:          ui.NewSignal(true),
		MaxIter:          ui.NewSignal(""),
		StmtTimeout:      ui.NewSignal(""),
		TxTimeout:        ui.NewSignal(""),
		ResultRows:       ui.NewSignal(""),
		TokenBudget:      ui.NewSignal(""),
		CompactAuto:      ui.NewSignal(true),
		CompactThreshold: ui.NewSignal(""),
		Retention:        ui.NewSignal(""),
		AuditEntries:     ui.NewSignalFunc[[]storage.AgentAuditEntry](nil, sameAuditEntries),
		AuditHasMore:     ui.NewSignal(false),
		AuditLoading:     ui.NewSignal(false),
		AuditPick:        ui.NewSignal(""),
		auditStatus:      ui.NewSignal(""),
		clearAt:          ui.NewSignal(false),
		Pricing:          ui.NewSignalFunc[[]*pricingRow](nil, func(a, b []*pricingRow) bool { return len(a) == len(b) }),
	}
}

// providerLabel is the select's display text; the type keeps two providers
// with the same name apart.
func providerLabel(p llmconfig.ProviderConfig) string {
	kind := "Anthropic"
	if p.Type == llmconfig.TypeOpenAICompat {
		kind = "OpenAI"
	}
	return p.Name + " · " + kind
}

func (ai *settingsAI) current() *llmconfig.ProviderConfig {
	for i := range ai.providers {
		if ai.providers[i].ID == ai.CurrentID {
			return &ai.providers[i]
		}
	}
	return nil
}

// LoadAI fetches providers, defaults and runtime settings, then fills the UI.
func (sw *SettingsWindow) LoadAI() {
	ai := sw.Ai
	if ai == nil || sw.app.Deps.AgentSettings == nil {
		return
	}
	svc := sw.app.Deps.AgentSettings
	go func() {
		ctx := context.Background()
		providers, err := svc.ListProviders(ctx)
		def, _ := svc.GetDefaults(ctx)
		runtime, _ := svc.GetAgentSettings(ctx)
		sw.post(func() {
			if err != nil {
				ai.status.Set(locales.SettingsAiLoadFailed(err.Error()))
				return
			}
			ai.Runtime = runtime
			ai.fillLimits(runtime)
			ai.Retention.Set(strconv.Itoa(runtime.AuditRetentionDays))
			ai.fillPricing(runtime.Pricing)
			ai.setProviders(providers, def)
			ai.Loaded.Set(true)
			ai.reloadAuditConns()
			ai.LoadAudit(0)
		})
	}()
}

// fillLimits copies the runtime settings into the form signals.
func (ai *settingsAI) fillLimits(v llmconfig.AgentSettings) {
	ai.Privacy.Set(v.PrivacySendRowData)
	ai.MaxIter.Set(strconv.Itoa(v.MaxIterations))
	ai.StmtTimeout.Set(strconv.Itoa(v.StmtTimeoutSec))
	ai.TxTimeout.Set(strconv.Itoa(v.TxIdleTimeoutSec))
	ai.ResultRows.Set(strconv.Itoa(v.LLMResultRows))
	ai.TokenBudget.Set(strconv.Itoa(v.SessionTokenBudget))
	ai.CompactAuto.Set(v.CompactAuto)
	ai.CompactThreshold.Set(strconv.FormatFloat(v.CompactThreshold, 'f', 2, 64))
}

// setProviders refreshes the list and selects the default (or the first)
// provider.
func (ai *settingsAI) setProviders(providers []llmconfig.ProviderConfig, def services.AgentDefaults) {
	labels := make([]string, len(providers))
	for i, p := range providers {
		labels[i] = providerLabel(p)
	}
	ai.providers = providers
	ai.labels.Set(labels)

	target := -1
	prefer := ai.preferID
	ai.preferID = ""
	for i, p := range providers {
		if (prefer != "" && p.ID == prefer) || (prefer == "" && p.ID == def.ProviderID) {
			target = i
		}
	}
	if target < 0 && len(providers) > 0 {
		target = 0
	}
	if target >= 0 {
		ai.pick.Set(labels[target])
		ai.LoadProvider(providers[target])
		ai.DefaultPick.Set(labels[target])
	} else {
		ai.CurrentID = ""
		ai.pick.Set("")
		ai.DefaultPick.Set("")
		ai.Name.Set("")
		ai.Base.Set("")
		ai.Model.Set("")
		ai.Key.Set("")
		ai.hasKey.Set(false)
	}
	ai.DefaultModel.Set(def.Model)
}

// LoadProvider fills the form from p (without a service round-trip).
func (ai *settingsAI) LoadProvider(p llmconfig.ProviderConfig) {
	ai.CurrentID = p.ID
	ai.Name.Set(p.Name)
	ai.Base.Set(p.BaseURL)
	ai.Model.Set(p.DefaultModel)
	ai.Models.Set(append([]llm.ModelInfo(nil), p.Models...))
	ai.Key.Set("")
	if p.Type == llmconfig.TypeOpenAICompat {
		ai.typeIdx.Set(1)
	} else {
		ai.typeIdx.Set(0)
	}
	ai.hasKey.Set(false)
	if ai.sw.app.Deps.AgentSettings == nil {
		return
	}
	svc := ai.sw.app.Deps.AgentSettings
	go func() {
		ok, _ := svc.HasProviderKey(context.Background(), p.ID)
		ai.sw.post(func() { ai.hasKey.Set(ok) })
	}()
}

// selectProvider resolves the label the user picked and loads its form.
func (ai *settingsAI) selectProvider() {
	label := ai.pick.Peek()
	for _, p := range ai.providers {
		if providerLabel(p) == label {
			ai.LoadProvider(p)
			return
		}
	}
}

// NewProvider clears the form for a new provider.
func (ai *settingsAI) NewProvider() {
	ai.CurrentID = ""
	ai.pick.Set("")
	ai.Name.Set("")
	ai.Base.Set("")
	ai.Model.Set("")
	ai.Key.Set("")
	ai.Models.Set(nil)
	ai.typeIdx.Set(0)
	ai.hasKey.Set(false)
	ai.status.Set("")
}

func (ai *settingsAI) SaveProvider() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	name := strings.TrimSpace(ai.Name.Peek())
	model := strings.TrimSpace(ai.Model.Peek())
	if name == "" || model == "" {
		ai.status.Set(locales.SettingsAiRequired())
		return
	}
	typ := llmconfig.TypeAnthropic
	if ai.typeIdx.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	models := append([]llm.ModelInfo(nil), ai.Models.Peek()...)
	found := false
	for _, m := range models {
		if m.ID == model {
			found = true
		}
	}
	if !found {
		models = append(models, llm.ModelInfo{ID: model})
	}
	p := llmconfig.ProviderConfig{
		ID: ai.CurrentID, Name: name, Type: typ,
		BaseURL: strings.TrimSpace(ai.Base.Peek()), DefaultModel: model, Models: models,
	}
	key := strings.TrimSpace(ai.Key.Peek())
	ai.status.Set(locales.CommonSaving())
	go func() {
		saved, err := svc.SaveProvider(context.Background(), p)
		if err == nil && key != "" {
			err = svc.SetProviderKey(context.Background(), saved.ID, key)
		}
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.Key.Set("")
			ai.status.Set(locales.AgentProviderSaved())
			ai.preferID = saved.ID
			ai.sw.reloadAI()
		})
	}()
}

func (ai *settingsAI) testProvider() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	if ai.CurrentID == "" {
		ai.status.Set(locales.AgentSaveFirst())
		return
	}
	id, model := ai.CurrentID, strings.TrimSpace(ai.Model.Peek())
	ai.status.Set(locales.AgentTesting())
	go func() {
		err := svc.TestProvider(context.Background(), id, model)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(locales.AgentTestFailed(err.Error()))
				return
			}
			ai.status.Set(locales.AgentTestOK())
		})
	}()
}

func (ai *settingsAI) DeleteProvider() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || ai.CurrentID == "" {
		return
	}
	id := ai.CurrentID
	ai.deleteAt.Set(false)
	ai.status.Set(locales.CommonSaving())
	go func() {
		err := svc.DeleteProvider(context.Background(), id)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(locales.SettingsAiDeleteFailed(err.Error()))
				return
			}
			ai.status.Set(locales.SettingsAiDeleted())
			ai.sw.reloadAI()
		})
	}()
}

// reloadAI refreshes providers/defaults after a mutation.
func (sw *SettingsWindow) reloadAI() {
	if sw.app.Deps.AgentSettings == nil {
		return
	}
	svc := sw.app.Deps.AgentSettings
	go func() {
		ctx := context.Background()
		providers, _ := svc.ListProviders(ctx)
		def, _ := svc.GetDefaults(ctx)
		sw.post(func() { sw.Ai.setProviders(providers, def) })
	}()
}

func (ai *settingsAI) SaveDefaults() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	label := ai.DefaultPick.Peek()
	id := ""
	for _, p := range ai.providers {
		if providerLabel(p) == label {
			id = p.ID
			break
		}
	}
	if id == "" {
		return
	}
	model := strings.TrimSpace(ai.DefaultModel.Peek())
	if model == "" {
		return
	}
	go func() {
		err := svc.SetDefaults(context.Background(), id, model)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.status.Set(locales.SettingsAiDefaultsSaved())
		})
	}()
}

// intField parses a form number, keeping the fallback when the text is not a
// positive integer.
func intField(sig *ui.Signal[string], fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(sig.Peek()))
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func (ai *settingsAI) SaveLimits() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	next := ai.Runtime
	next.MaxIterations = intField(ai.MaxIter, next.MaxIterations)
	next.StmtTimeoutSec = intField(ai.StmtTimeout, next.StmtTimeoutSec)
	next.TxIdleTimeoutSec = intField(ai.TxTimeout, next.TxIdleTimeoutSec)
	next.LLMResultRows = intField(ai.ResultRows, next.LLMResultRows)
	next.SessionTokenBudget = intField(ai.TokenBudget, next.SessionTokenBudget)
	next.CompactAuto = ai.CompactAuto.Peek()
	if v, err := strconv.ParseFloat(strings.TrimSpace(ai.CompactThreshold.Peek()), 64); err == nil {
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		next.CompactThreshold = v
	}
	next.PrivacySendRowData = ai.Privacy.Peek()
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.Runtime = next
			ai.status.Set(locales.SettingsAiLimitsSaved())
		})
	}()
}

// Section draws the AI cards. It is called from the settings window's view.
func (ai *settingsAI) Section() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsAiProviders()).Style(SettingsTitle)
		ui.Text(locales.SettingsAiProvidersHint()).Style(settingsHint)

		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Select(ai.pick, func() []string { return ai.labels.Get() }).
				Style(s.Grow(1)).
				OnChange(ai.selectProvider)
			ui.Button(locales.SettingsAiNew()).Style(s.Height(24), widgets.Fs(11)).
				OnClick(ai.NewProvider)
			ui.Button(locales.SettingsAiDelete()).Style(s.Height(24), widgets.Fs(11)).
				Disabled(func() bool { return ai.CurrentID == "" }).
				OnClick(func() { ai.Deleting = ai.Name.Peek(); ai.deleteAt.Set(true) })
		})

		aiRow(locales.AgentProviderType(), func() {
			ui.Tabs(ai.typeIdx, "Anthropic", "OpenAI-compatible").Style(widgets.TabRow)
		})
		aiRow(locales.AgentProviderName(), func() {
			ui.TextInput(ai.Name).Style(s.Grow(1), s.Height(24), widgets.Fs(12))
		})
		aiRow(locales.AgentProviderBase(), func() {
			ui.TextInput(ai.Base).Placeholder("https://api.openai.com/v1").
				Style(s.Grow(1), s.Height(24), widgets.Fs(12))
		})
		aiRow(locales.AgentProviderModel(), func() {
			ui.TextInput(ai.Model).Style(s.Grow(1), s.Height(24), widgets.Fs(12))
			ui.Show(func() bool { return ai.fetching.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Button(locales.SettingsAiFetchModels()).Style(s.Height(24), widgets.Fs(11)).
				Disabled(func() bool { return ai.fetching.Get() }).
				OnClick(ai.FetchModels)
		})
		ui.Show(func() bool { return len(ai.Models.Get()) > 0 }, func() {
			aiRow(locales.SettingsAiModels(), func() {
				ui.Select(ai.Model, func() []string { return ModelIDs(ai.Models.Get()) }).
					Style(s.Grow(1), s.Height(24), widgets.Fs(12))
				ui.Text(func() string { return ModelSummary(ai.Models.Get(), ai.Model.Get()) }).
					Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
			})
		}, func() {})
		aiRow(locales.AgentProviderKey(), func() {
			ui.TextInput(ai.Key).Password(true).Placeholder(locales.AgentProviderKeyHint()).
				Style(s.Grow(1), s.Height(24), widgets.Fs(12))
		})
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if ai.hasKey.Get() {
					return locales.AgentProviderSavedKey()
				}
				return ""
			}).Style(agent.AgentKeyHint)
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.AgentTest()).Style(s.Height(24), widgets.Fs(11)).OnClick(ai.testProvider)
			ui.PrimaryButton(locales.AgentSave()).Style(s.Height(24), widgets.Fs(11)).OnClick(ai.SaveProvider)
		})
	})

	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsAiDefaults()).Style(SettingsTitle)
		ui.Text(locales.SettingsAiDefaultsHint()).Style(settingsHint)
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Select(ai.DefaultPick, func() []string { return ai.labels.Get() }).
				Style(s.Grow(1)).
				OnChange(func() {
					for _, p := range ai.providers {
						if providerLabel(p) == ai.DefaultPick.Peek() && ai.DefaultModel.Peek() == "" {
							ai.DefaultModel.Set(p.DefaultModel)
						}
					}
				})
			ui.TextInput(ai.DefaultModel).Placeholder(locales.AgentProviderModel()).
				Style(s.Width(180), s.Height(24), widgets.Fs(12))
			ui.Button(locales.CommonSave()).Style(s.Height(24), widgets.Fs(11)).OnClick(ai.SaveDefaults)
		})
	})

	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsAiLimits()).Style(SettingsTitle)
		ui.Text(locales.SettingsAiLimitsHint()).Style(settingsHint)
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Switch(ai.Privacy, locales.SettingsAiPrivacy()).Style(s.Grow(1))
		})
		ui.Text(locales.SettingsAiPrivacyHint()).Style(settingsHint)
		aiRow(locales.SettingsAiMaxIterations(), func() {
			ui.TextInput(ai.MaxIter).Style(s.Width(90), s.Height(24), widgets.Fs(12))
		})
		aiRow(locales.SettingsAiStmtTimeout(), func() {
			ui.TextInput(ai.StmtTimeout).Style(s.Width(90), s.Height(24), widgets.Fs(12))
		})
		aiRow(locales.SettingsAiTxTimeout(), func() {
			ui.TextInput(ai.TxTimeout).Style(s.Width(90), s.Height(24), widgets.Fs(12))
		})
		aiRow(locales.SettingsAiResultRows(), func() {
			ui.TextInput(ai.ResultRows).Style(s.Width(90), s.Height(24), widgets.Fs(12))
		})
		aiRow(locales.SettingsAiTokenBudget(), func() {
			ui.TextInput(ai.TokenBudget).Style(s.Width(90), s.Height(24), widgets.Fs(12))
		})
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Switch(ai.CompactAuto, locales.SettingsAiCompactAuto()).Style(s.Grow(1))
			ui.TextInput(ai.CompactThreshold).Placeholder("0.70").
				Style(s.Width(70), s.Height(24), widgets.Fs(12))
		})
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return ai.status.Get() }).Style(settingsHint, s.Grow(1))
			ui.Button(locales.CommonSave()).Style(s.Height(24), widgets.Fs(11)).OnClick(ai.SaveLimits)
		})
	})

	ai.pricingSection()
	ai.auditSection()

	ui.DialogFor(ai.deleteAt, func(bool, ui.Element) {
		ui.Column().Style(s.Width(380), widgets.Gap(10)).Children(func() {
			ui.Text(locales.SettingsAiDeleteTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold),
				s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.SettingsAiDeleteConfirm(ai.Deleting)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { ai.deleteAt.Set(false) })
				ui.Button(locales.CommonDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(ai.DeleteProvider)
			})
		})
	})
}

// aiRow lays out a label and its control.
func aiRow(label string, build func()) {
	ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(110), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
		ui.Row().Style(s.Grow(1)).Children(build)
	})
}

// equalModelInfos compares model lists for the signal.
func equalModelInfos(a, b []llm.ModelInfo) bool {
	return slices.Equal(a, b)
}

// FetchModels asks the provider's API for its model list using the form's
// draft config and key, then offers those models for the default pick.
func (ai *settingsAI) FetchModels() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || ai.fetching.Peek() {
		return
	}
	typ := llmconfig.TypeAnthropic
	if ai.typeIdx.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	req := services.FetchModelsRequest{
		ID: ai.CurrentID, Type: typ,
		BaseURL: strings.TrimSpace(ai.Base.Peek()), Key: ai.Key.Peek(),
	}
	ai.fetching.Set(true)
	ai.status.Set(locales.SettingsAiFetchingModels())
	go func() {
		models, err := svc.FetchProviderModels(context.Background(), req)
		ai.sw.post(func() {
			ai.fetching.Set(false)
			if err != nil {
				ai.status.Set(locales.SettingsAiFetchModelsFailed(err.Error()))
				return
			}
			ai.Models.Set(models)
			if _, ok := modelByID(models, ai.Model.Peek()); !ok && len(models) > 0 {
				ai.Model.Set(models[0].ID)
			}
			ai.status.Set(locales.SettingsAiModelsFetched(strconv.Itoa(len(models))))
		})
	}()
}

// ModelIDs is the model picker's option list.
func ModelIDs(models []llm.ModelInfo) []string {
	out := make([]string, 0, len(models))
	for _, m := range models {
		out = append(out, m.ID)
	}
	return out
}

// modelByID finds a model's metadata.
func modelByID(models []llm.ModelInfo, id string) (llm.ModelInfo, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return llm.ModelInfo{}, false
}

// ModelSummary describes the chosen model's context and tool support.
func ModelSummary(models []llm.ModelInfo, id string) string {
	m, ok := modelByID(models, id)
	if !ok {
		return ""
	}
	parts := make([]string, 0, 2)
	if m.ContextWindow > 0 {
		parts = append(parts, locales.SettingsAiContextWindow(agent.HumanTokens(m.ContextWindow)))
	}
	if m.SupportsTools {
		parts = append(parts, locales.SettingsAiSupportsTools())
	}
	return strings.Join(parts, " · ")
}
