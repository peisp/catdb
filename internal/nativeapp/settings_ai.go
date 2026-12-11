package nativeapp

import (
	"context"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/services"
	"catdb/internal/storage"
)

// settingsAI is the settings window's AI section: provider instances, their
// API keys, the default model, and the Agent runtime limits/privacy switches.
// The Agent panel keeps its compact inline setup; this is the full editor.
type settingsAI struct {
	app *App
	sw  *settingsWindow

	providers []llmconfig.ProviderConfig
	labels    *ui.Signal[[]string]
	pick      *ui.Signal[string]
	currentID string
	preferID  string

	name     *ui.Signal[string]
	base     *ui.Signal[string]
	model    *ui.Signal[string]
	key      *ui.Signal[string]
	models   *ui.Signal[[]llm.ModelInfo]
	fetching *ui.Signal[bool]
	typeIdx  *ui.Signal[int]
	hasKey   *ui.Signal[bool]
	status   *ui.Signal[string]
	loaded   *ui.Signal[bool]
	deleteAt *ui.Signal[bool]
	deleting string

	defaultPick  *ui.Signal[string]
	defaultModel *ui.Signal[string]

	privacy          *ui.Signal[bool]
	maxIter          *ui.Signal[string]
	stmtTimeout      *ui.Signal[string]
	txTimeout        *ui.Signal[string]
	resultRows       *ui.Signal[string]
	tokenBudget      *ui.Signal[string]
	compactAuto      *ui.Signal[bool]
	compactThreshold *ui.Signal[string]
	runtime          llmconfig.AgentSettings

	auditEntries *ui.Signal[[]storage.AgentAuditEntry]
	auditHasMore *ui.Signal[bool]
	auditLoading *ui.Signal[bool]
	auditPick    *ui.Signal[string]
	auditConnID  string
	auditPage    int
	auditStatus  *ui.Signal[string]
	clearAt      *ui.Signal[bool]
	retention    *ui.Signal[string]

	pricing   *ui.Signal[[]*pricingRow]
	pricingAt int
}

func newSettingsAI(a *App, sw *settingsWindow) *settingsAI {
	return &settingsAI{
		app:              a,
		sw:               sw,
		labels:           ui.NewSignalFunc[[]string](nil, slices.Equal[[]string]),
		pick:             ui.NewSignal(""),
		name:             ui.NewSignal(""),
		base:             ui.NewSignal(""),
		model:            ui.NewSignal(""),
		key:              ui.NewSignal(""),
		models:           ui.NewSignalFunc[[]llm.ModelInfo](nil, equalModelInfos),
		fetching:         ui.NewSignal(false),
		typeIdx:          ui.NewSignal(0),
		hasKey:           ui.NewSignal(false),
		status:           ui.NewSignal(""),
		loaded:           ui.NewSignal(false),
		deleteAt:         ui.NewSignal(false),
		defaultPick:      ui.NewSignal(""),
		defaultModel:     ui.NewSignal(""),
		privacy:          ui.NewSignal(true),
		maxIter:          ui.NewSignal(""),
		stmtTimeout:      ui.NewSignal(""),
		txTimeout:        ui.NewSignal(""),
		resultRows:       ui.NewSignal(""),
		tokenBudget:      ui.NewSignal(""),
		compactAuto:      ui.NewSignal(true),
		compactThreshold: ui.NewSignal(""),
		retention:        ui.NewSignal(""),
		auditEntries:     ui.NewSignalFunc[[]storage.AgentAuditEntry](nil, sameAuditEntries),
		auditHasMore:     ui.NewSignal(false),
		auditLoading:     ui.NewSignal(false),
		auditPick:        ui.NewSignal(""),
		auditStatus:      ui.NewSignal(""),
		clearAt:          ui.NewSignal(false),
		pricing:          ui.NewSignalFunc[[]*pricingRow](nil, func(a, b []*pricingRow) bool { return len(a) == len(b) }),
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
		if ai.providers[i].ID == ai.currentID {
			return &ai.providers[i]
		}
	}
	return nil
}

