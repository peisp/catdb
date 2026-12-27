package settings

import (
	"context"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/llmconfig"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

const AuditPageSize = 50

// --- audit log ---------------------------------------------------------------

func (ai *settingsAI) auditConnIDs() []string {
	ids := []string{""}
	for _, c := range ai.app.M.Conns.Get() {
		ids = append(ids, c.ID)
	}
	return ids
}

func (ai *settingsAI) PickAuditConn() {
	ai.AuditEntries.Set(nil)
	ai.AuditPage.Set(0)
	ai.AuditHasMore.Set(false)
	ai.LoadAudit(0)
}

// auditQuery builds the service query for a page.
func (ai *settingsAI) auditQuery(page int) services.AuditQuery {
	return services.AuditQuery{ConnID: ai.AuditPick.Peek(), Offset: page * AuditPageSize, Limit: AuditPageSize}
}

// LoadAudit fetches one page, most recent first.
func (ai *settingsAI) LoadAudit(page int) {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || page < 0 {
		return
	}
	if ai.cancelAudit != nil {
		ai.cancelAudit()
	}
	ctx, cancel := context.WithCancel(context.Background())
	ai.cancelAudit = cancel
	ai.auditRequest++
	request := ai.auditRequest
	ai.AuditLoading.Set(true)
	ai.auditStatus.Set("")
	q := ai.auditQuery(page)
	go func() {
		defer cancel()
		res, err := svc.ListAudit(ctx, q)
		ai.sw.post(func() {
			if request != ai.auditRequest {
				return
			}
			ai.AuditLoading.Set(false)
			if err != nil {
				ai.auditStatus.Set(locales.AgentSettingsAuditLoadFailed(err.Error()))
				return
			}
			ai.AuditEntries.Set(res.Entries)
			ai.AuditHasMore.Set(res.HasMore)
			ai.AuditPage.Set(page)
		})
	}()
}

// exportAudit writes every entry matching the filter to a file.
func (ai *settingsAI) exportAudit(format string) {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	ext := format
	path, err := bridge.SaveFileSimple(locales.AgentSettingsAuditExport(),
		"agent-audit."+ext, []bridge.SimpleFilter{{DisplayName: strings.ToUpper(ext) + " files", Pattern: "*." + ext}})
	if err != nil {
		ai.auditStatus.Set(locales.AgentSettingsAuditExportFailed(err.Error()))
		return
	}
	if path == "" {
		return
	}
	q := ai.auditQuery(0)
	ai.auditStatus.Set(locales.CommonSaving())
	go func() {
		res, err := svc.ExportAudit(context.Background(), q, format, path)
		ai.sw.post(func() {
			if err != nil {
				ai.auditStatus.Set(locales.AgentSettingsAuditExportFailed(err.Error()))
				return
			}
			ai.auditStatus.Set(locales.AgentSettingsAuditExported(strconv.Itoa(res.Rows)))
		})
	}()
}

func (ai *settingsAI) retentionDays() (int, bool) {
	days, err := strconv.Atoi(strings.TrimSpace(ai.Retention.Peek()))
	if err != nil || days < llmconfig.AuditRetentionMin || days > llmconfig.AuditRetentionMax {
		ai.auditStatus.Set(locales.SettingsAiInvalidDays())
		return 0, false
	}
	return days, true
}

// ClearAudit saves the confirmed retention window and prunes older rows.
func (ai *settingsAI) ClearAudit() {
	ai.clearAt.Set(false)
	days, ok := ai.retentionDays()
	if !ok {
		return
	}
	next := ai.Runtime
	next.AuditRetentionDays = days
	ai.saveRuntime(next, ai.auditStatus, locales.AgentSettingsAuditCleared())
}

func (ai *settingsAI) connName(id string) string {
	if id == "" {
		return locales.AgentSettingsAuditFilterAllConns()
	}
	for _, c := range ai.app.M.Conns.Peek() {
		if c.ID == id {
			if c.Name != "" {
				return c.Name
			}
			return c.ID
		}
	}
	return id
}

func auditCell(e storage.AgentAuditEntry, col int) string {
	switch col {
	case 0:
		return e.CreatedAt.Format("01-02 15:04:05")
	case 1:
		return e.ConnID
	case 2:
		return e.Class
	case 3:
		return wtab.FirstLine(e.SQL)
	case 4:
		return e.Status
	case 5:
		if e.Rows == nil {
			return ""
		}
		return strconv.FormatInt(*e.Rows, 10)
	case 6:
		if e.DurationMS == nil {
			return ""
		}
		return strconv.FormatInt(*e.DurationMS, 10) + " ms"
	}
	return ""
}

// auditSection draws the audit table and its filters/export/retention row.
func (ai *settingsAI) auditSection() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.AgentSettingsAuditHint()).Style(settingsHint)

		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
			ui.SelectNamed(ai.AuditPick, ai.auditConnIDs, ai.connName).
				Style(s.Grow(1), s.MinWidth(0), widgets.Fs(12)).
				Label(locales.AgentSettingsAuditFilterAllConns()).
				OnChange(ai.PickAuditConn)
			ui.Button(locales.AgentSettingsAuditRefresh()).Style(widgets.Fs(12)).
				OnClick(func() { ai.LoadAudit(ai.AuditPage.Peek()) })
			ui.Button(locales.AgentSettingsAuditExportJson()).Style(widgets.Fs(12)).
				OnClick(func() { ai.exportAudit("json") })
			ui.Button(locales.AgentSettingsAuditExportCsv()).Style(widgets.Fs(12)).
				OnClick(func() { ai.exportAudit("csv") })
		})

		ui.Show(func() bool {
			return len(ai.AuditEntries.Get()) == 0 && !ai.AuditLoading.Get()
		}, func() {
			ui.Text(locales.AgentSettingsAuditEmpty()).Style(settingsHint)
		}, func() {})

		size := ui.Current().Size()
		ui.Box().Style(s.Height(func() float32 { return max(108, size.Get().Height-290) }), s.Width(s.Fill), s.NoShrink(true),
			s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Radius(6)).Children(func() {
			ui.Table(ai.AuditEntries, func(e storage.AgentAuditEntry) string { return e.ID },
				[]ui.TableColumn{
					{Title: locales.AgentSettingsAuditColTime(), Width: 120},
					{Title: locales.AgentSettingsAuditColConn(), Width: 110},
					{Title: locales.AgentSettingsAuditColClass(), Width: 70},
					{Title: locales.AgentSettingsAuditColSql(), Width: 240},
					{Title: locales.AgentSettingsAuditColStatus(), Width: 90},
					{Title: locales.AgentSettingsAuditColRows(), Width: 70, Align: s.End},
					{Title: locales.AgentSettingsAuditColDuration(), Width: 90, Align: s.End},
				},
				func(e storage.AgentAuditEntry, col int) {
					text := auditCell(e, col)
					if col == 1 {
						text = ai.connName(e.ConnID)
					}
					ui.Text(text).Style(widgets.Fs(11), s.Font("monospace"), s.NoWrap(true)).
						Tooltip(e.SQL)
				}).RowHeight(24).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})

		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(locales.AgentSettingsAuditPrev()).Style(widgets.Fs(12)).
				Disabled(func() bool { return ai.AuditLoading.Get() || ai.AuditPage.Get() == 0 }).
				OnClick(func() { ai.LoadAudit(ai.AuditPage.Peek() - 1) })
			ui.Text(func() string {
				return locales.AgentSettingsAuditPage(strconv.Itoa(ai.AuditPage.Get() + 1))
			}).Style(settingsHint)
			ui.Button(locales.AgentSettingsAuditNext()).Style(widgets.Fs(12)).
				Disabled(func() bool { return ai.AuditLoading.Get() || !ai.AuditHasMore.Get() }).
				OnClick(func() { ai.LoadAudit(ai.AuditPage.Peek() + 1) })
			ui.Show(ai.AuditLoading.Get, func() { ui.Spinner().Style(s.Width(14), s.Height(14)) }, func() {})
		})
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.AgentSettingsAuditKeepDays()).Style(widgets.Fs(13), s.Grow(1))
			ui.TextInput(ai.Retention).Style(s.Width(46), widgets.Fs(12))
			ui.Button(locales.AgentSettingsAuditClear()).Style(widgets.Fs(12)).
				Disabled(ai.savingRuntime.Get).OnClick(func() {
				if _, ok := ai.retentionDays(); ok {
					ai.clearAt.Set(true)
				}
			})
		})
	})

	ui.DialogFor(ai.clearAt, func(bool, ui.Element) {
		ui.Column().Style(s.Width(420), widgets.Gap(10)).Children(func() {
			ui.Text(locales.AgentSettingsAuditClearConfirmTitle()).Style(widgets.Fs(15),
				s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.AgentSettingsAuditClearConfirm(ai.Retention.Peek())).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { ai.clearAt.Set(false) })
				ui.Button(locales.AgentSettingsAuditClear()).Style(s.TextColor(widgets.ColorDanger)).
					OnClick(ai.ClearAudit)
			})
		})
	})
}

