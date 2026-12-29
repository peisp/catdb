package settings

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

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
type settingsAI struct {
	app *core.App
	sw  *SettingsWindow

	providers     *ui.Signal[[]llmconfig.ProviderConfig]
	ids           *ui.Signal[[]string]
	pick          *ui.Signal[string]
	revision      int
	cancelFetch   context.CancelFunc
	saving        *ui.Signal[bool]
	savingRuntime *ui.Signal[bool]
	runtimeStatus *ui.Signal[string]
	priceStatus   *ui.Signal[string]
	loading       bool
	preferID      string

	Name       *ui.Signal[string]
	Base       *ui.Signal[string]
	Model      *ui.Signal[string]
	Key        *ui.Signal[string]
	Models     *ui.Signal[[]llm.ModelInfo]
	fetching   *ui.Signal[bool]
	typeIdx    *ui.Signal[int]
	savedKey   *ui.Signal[string]
	loadingKey *ui.Signal[bool]
	showKey    *ui.Signal[bool]
	status     *ui.Signal[string]
	Loaded     *ui.Signal[bool]
	deleteAt   *ui.Signal[bool]
	Deleting   string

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

	AuditPage    *ui.Signal[int]
	auditRequest int
	cancelAudit  context.CancelFunc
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
		providers:        ui.NewSignalFunc[[]llmconfig.ProviderConfig](nil, nil),
		ids:              ui.NewSignalFunc[[]string](nil, slices.Equal[[]string]),
		pick:             ui.NewSignal(""),
		Name:             ui.NewSignal(""),
		Base:             ui.NewSignal(""),
		Model:            ui.NewSignal(""),
		Key:              ui.NewSignal(""),
		Models:           ui.NewSignalFunc[[]llm.ModelInfo](nil, equalModelInfos),
		fetching:         ui.NewSignal(false),
		typeIdx:          ui.NewSignal(0),
		loadingKey:       ui.NewSignal(false),
		showKey:          ui.NewSignal(false),
		savedKey:         ui.NewSignal(""),
		status:           ui.NewSignal(""),
		saving:           ui.NewSignal(false),
		savingRuntime:    ui.NewSignal(false),
		runtimeStatus:    ui.NewSignal(""),
		priceStatus:      ui.NewSignal(""),
		AuditPage:        ui.NewSignal(0),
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
		Pricing:          ui.NewSignalFunc[[]*pricingRow](nil, slices.Equal[[]*pricingRow]),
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

func (ai *settingsAI) provider(id string) *llmconfig.ProviderConfig {
	providers := ai.providers.Get()
	for i := range providers {
		if providers[i].ID == id {
			return &providers[i]
		}
	}
	return nil
}

// LoadAI fetches providers, defaults and runtime settings, then fills the UI.
func (sw *SettingsWindow) LoadAI() {
	ai := sw.Ai
	if ai == nil || sw.app.Deps.AgentSettings == nil || ai.loading || ai.Loaded.Peek() {
		return
	}
	ai.loading = true
	svc := sw.app.Deps.AgentSettings
	go func() {
		ctx := context.Background()
		providers, err := svc.ListProviders(ctx)
		var def services.AgentDefaults
		var runtime llmconfig.AgentSettings
		if err == nil {
			def, err = svc.GetDefaults(ctx)
		}
		if err == nil {
			runtime, err = svc.GetAgentSettings(ctx)
		}
		sw.post(func() {
			ai.loading = false
			if err != nil {
				ai.status.Set(locales.SettingsAiLoadFailed(err.Error()))
				return
			}
			ai.Runtime = runtime
			ai.fillLimits(runtime)
			ai.Retention.Set(strconv.Itoa(runtime.AuditRetentionDays))
			ai.fillPricing(runtime.Pricing)
			ai.setProviders(providers, def)
			ai.status.Set("")
			ai.Loaded.Set(true)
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
	ai.CompactThreshold.Set(strconv.FormatFloat(v.CompactThreshold, 'f', -1, 64))
}

// The editor and the default model are independent, even for identically named providers.
func (ai *settingsAI) setProviders(providers []llmconfig.ProviderConfig, def services.AgentDefaults) {
	ai.providers.Set(providers)
	ids := make([]string, len(providers))
	for i, p := range providers {
		ids[i] = p.ID
	}
	ai.ids.Set(ids)
	if len(ids) == 0 {
		ai.NewProvider()
		ai.DefaultPick.Set("")
		ai.DefaultModel.Set("")
		return
	}
	if ai.provider(def.ProviderID) == nil {
		def.ProviderID, def.Model = providers[0].ID, providers[0].DefaultModel
	}
	if def.Model == "" {
		def.Model = ai.provider(def.ProviderID).DefaultModel
	}
	ai.DefaultPick.Set(def.ProviderID)
	ai.DefaultModel.Set(def.Model)
	target := ai.provider(ai.preferID)
	ai.preferID = ""
	if target == nil {
		target = ai.provider(def.ProviderID)
	}
	ai.LoadProvider(*target)
}

func (ai *settingsAI) providerName(id string) string {
	if p := ai.provider(id); p != nil {
		return providerLabel(*p)
	}
	return ""
}

func (ai *settingsAI) resetRequests() {
	ai.revision++
	ai.loadingKey.Set(false)
	if ai.cancelFetch != nil {
		ai.cancelFetch()
		ai.cancelFetch = nil
	}
	ai.fetching.Set(false)
}

// LoadProvider fills the form and reads the selected provider’s key from the keyring.
func (ai *settingsAI) LoadProvider(p llmconfig.ProviderConfig) {
	ai.resetRequests()
	ai.pick.Set(p.ID)
	ai.Name.Set(p.Name)
	ai.Base.Set(p.BaseURL)
	ai.Model.Set(p.DefaultModel)
	ai.Models.Set(append([]llm.ModelInfo(nil), p.Models...))
	ai.showKey.Set(false)
	ai.Key.Set("")
	if p.Type == llmconfig.TypeOpenAICompat {
		ai.typeIdx.Set(1)
	} else {
		ai.typeIdx.Set(0)
	}
	ai.savedKey.Set("")
	if ai.sw.app.Deps.AgentSettings == nil {
		return
	}
	svc := ai.sw.app.Deps.AgentSettings
	revision := ai.revision
	ai.loadingKey.Set(true)
	go func() {
		key, err := svc.GetProviderKey(context.Background(), p.ID)
		ai.sw.post(func() {
			if revision != ai.revision {
				return
			}
			ai.loadingKey.Set(false)
			if err != nil {
				ai.status.Set(locales.SettingsAiLoadFailed(err.Error()))
				return
			}
			ai.savedKey.Set(key)
			ai.Key.Set(key)
		})
	}()
}

// NewProvider clears the form for a new provider.
func (ai *settingsAI) NewProvider() {
	ai.resetRequests()
	ai.pick.Set("")
	ai.Name.Set("")
	ai.Base.Set("")
	ai.Model.Set("")
	ai.showKey.Set(false)
	ai.Key.Set("")
	ai.Models.Set(nil)
	ai.typeIdx.Set(0)
	ai.savedKey.Set("")
	ai.status.Set("")
}

func (ai *settingsAI) SaveProvider() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || ai.saving.Peek() {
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
		ID: ai.pick.Peek(), Name: name, Type: typ,
		BaseURL: strings.TrimSpace(ai.Base.Peek()), DefaultModel: model, Models: models,
	}
	key := strings.TrimSpace(ai.Key.Peek())
	keyChanged := key != "" && ai.Key.Peek() != ai.savedKey.Peek()
	ai.resetRequests()
	ai.saving.Set(true)
	ai.status.Set(locales.CommonSaving())
	go func() {
		saved, err := svc.SaveProvider(context.Background(), p)
		if err == nil && keyChanged {
			err = svc.SetProviderKey(context.Background(), saved.ID, key)
		}
		ai.sw.post(func() {
			if err != nil {
				ai.saving.Set(false)
				if saved.ID != "" {
					ai.pick.Set(saved.ID)
				}
				ai.status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.preferID = saved.ID
			ai.sw.reloadAI(locales.AgentProviderSaved())
		})
	}()
}

func (ai *settingsAI) testProvider() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	if ai.pick.Peek() == "" {
		ai.status.Set(locales.AgentSaveFirst())
		return
	}
	id, model := ai.pick.Peek(), strings.TrimSpace(ai.Model.Peek())
	revision := ai.revision
	ai.status.Set(locales.AgentTesting())
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := svc.TestProvider(ctx, id, model)
		ai.sw.post(func() {
			if revision != ai.revision {
				return
			}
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
	if svc == nil || ai.pick.Peek() == "" {
		return
	}
	id := ai.pick.Peek()
	ai.deleteAt.Set(false)
	ai.resetRequests()
	ai.saving.Set(true)
	ai.status.Set(locales.CommonSaving())
	go func() {
		err := svc.DeleteProvider(context.Background(), id)
		ai.sw.post(func() {
			if err != nil {
				ai.saving.Set(false)
				ai.status.Set(locales.SettingsAiDeleteFailed(err.Error()))
				return
			}
			ai.sw.reloadAI(locales.SettingsAiDeleted())
		})
	}()
}

// reloadAI refreshes providers/defaults after a mutation.
func (sw *SettingsWindow) reloadAI(status string) {
	if sw.app.Deps.AgentSettings == nil {
		return
	}
	svc := sw.app.Deps.AgentSettings
	go func() {
		ctx := context.Background()
		providers, err := svc.ListProviders(ctx)
		var def services.AgentDefaults
		if err == nil {
			def, err = svc.GetDefaults(ctx)
		}
		sw.post(func() {
			ai := sw.Ai
			ai.saving.Set(false)
			if err != nil {
				ai.status.Set(locales.SettingsAiLoadFailed(err.Error()))
				return
			}

			ai.setProviders(providers, def)
			ai.status.Set(status)
		})
	}()
}

func (ai *settingsAI) SaveDefaults() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || ai.saving.Peek() {
		return
	}
	id := ai.DefaultPick.Peek()
	model := strings.TrimSpace(ai.DefaultModel.Peek())
	if ai.provider(id) == nil || model == "" {
		ai.status.Set(locales.SettingsAiRequired())
		return
	}
	ai.saving.Set(true)
	ai.status.Set(locales.CommonSaving())
	go func() {
		err := svc.SetDefaults(context.Background(), id, model)
		ai.sw.post(func() {
			ai.saving.Set(false)
			if err != nil {
				ai.status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.status.Set(locales.SettingsAiDefaultsSaved())
		})
	}()
}

func (ai *settingsAI) SaveLimits() {
	next := ai.Runtime
	for _, field := range []struct {
		sig *ui.Signal[string]
		dst *int
		min int
	}{
		{ai.MaxIter, &next.MaxIterations, 1}, {ai.StmtTimeout, &next.StmtTimeoutSec, 1},
		{ai.TxTimeout, &next.TxIdleTimeoutSec, 1}, {ai.ResultRows, &next.LLMResultRows, 1},
		{ai.TokenBudget, &next.SessionTokenBudget, 0},
	} {
		n, err := strconv.Atoi(strings.TrimSpace(field.sig.Peek()))
		if err != nil || n < field.min {
			ai.runtimeStatus.Set(locales.SettingsAiInvalidLimits())
			return
		}
		*field.dst = n
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(ai.CompactThreshold.Peek()), 64)
	if err != nil || math.IsNaN(v) || v <= 0 || v >= 1 {
		ai.runtimeStatus.Set(locales.SettingsAiInvalidLimits())
		return
	}
	next.CompactThreshold = v
	next.CompactAuto = ai.CompactAuto.Peek()
	next.PrivacySendRowData = ai.Privacy.Peek()
	ai.saveRuntime(next, ai.runtimeStatus, locales.SettingsAiLimitsSaved())
}

// All three pages persist one settings record. Serialize writes so a second
// page cannot overwrite changes that are still in flight.
func (ai *settingsAI) saveRuntime(next llmconfig.AgentSettings, status *ui.Signal[string], success string) {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || ai.savingRuntime.Peek() || !ai.Loaded.Peek() {
		return
	}
	ai.savingRuntime.Set(true)
	status.Set(locales.CommonSaving())
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			ai.savingRuntime.Set(false)
			if err != nil {
				status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.Runtime = next
			if status == ai.auditStatus {
				ai.LoadAudit(0)
			}
			status.Set(success)
		})
	}()
}

func (ai *settingsAI) section(page string) {
	ai.sw.LoadAI()
	ui.Show(ai.Loaded.Get, func() {
		switch page {
		case "providers":
			ai.providersSection()
		case "limits":
			ai.limitsSection()
		case "pricing":
			ai.pricingSection()
		case "audit":
			ai.sw.ctx.Post(func() {
				if ai.sw.section.Peek() == "audit" {
					ai.LoadAudit(ai.AuditPage.Peek())
				}
			})
			ai.auditSection()
		}
	}, func() {
		ui.Show(func() bool { return ai.status.Get() == "" }, func() { ui.Spinner() }, func() {
			ui.Text(ai.status).Style(settingsHint)
			ui.Button(locales.AgentSettingsAuditRefresh()).OnClick(ai.sw.LoadAI)
		})
	})
}

func (ai *settingsAI) hasProviders() bool {
	return len(ai.ids.Get()) > 0
}

func (ai *settingsAI) providersSection() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsAiProvidersHint()).Style(settingsHint)

		ui.Show(ai.hasProviders, func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.SelectNamed(ai.pick, ai.ids, ai.providerName).Label(locales.AgentProvider()).
					Style(s.Grow(1), s.MinWidth(0)).Disabled(ai.saving.Get).
					OnChange(func() {
						if p := ai.provider(ai.pick.Peek()); p != nil {
							ai.status.Set("")
							ai.LoadProvider(*p)
						}
					})
				ui.Button(locales.SettingsAiNew()).Style(widgets.Fs(12)).
					Disabled(ai.saving.Get).OnClick(ai.NewProvider)
				ui.Button(locales.SettingsAiDelete()).Style(widgets.Fs(12)).
					Disabled(func() bool { return ai.pick.Get() == "" || ai.saving.Get() }).
					OnClick(func() { ai.Deleting = ai.providerName(ai.pick.Peek()); ai.deleteAt.Set(true) })
			})
		}, func() { ui.Text(locales.SettingsAiNew()).Style(SettingsTitle) })

		aiRow(locales.AgentProviderType(), func() {
			ui.Segmented(ai.typeIdx, "Anthropic", locales.SettingsAiOpenai()).FillEqually().Label(locales.AgentProviderType()).Disabled(ai.saving.Get)
		})
		aiRow(locales.AgentProviderName(), func() {
			ui.TextInput(ai.Name).Label(locales.AgentProviderName()).ReadOnly(ai.saving.Get).Style(s.Grow(1), s.MinWidth(0), widgets.Fs(13))
		})
		aiRow(locales.AgentProviderBase(), func() {
			ui.TextInput(ai.Base).Label(locales.AgentProviderBase()).ReadOnly(ai.saving.Get).Placeholder("https://api.openai.com/v1").
				Style(s.Grow(1), s.MinWidth(0), widgets.Fs(13))
		})
		aiRow(locales.AgentProviderModel(), func() {
			ui.TextInput(ai.Model).Label(locales.AgentProviderModel()).ReadOnly(ai.saving.Get).Style(s.Grow(1), s.MinWidth(0), widgets.Fs(13))
			ui.Show(func() bool { return ai.fetching.Get() || ai.saving.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Button(locales.SettingsAiFetchModels()).Style(widgets.Fs(12)).
				Disabled(func() bool { return ai.fetching.Get() || ai.saving.Get() || ai.loadingKey.Get() }).
				OnClick(ai.FetchModels)
		})
		ui.Show(func() bool { return len(ai.Models.Get()) > 0 }, func() {
			aiRow(locales.SettingsAiModels(), func() {
				ui.Select(ai.Model, func() []string { return ModelIDs(ai.Models.Get()) }).
					Style(s.Grow(1), s.MinWidth(0), widgets.Fs(13))
				ui.Text(func() string { return ModelSummary(ai.Models.Get(), ai.Model.Get()) }).
					Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
			})
		}, func() {})
		aiRow(locales.AgentProviderKey(), func() {
			ui.TextInput(ai.Key).Password(func() bool { return !ai.showKey.Get() }).Label(locales.AgentProviderKey()).
				ReadOnly(func() bool { return ai.saving.Get() || ai.loadingKey.Get() }).
				Placeholder(func() string {
					if ai.savedKey.Get() != "" {
						return locales.AgentProviderKeyHint()
					}
					return ""
				}).
				Style(s.Grow(1), s.MinWidth(0), widgets.Fs(13))
			widgets.CredentialToggle(ai.showKey)
		})
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.AgentTest()).Style(widgets.Fs(12)).Disabled(func() bool { return ai.saving.Get() || ai.pick.Get() == "" }).OnClick(ai.testProvider)
			ui.PrimaryButton(locales.AgentSave()).Style(widgets.Fs(12)).Disabled(ai.saving.Get).OnClick(ai.SaveProvider)
		})
	})

	ui.Show(ai.hasProviders, func() {
		ui.Column().Style(settingsCard).Children(func() {
			ui.Text(locales.SettingsAiDefaults()).Style(SettingsTitle)
			ui.Text(locales.SettingsAiDefaultsHint()).Style(settingsHint)
			aiRow(locales.AgentProvider(), func() {
				ui.SelectNamed(ai.DefaultPick, ai.ids, ai.providerName).Label(locales.AgentProvider()).Disabled(ai.saving.Get).Style(s.Grow(1), s.MinWidth(0)).OnChange(func() {
					if p := ai.provider(ai.DefaultPick.Peek()); p != nil {
						ai.DefaultModel.Set(p.DefaultModel)
					}
				})
			})
			aiRow(locales.AgentProviderModel(), func() {
				ui.TextInput(ai.DefaultModel).Label(locales.SettingsAiDefaults()).ReadOnly(ai.saving.Get).Placeholder(locales.AgentProviderModel()).Style(s.Grow(1), s.MinWidth(0))
				ui.Button(locales.CommonSave()).Disabled(func() bool {
					return ai.saving.Get() || ai.DefaultPick.Get() == "" || strings.TrimSpace(ai.DefaultModel.Get()) == ""
				}).OnClick(ai.SaveDefaults)
			})
		})
	}, func() {})
	ai.deleteDialog()
}