// loadAI fetches providers, defaults and runtime settings, then fills the UI.
func (sw *settingsWindow) loadAI() {
	ai := sw.ai
	if ai == nil || sw.app.deps.AgentSettings == nil {
		return
	}
	svc := sw.app.deps.AgentSettings
	go func() {
		ctx := context.Background()
		providers, err := svc.ListProviders(ctx)
		def, _ := svc.GetDefaults(ctx)
		runtime, _ := svc.GetAgentSettings(ctx)
		sw.post(func() {
			if err != nil {
				ai.status.Set(tr("settings.ai.loadFailed", "error", err.Error()))
				return
			}
			ai.runtime = runtime
			ai.fillLimits(runtime)
			ai.retention.Set(strconv.Itoa(runtime.AuditRetentionDays))
			ai.fillPricing(runtime.Pricing)
			ai.setProviders(providers, def)
			ai.loaded.Set(true)
			ai.reloadAuditConns()
			ai.loadAudit(0)
		})
	}()
}

// fillLimits copies the runtime settings into the form signals.
func (ai *settingsAI) fillLimits(v llmconfig.AgentSettings) {
	ai.privacy.Set(v.PrivacySendRowData)
	ai.maxIter.Set(strconv.Itoa(v.MaxIterations))
	ai.stmtTimeout.Set(strconv.Itoa(v.StmtTimeoutSec))
	ai.txTimeout.Set(strconv.Itoa(v.TxIdleTimeoutSec))
	ai.resultRows.Set(strconv.Itoa(v.LLMResultRows))
	ai.tokenBudget.Set(strconv.Itoa(v.SessionTokenBudget))
	ai.compactAuto.Set(v.CompactAuto)
	ai.compactThreshold.Set(strconv.FormatFloat(v.CompactThreshold, 'f', 2, 64))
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
		ai.loadProvider(providers[target])
		ai.defaultPick.Set(labels[target])
	} else {
		ai.currentID = ""
		ai.pick.Set("")
		ai.defaultPick.Set("")
		ai.name.Set("")
		ai.base.Set("")
		ai.model.Set("")
		ai.key.Set("")
		ai.hasKey.Set(false)
	}
	ai.defaultModel.Set(def.Model)
}

// loadProvider fills the form from p (without a service round-trip).
func (ai *settingsAI) loadProvider(p llmconfig.ProviderConfig) {
	ai.currentID = p.ID
	ai.name.Set(p.Name)
	ai.base.Set(p.BaseURL)
	ai.model.Set(p.DefaultModel)
	ai.models.Set(append([]llm.ModelInfo(nil), p.Models...))
	ai.key.Set("")
	if p.Type == llmconfig.TypeOpenAICompat {
		ai.typeIdx.Set(1)
	} else {
		ai.typeIdx.Set(0)
	}
	ai.hasKey.Set(false)
	if ai.sw.app.deps.AgentSettings == nil {
		return
	}
	svc := ai.sw.app.deps.AgentSettings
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
			ai.loadProvider(p)
			return
		}
	}
}

// newProvider clears the form for a new provider.
func (ai *settingsAI) newProvider() {
	ai.currentID = ""
	ai.pick.Set("")
	ai.name.Set("")
	ai.base.Set("")
	ai.model.Set("")
	ai.key.Set("")
	ai.models.Set(nil)
	ai.typeIdx.Set(0)
	ai.hasKey.Set(false)
	ai.status.Set("")
}

func (ai *settingsAI) saveProvider() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	name := strings.TrimSpace(ai.name.Peek())
	model := strings.TrimSpace(ai.model.Peek())
	if name == "" || model == "" {
		ai.status.Set(bridge.Tr("settings.ai.required"))
		return
	}
	typ := llmconfig.TypeAnthropic
	if ai.typeIdx.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	models := append([]llm.ModelInfo(nil), ai.models.Peek()...)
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
		ID: ai.currentID, Name: name, Type: typ,
		BaseURL: strings.TrimSpace(ai.base.Peek()), DefaultModel: model, Models: models,
	}
	key := strings.TrimSpace(ai.key.Peek())
	ai.status.Set(bridge.Tr("common.saving"))
	go func() {
		saved, err := svc.SaveProvider(context.Background(), p)
		if err == nil && key != "" {
			err = svc.SetProviderKey(context.Background(), saved.ID, key)
		}
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(tr("settings.ai.saveFailed", "error", err.Error()))
				return
			}
			ai.key.Set("")
			ai.status.Set(bridge.Tr("agent.providerSaved"))
			ai.preferID = saved.ID
			ai.sw.reloadAI()
		})
	}()
}