// --- model pricing -----------------------------------------------------------

// pricingRow is one editable model + unit prices per 1M tokens.
type pricingRow struct {
	key    string
	Model  *ui.Signal[string]
	Input  *ui.Signal[string]
	Output *ui.Signal[string]
	Cache  *ui.Signal[string]
}

func newPricingRow(key, model string, p llmconfig.ModelPricing) *pricingRow {
	num := func(v float64) *ui.Signal[string] {
		return ui.NewSignal(strconv.FormatFloat(v, 'f', -1, 64))
	}
	return &pricingRow{
		key:    key,
		Model:  ui.NewSignal(model),
		Input:  num(p.InputPer1M),
		Output: num(p.OutputPer1M),
		Cache:  num(p.CacheReadPer1M),
	}
}

// fillPricing rebuilds the rows from the saved map (sorted by model).
func (ai *settingsAI) fillPricing(pricing map[string]llmconfig.ModelPricing) {
	models := make([]string, 0, len(pricing))
	for m := range pricing {
		models = append(models, m)
	}
	sort.Strings(models)
	rows := make([]*pricingRow, 0, len(models))
	for i, m := range models {
		rows = append(rows, newPricingRow("p"+strconv.Itoa(i), m, pricing[m]))
	}
	ai.Pricing.Set(rows)
	ai.pricingAt = len(rows)
}