// Keep Save reachable when the form is taller than the window.
func (ai *settingsAI) saveButton(save func()) {
	ui.Show(ai.Loaded.Get, func() {
		ui.PrimaryButton(locales.CommonSave()).Disabled(ai.savingRuntime.Get).OnClick(save)
		ui.Shortcut(ui.Cmd, ui.KeyS, func() {
			if !ai.savingRuntime.Peek() {
				save()
			}
		})
	}, func() {})
}

func (ai *settingsAI) limitsSection() {
	settingsGroup(func() {
		settingRow(locales.SettingsAiPrivacy(), locales.SettingsAiPrivacyHint(), func() {
			ui.Switch(ai.Privacy, "").Label(locales.SettingsAiPrivacy())
		})
	})
	number := func(label string, value *ui.Signal[string]) {
		settingRow(label, "", func() {
			ui.TextInput(value).Label(label).Style(s.Width(94), widgets.Fs(13))
		})
	}
	settingsGroup(func() {
		number(locales.SettingsAiMaxIterations(), ai.MaxIter)
		number(locales.SettingsAiStmtTimeout(), ai.StmtTimeout)
		number(locales.SettingsAiTxTimeout(), ai.TxTimeout)
		number(locales.SettingsAiResultRows(), ai.ResultRows)
		number(locales.SettingsAiTokenBudget(), ai.TokenBudget)
	})
	settingsGroup(func() {
		settingRow(locales.SettingsAiCompactAuto(), "", func() {
			ui.Switch(ai.CompactAuto, "").Label(locales.SettingsAiCompactAuto())
		})
		number(locales.SettingsAiThreshold(), ai.CompactThreshold)
	})
	ui.Text(locales.SettingsAiLimitsHint()).Style(settingsHint)
}