func (ai *settingsAI) testProvider() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	if ai.currentID == "" {
		ai.status.Set(bridge.Tr("agent.saveFirst"))
		return
	}
	id, model := ai.currentID, strings.TrimSpace(ai.model.Peek())
	ai.status.Set(bridge.Tr("agent.testing"))
	go func() {
		err := svc.TestProvider(context.Background(), id, model)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(tr("agent.testFailed", "error", err.Error()))
				return
			}
			ai.status.Set(bridge.Tr("agent.testOK"))
		})
	}()
}

func (ai *settingsAI) deleteProvider() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil || ai.currentID == "" {
		return
	}
	id := ai.currentID
	ai.deleteAt.Set(false)
	ai.status.Set(bridge.Tr("common.saving"))
	go func() {
		err := svc.DeleteProvider(context.Background(), id)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(tr("settings.ai.deleteFailed", "error", err.Error()))
				return
			}
			ai.status.Set(bridge.Tr("settings.ai.deleted"))
			ai.sw.reloadAI()
		})
	}()
}

// reloadAI refreshes providers/defaults after a mutation.
func (sw *settingsWindow) reloadAI() {
	if sw.app.deps.AgentSettings == nil {
		return
	}
	svc := sw.app.deps.AgentSettings
	go func() {
		ctx := context.Background()
		providers, _ := svc.ListProviders(ctx)
		def, _ := svc.GetDefaults(ctx)
		sw.post(func() { sw.ai.setProviders(providers, def) })
	}()
}

func (ai *settingsAI) saveDefaults() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	label := ai.defaultPick.Peek()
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
	model := strings.TrimSpace(ai.defaultModel.Peek())
	if model == "" {
		return
	}
	go func() {
		err := svc.SetDefaults(context.Background(), id, model)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(tr("settings.ai.saveFailed", "error", err.Error()))
				return
			}
			ai.status.Set(bridge.Tr("settings.ai.defaultsSaved"))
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

func (ai *settingsAI) saveLimits() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	next := ai.runtime
	next.MaxIterations = intField(ai.maxIter, next.MaxIterations)
	next.StmtTimeoutSec = intField(ai.stmtTimeout, next.StmtTimeoutSec)
	next.TxIdleTimeoutSec = intField(ai.txTimeout, next.TxIdleTimeoutSec)
	next.LLMResultRows = intField(ai.resultRows, next.LLMResultRows)
	next.SessionTokenBudget = intField(ai.tokenBudget, next.SessionTokenBudget)
	next.CompactAuto = ai.compactAuto.Peek()
	if v, err := strconv.ParseFloat(strings.TrimSpace(ai.compactThreshold.Peek()), 64); err == nil {
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		next.CompactThreshold = v
	}
	next.PrivacySendRowData = ai.privacy.Peek()
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(tr("settings.ai.saveFailed", "error", err.Error()))
				return
			}
			ai.runtime = next
			ai.status.Set(bridge.Tr("settings.ai.limitsSaved"))
		})
	}()
}