func (ai *settingsAI) AddPricingRow() {
	rows := append(slices.Clone(ai.Pricing.Peek()), newPricingRow("p"+strconv.Itoa(ai.pricingAt), "", llmconfig.ModelPricing{}))
	ai.pricingAt++
	ai.Pricing.Set(rows)
}

func (ai *settingsAI) removePricingRow(remove *pricingRow) {
	out := make([]*pricingRow, 0, len(ai.Pricing.Peek()))
	for _, r := range ai.Pricing.Peek() {
		if r != remove {
			out = append(out, r)
		}
	}
	ai.Pricing.Set(out)
}

func (ai *settingsAI) SavePricing() {
	next := ai.Runtime
	next.Pricing = map[string]llmconfig.ModelPricing{}
	for _, r := range ai.Pricing.Peek() {
		model := strings.TrimSpace(r.Model.Peek())
		if _, duplicate := next.Pricing[model]; model == "" || duplicate {
			ai.priceStatus.Set(locales.SettingsAiInvalidPrice())
			return
		}
		var prices [3]float64
		for i, sig := range []*ui.Signal[string]{r.Input, r.Output, r.Cache} {
			v, err := strconv.ParseFloat(strings.TrimSpace(sig.Peek()), 64)
			if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				ai.priceStatus.Set(locales.SettingsAiInvalidPrice())
				return
			}
			prices[i] = v
		}
		next.Pricing[model] = llmconfig.ModelPricing{InputPer1M: prices[0], OutputPer1M: prices[1], CacheReadPer1M: prices[2]}
	}
	ai.saveRuntime(next, ai.priceStatus, locales.AgentSettingsPricingSaved())
}

// pricingSection draws the per-model price table used for cost estimates.
func (ai *settingsAI) pricingSection() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.AgentSettingsPricingHint()).Style(settingsHint)
		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(locales.AgentSettingsPricingModel()).Style(priceCol)
			ui.Text(locales.AgentSettingsPricingInput()).Style(priceNum)
			ui.Text(locales.AgentSettingsPricingOutput()).Style(priceNum)
			ui.Text(locales.AgentSettingsPricingCacheRead()).Style(priceNum)
			ui.Box().Style(s.Width(20))
		})
		ui.For(ai.Pricing, func(r *pricingRow) string { return r.key }, func(r *pricingRow) {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(r.Model).Placeholder(locales.AgentSettingsPricingModelPlaceholder()).
					Style(priceCol, widgets.Fs(12))
				ui.TextInput(r.Input).Style(priceNum, widgets.Fs(12))
				ui.TextInput(r.Output).Style(priceNum, widgets.Fs(12))
				ui.TextInput(r.Cache).Style(priceNum, widgets.Fs(12))
				ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20)).Role(ui.RoleButton).Focusable().
					Label(locales.AgentSettingsPricingRemove()).
					OnClick(func() { ai.removePricingRow(r) }).Children(func() {
					ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
				})
			})
		})
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return len(ai.Pricing.Get()) == 0 }, func() {
				ui.Text(locales.AgentSettingsPricingEmpty()).Style(settingsHint)
			}, func() {})
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.AgentSettingsPricingAddRow()).Style(widgets.Fs(12)).
				OnClick(ai.AddPricingRow)
		})
	})
}

var (
	priceCol = s.Of(s.Grow(1), s.MinWidth(0))
	priceNum = s.Of(s.Width(72), s.NoShrink(true))
)

// auditTime keeps the time formatting in one place for tests.
func auditTime(t time.Time) string { return t.Format("01-02 15:04:05") }

// sameAuditEntries compares by id so a page of equal length still refreshes.
func sameAuditEntries(a, b []storage.AgentAuditEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			return false
		}
	}
	return true
}
