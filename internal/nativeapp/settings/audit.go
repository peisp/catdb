package settings

import (
	"context"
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

func (ai *settingsAI) auditAllLabel() string {
	return locales.AgentSettingsAuditFilterAllConns()
}

// auditConnLabels lists the connection filter's choices: "all" plus the saved
// connection names (duplicates fall back to the id).
func (ai *settingsAI) auditConnLabels() []string {
	out := []string{ai.auditAllLabel()}
	seen := map[string]bool{}
	for _, c := range ai.app.M.Conns.Peek() {
		label := c.Name
		if label == "" {
			label = c.ID
		}
		if seen[label] {
			label = c.Name + " · " + c.ID
		}
		seen[label] = true
		out = append(out, label)
	}
	return out
}

// PickAuditConn resolves the label to a connection id and reloads page one.
func (ai *settingsAI) PickAuditConn() {
	label := ai.AuditPick.Peek()
	ai.AuditConnID = ""
	if label != ai.auditAllLabel() {
		for _, c := range ai.app.M.Conns.Peek() {
			name := c.Name
			if name == "" {
				name = c.ID
			}
			if name == label || name+" · "+c.ID == label {
				ai.AuditConnID = c.ID
				break
			}
		}
	}
	ai.LoadAudit(0)
}

// reloadAuditConns resets the filter after the settings window opens.
func (ai *settingsAI) reloadAuditConns() {
	ai.AuditPick.Set(ai.auditAllLabel())
}

// auditQuery builds the service query for a page.
func (ai *settingsAI) auditQuery(page int) services.AuditQuery {
	return services.AuditQuery{ConnID: ai.AuditConnID, Offset: page * AuditPageSize, Limit: AuditPageSize}
}

// LoadAudit fetches one page, most recent first.
func (ai *settingsAI) LoadAudit(page int) {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil || ai.AuditLoading.Peek() {
		return
	}
	ai.AuditLoading.Set(true)
	ai.auditStatus.Set("")
	q := ai.auditQuery(page)
	go func() {
		res, err := svc.ListAudit(context.Background(), q)
		ai.sw.post(func() {
			ai.AuditLoading.Set(false)
			if err != nil {
				ai.auditStatus.Set(locales.AgentSettingsAuditLoadFailed(err.Error()))
				return
			}
			ai.AuditEntries.Set(res.Entries)
			ai.AuditHasMore.Set(res.HasMore)
			ai.AuditPage = page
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

// ClearAudit saves the retention window (which also prunes older rows) and
// reloads the list.
func (ai *settingsAI) ClearAudit() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	days := intField(ai.Retention, ai.Runtime.AuditRetentionDays)
	if days < 1 {
		days = 1
	} else if days > 30 {
		days = 30
	}
	ai.Retention.Set(strconv.Itoa(days))
	ai.clearAt.Set(false)
	next := ai.Runtime
	next.AuditRetentionDays = days
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			if err != nil {
				ai.auditStatus.Set(locales.AgentSettingsAuditClearFailed(err.Error()))
				return
			}
			ai.Runtime = next
			ai.auditStatus.Set(locales.AgentSettingsAuditCleared())
			ai.LoadAudit(0)
		})
	}()
}

func (ai *settingsAI) connName(id string) string {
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
		ui.Text(locales.AgentSettingsAuditTitle()).Style(SettingsTitle)
		ui.Text(locales.AgentSettingsAuditHint()).Style(settingsHint)

		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Select(ai.AuditPick, func() []string { return ai.auditConnLabels() }).
				Style(s.Width(180), s.Height(24), widgets.Fs(11)).
				Label(locales.AgentSettingsAuditFilterAllConns()).
				OnChange(ai.PickAuditConn)
			ui.Button(locales.AgentSettingsAuditRefresh()).Style(s.Height(24), widgets.Fs(11)).
				OnClick(func() { ai.LoadAudit(ai.AuditPage) })
			ui.Button(locales.AgentSettingsAuditExportJson()).Style(s.Height(24), widgets.Fs(11)).
				OnClick(func() { ai.exportAudit("json") })
			ui.Button(locales.AgentSettingsAuditExportCsv()).Style(s.Height(24), widgets.Fs(11)).
				OnClick(func() { ai.exportAudit("csv") })
		})

		ui.Show(func() bool {
			return len(ai.AuditEntries.Get()) == 0 && !ai.AuditLoading.Get()
		}, func() {
			ui.Text(locales.AgentSettingsAuditEmpty()).Style(settingsHint)
		}, func() {})

		ui.Box().Style(s.Height(300), s.Width(s.Fill), s.NoShrink(true),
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
			ui.Button(locales.AgentSettingsAuditPrev()).Style(s.Height(22), widgets.Fs(11)).
				Disabled(func() bool { return ai.AuditPage == 0 }).
				OnClick(func() { ai.LoadAudit(ai.AuditPage - 1) })
			ui.Text(func() string {
				return locales.AgentSettingsAuditPage(strconv.Itoa(ai.AuditPage + 1))
			}).Style(settingsHint)
			ui.Button(locales.AgentSettingsAuditNext()).Style(s.Height(22), widgets.Fs(11)).
				Disabled(func() bool { return !ai.AuditHasMore.Get() }).
				OnClick(func() { ai.LoadAudit(ai.AuditPage + 1) })
			ui.Box().Style(s.Grow(1))
			ui.Text(locales.AgentSettingsAuditKeepDays()).Style(settingsHint)
			ui.TextInput(ai.Retention).Style(s.Width(46), s.Height(22), widgets.Fs(11))
			ui.Button(locales.AgentSettingsAuditClear()).Style(s.Height(22), widgets.Fs(11)).
				OnClick(func() { ai.clearAt.Set(true) })
		})
		ui.Text(func() string { return ai.auditStatus.Get() }).Style(settingsHint)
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
	rows := append(ai.Pricing.Peek(), newPricingRow("p"+strconv.Itoa(ai.pricingAt), "", llmconfig.ModelPricing{}))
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