func (ai *settingsAI) deleteDialog() {
	ui.DialogFor(ai.deleteAt, func(bool, ui.Element) {
		ui.Column().Style(s.Width(380), widgets.Gap(12)).Children(func() {
			ui.Text(locales.SettingsAiDeleteTitle()).Style(widgets.DialogTitle)
			ui.Text(locales.SettingsAiDeleteConfirm(ai.Deleting)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { ai.deleteAt.Set(false) })
				ui.Button(locales.CommonDelete()).Style(widgets.DangerAction).OnClick(ai.DeleteProvider)
			})
		})
	})
}

// aiRow lays out a label and its control.
func aiRow(label string, build func()) {
	ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(95), s.NoShrink(true), widgets.Fs(13), s.TextColor(widgets.ColorTextPrimary))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), widgets.Gap(6), s.Align(s.Center)).Children(build)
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
	if svc == nil || ai.fetching.Peek() || ai.saving.Peek() {
		return
	}
	typ := llmconfig.TypeAnthropic
	if ai.typeIdx.Peek() == 1 {
		typ = llmconfig.TypeOpenAICompat
	}
	req := services.FetchModelsRequest{
		ID: ai.pick.Peek(), Type: typ,
		BaseURL: strings.TrimSpace(ai.Base.Peek()), Key: ai.Key.Peek(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	ai.cancelFetch = cancel
	revision := ai.revision
	ai.fetching.Set(true)
	ai.status.Set(locales.SettingsAiFetchingModels())
	go func() {
		defer cancel()
		models, err := svc.FetchProviderModels(ctx, req)
		ai.sw.post(func() {
			if revision != ai.revision {
				return
			}
			ai.fetching.Set(false)
			if req.BaseURL != strings.TrimSpace(ai.Base.Peek()) || req.Key != ai.Key.Peek() ||
				(req.Type == llmconfig.TypeOpenAICompat) != (ai.typeIdx.Peek() == 1) {
				ai.status.Set("")
				return
			}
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