// section draws the AI cards. It is called from the settings window's view.
func (ai *settingsAI) section() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.ai.providers")).Style(settingsTitle)
		ui.Text(bridge.Tr("settings.ai.providersHint")).Style(settingsHint)

		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Select(ai.pick, func() []string { return ai.labels.Get() }).
				Style(s.Grow(1)).
				OnChange(ai.selectProvider)
			ui.Button(bridge.Tr("settings.ai.new")).Style(s.Height(24), fs(11)).
				OnClick(ai.newProvider)
			ui.Button(bridge.Tr("settings.ai.delete")).Style(s.Height(24), fs(11)).
				Disabled(func() bool { return ai.currentID == "" }).
				OnClick(func() { ai.deleting = ai.name.Peek(); ai.deleteAt.Set(true) })
		})

		aiRow(bridge.Tr("agent.providerType"), func() {
			seg := ui.Segmented(ai.typeIdx, "Anthropic", "OpenAI-compatible")
			seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator), s.Grow(1))
			for i := 0; i < 2; i++ {
				seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
					s.BorderWidth(1), s.BorderColor(colorSeparator)))
			}
		})
		aiRow(bridge.Tr("agent.providerName"), func() {
			ui.TextInput(ai.name).Style(s.Grow(1), s.Height(24), fs(12))
		})
		aiRow(bridge.Tr("agent.providerBase"), func() {
			ui.TextInput(ai.base).Placeholder("https://api.openai.com/v1").
				Style(s.Grow(1), s.Height(24), fs(12))
		})
		aiRow(bridge.Tr("agent.providerModel"), func() {
			ui.TextInput(ai.model).Style(s.Grow(1), s.Height(24), fs(12))
			ui.Show(func() bool { return ai.fetching.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Button(bridge.Tr("settings.ai.fetchModels")).Style(s.Height(24), fs(11)).
				Disabled(func() bool { return ai.fetching.Get() }).
				OnClick(ai.fetchModels)
		})
		ui.Show(func() bool { return len(ai.models.Get()) > 0 }, func() {
			aiRow(bridge.Tr("settings.ai.models"), func() {
				ui.Select(ai.model, func() []string { return modelIDs(ai.models.Get()) }).
					Style(s.Grow(1), s.Height(24), fs(12))
				ui.Text(func() string { return modelSummary(ai.models.Get(), ai.model.Get()) }).
					Style(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true))
			})
		}, func() {})
		aiRow(bridge.Tr("agent.providerKey"), func() {
			ui.TextInput(ai.key).Password(true).Placeholder(bridge.Tr("agent.providerKeyHint")).
				Style(s.Grow(1), s.Height(24), fs(12))
		})
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if ai.hasKey.Get() {
					return bridge.Tr("agent.providerSavedKey")
				}
				return ""
			}).Style(agentKeyHint)
			ui.Box().Style(s.Grow(1))
			ui.Button(bridge.Tr("agent.test")).Style(s.Height(24), fs(11)).OnClick(ai.testProvider)
			ui.PrimaryButton(bridge.Tr("agent.save")).Style(s.Height(24), fs(11)).OnClick(ai.saveProvider)
		})
	})

	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.ai.defaults")).Style(settingsTitle)
		ui.Text(bridge.Tr("settings.ai.defaultsHint")).Style(settingsHint)
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Select(ai.defaultPick, func() []string { return ai.labels.Get() }).
				Style(s.Grow(1)).
				OnChange(func() {
					for _, p := range ai.providers {
						if providerLabel(p) == ai.defaultPick.Peek() && ai.defaultModel.Peek() == "" {
							ai.defaultModel.Set(p.DefaultModel)
						}
					}
				})
			ui.TextInput(ai.defaultModel).Placeholder(bridge.Tr("agent.providerModel")).
				Style(s.Width(180), s.Height(24), fs(12))
			ui.Button(bridge.Tr("common.save")).Style(s.Height(24), fs(11)).OnClick(ai.saveDefaults)
		})
	})

	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.ai.limits")).Style(settingsTitle)
		ui.Text(bridge.Tr("settings.ai.limitsHint")).Style(settingsHint)
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Switch(ai.privacy, bridge.Tr("settings.ai.privacy")).Style(s.Grow(1))
		})
		ui.Text(bridge.Tr("settings.ai.privacyHint")).Style(settingsHint)
		aiRow(bridge.Tr("settings.ai.maxIterations"), func() {
			ui.TextInput(ai.maxIter).Style(s.Width(90), s.Height(24), fs(12))
		})
		aiRow(bridge.Tr("settings.ai.stmtTimeout"), func() {
			ui.TextInput(ai.stmtTimeout).Style(s.Width(90), s.Height(24), fs(12))
		})
		aiRow(bridge.Tr("settings.ai.txTimeout"), func() {
			ui.TextInput(ai.txTimeout).Style(s.Width(90), s.Height(24), fs(12))
		})
		aiRow(bridge.Tr("settings.ai.resultRows"), func() {
			ui.TextInput(ai.resultRows).Style(s.Width(90), s.Height(24), fs(12))
		})
		aiRow(bridge.Tr("settings.ai.tokenBudget"), func() {
			ui.TextInput(ai.tokenBudget).Style(s.Width(90), s.Height(24), fs(12))
		})
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Switch(ai.compactAuto, bridge.Tr("settings.ai.compactAuto")).Style(s.Grow(1))
			ui.TextInput(ai.compactThreshold).Placeholder("0.70").
				Style(s.Width(70), s.Height(24), fs(12))
		})
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return ai.status.Get() }).Style(settingsHint, s.Grow(1))
			ui.Button(bridge.Tr("common.save")).Style(s.Height(24), fs(11)).OnClick(ai.saveLimits)
		})
	})

	ai.pricingSection()
	ai.auditSection()

	ui.DialogFor(ai.deleteAt, func(bool, ui.Element) {
		ui.Column().Style(s.Width(380), gap(10)).Children(func() {
			ui.Text(bridge.Tr("settings.ai.deleteTitle")).Style(fs(15), s.FontWeight(s.Semibold),
				s.TextColor(colorTextPrimary))
			ui.Text(tr("settings.ai.deleteConfirm", "name", ai.deleting)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(func() { ai.deleteAt.Set(false) })
				ui.Button(bridge.Tr("common.delete")).Style(s.TextColor(colorDanger)).OnClick(ai.deleteProvider)
			})
		})
	})
}