func priceValue(sig *ui.Signal[string]) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(sig.Peek()), 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func (ai *settingsAI) SavePricing() {
	svc := ai.sw.app.Deps.AgentSettings
	if svc == nil {
		return
	}
	next := ai.Runtime
	next.Pricing = map[string]llmconfig.ModelPricing{}
	for _, r := range ai.Pricing.Peek() {
		model := strings.TrimSpace(r.Model.Peek())
		if model == "" {
			continue
		}
		next.Pricing[model] = llmconfig.ModelPricing{
			InputPer1M: priceValue(r.Input), OutputPer1M: priceValue(r.Output),
			CacheReadPer1M: priceValue(r.Cache),
		}
	}
	ai.status.Set(locales.CommonSaving())
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(locales.SettingsAiSaveFailed(err.Error()))
				return
			}
			ai.Runtime = next
			ai.status.Set(locales.AgentSettingsPricingSaved())
		})
	}()
}

// pricingSection draws the per-model price table used for cost estimates.
func (ai *settingsAI) pricingSection() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.AgentSettingsPricingTitle()).Style(SettingsTitle)
		ui.Text(locales.AgentSettingsPricingHint()).Style(settingsHint)
		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(locales.AgentSettingsPricingModel()).Style(priceCol)
			ui.Text(locales.AgentSettingsPricingInput()).Style(priceNum)
			ui.Text(locales.AgentSettingsPricingOutput()).Style(priceNum)
			ui.Text(locales.AgentSettingsPricingCacheRead()).Style(priceNum)
			ui.Text(locales.AgentSettingsPricingPerMillion()).Style(settingsHint)
		})
		ui.For(ai.Pricing, func(r *pricingRow) string { return r.key }, func(r *pricingRow) {
			ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(r.Model).Placeholder(locales.AgentSettingsPricingModelPlaceholder()).
					Style(priceCol, s.Height(24), widgets.Fs(11))
				ui.TextInput(r.Input).Style(priceNum, s.Height(24), widgets.Fs(11))
				ui.TextInput(r.Output).Style(priceNum, s.Height(24), widgets.Fs(11))
				ui.TextInput(r.Cache).Style(priceNum, s.Height(24), widgets.Fs(11))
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
			ui.Button(locales.AgentSettingsPricingAddRow()).Style(s.Height(24), widgets.Fs(11)).
				OnClick(ai.AddPricingRow)
			ui.Button(locales.CommonSave()).Style(s.Height(24), widgets.Fs(11)).
				OnClick(ai.SavePricing)
		})
	})
}

var (
	priceCol = s.Of(s.Width(150), s.NoShrink(true))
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