// aiRow lays out a label and its control.
func aiRow(label string, build func()) {
	ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(110), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
		ui.Row().Style(s.Grow(1)).Children(build)
	})
}

// equalModelInfos compares model lists for the signal.
func equalModelInfos(a, b []llm.ModelInfo) bool {
	return slices.Equal(a, b)
}

// fetchModels asks the provider's API for its model list using the form's
// draft config and key, then offers those models for the default pick.
func (ai *settingsAI) fetchModels() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil || ai.fetching.Peek() {
		return
	}
	typ := llmconfig.TypeAnthropic
	if ai.typeIdx.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	req := services.FetchModelsRequest{
		ID: ai.currentID, Type: typ,
		BaseURL: strings.TrimSpace(ai.base.Peek()), Key: ai.key.Peek(),
	}
	ai.fetching.Set(true)
	ai.status.Set(bridge.Tr("settings.ai.fetchingModels"))
	go func() {
		models, err := svc.FetchProviderModels(context.Background(), req)
		ai.sw.post(func() {
			ai.fetching.Set(false)
			if err != nil {
				ai.status.Set(tr("settings.ai.fetchModelsFailed", "error", err.Error()))
				return
			}
			ai.models.Set(models)
			if _, ok := modelByID(models, ai.model.Peek()); !ok && len(models) > 0 {
				ai.model.Set(models[0].ID)
			}
			ai.status.Set(tr("settings.ai.modelsFetched", "n", strconv.Itoa(len(models))))
		})
	}()
}

// modelIDs is the model picker's option list.
func modelIDs(models []llm.ModelInfo) []string {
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

// modelSummary describes the chosen model's context and tool support.
func modelSummary(models []llm.ModelInfo, id string) string {
	m, ok := modelByID(models, id)
	if !ok {
		return ""
	}
	parts := make([]string, 0, 2)
	if m.ContextWindow > 0 {
		parts = append(parts, tr("settings.ai.contextWindow", "n", humanTokens(m.ContextWindow)))
	}
	if m.SupportsTools {
		parts = append(parts, bridge.Tr("settings.ai.supportsTools"))
	}
	return strings.Join(parts, " · ")
}
