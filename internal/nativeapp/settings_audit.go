package nativeapp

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
	"catdb/internal/services"
	"catdb/internal/storage"
)

const auditPageSize = 50

// --- audit log ---------------------------------------------------------------

func (ai *settingsAI) auditAllLabel() string {
	return bridge.Tr("agent.settings.audit.filterAllConns")
}

// auditConnLabels lists the connection filter's choices: "all" plus the saved
// connection names (duplicates fall back to the id).
func (ai *settingsAI) auditConnLabels() []string {
	out := []string{ai.auditAllLabel()}
	seen := map[string]bool{}
	for _, c := range ai.app.m.conns.Peek() {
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

// pickAuditConn resolves the label to a connection id and reloads page one.
func (ai *settingsAI) pickAuditConn() {
	label := ai.auditPick.Peek()
	ai.auditConnID = ""
	if label != ai.auditAllLabel() {
		for _, c := range ai.app.m.conns.Peek() {
			name := c.Name
			if name == "" {
				name = c.ID
			}
			if name == label || name+" · "+c.ID == label {
				ai.auditConnID = c.ID
				break
			}
		}
	}
	ai.loadAudit(0)
}

// reloadAuditConns resets the filter after the settings window opens.
func (ai *settingsAI) reloadAuditConns() {
	ai.auditPick.Set(ai.auditAllLabel())
}

// auditQuery builds the service query for a page.
func (ai *settingsAI) auditQuery(page int) services.AuditQuery {
	return services.AuditQuery{ConnID: ai.auditConnID, Offset: page * auditPageSize, Limit: auditPageSize}
}

// loadAudit fetches one page, most recent first.
func (ai *settingsAI) loadAudit(page int) {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil || ai.auditLoading.Peek() {
		return
	}
	ai.auditLoading.Set(true)
	ai.auditStatus.Set("")
	q := ai.auditQuery(page)
	go func() {
		res, err := svc.ListAudit(context.Background(), q)
		ai.sw.post(func() {
			ai.auditLoading.Set(false)
			if err != nil {
				ai.auditStatus.Set(tr("agent.settings.audit.loadFailed", "error", err.Error()))
				return
			}
			ai.auditEntries.Set(res.Entries)
			ai.auditHasMore.Set(res.HasMore)
			ai.auditPage = page
		})
	}()
}

// exportAudit writes every entry matching the filter to a file.
func (ai *settingsAI) exportAudit(format string) {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	ext := format
	path, err := bridge.SaveFileSimple(bridge.Tr("agent.settings.audit.export"),
		"agent-audit."+ext, []bridge.SimpleFilter{{DisplayName: strings.ToUpper(ext) + " files", Pattern: "*." + ext}})
	if err != nil {
		ai.auditStatus.Set(tr("agent.settings.audit.exportFailed", "error", err.Error()))
		return
	}
	if path == "" {
		return
	}
	q := ai.auditQuery(0)
	ai.auditStatus.Set(bridge.Tr("common.saving"))
	go func() {
		res, err := svc.ExportAudit(context.Background(), q, format, path)
		ai.sw.post(func() {
			if err != nil {
				ai.auditStatus.Set(tr("agent.settings.audit.exportFailed", "error", err.Error()))
				return
			}
			ai.auditStatus.Set(tr("agent.settings.audit.exported", "n", strconv.Itoa(res.Rows)))
		})
	}()
}

// clearAudit saves the retention window (which also prunes older rows) and
// reloads the list.
func (ai *settingsAI) clearAudit() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	days := intField(ai.retention, ai.runtime.AuditRetentionDays)
	if days < 1 {
		days = 1
	} else if days > 30 {
		days = 30
	}
	ai.retention.Set(strconv.Itoa(days))
	ai.clearAt.Set(false)
	next := ai.runtime
	next.AuditRetentionDays = days
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			if err != nil {
				ai.auditStatus.Set(tr("agent.settings.audit.clearFailed", "error", err.Error()))
				return
			}
			ai.runtime = next
			ai.auditStatus.Set(bridge.Tr("agent.settings.audit.cleared"))
			ai.loadAudit(0)
		})
	}()
}

func (ai *settingsAI) connName(id string) string {
	for _, c := range ai.app.m.conns.Peek() {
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
		return firstLine(e.SQL)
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
		ui.Text(bridge.Tr("agent.settings.audit.title")).Style(settingsTitle)
		ui.Text(bridge.Tr("agent.settings.audit.hint")).Style(settingsHint)

		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Select(ai.auditPick, func() []string { return ai.auditConnLabels() }).
				Style(s.Width(180), s.Height(24), s.FontSize(11)).
				Label(bridge.Tr("agent.settings.audit.filterAllConns")).
				OnChange(ai.pickAuditConn)
			ui.Button(bridge.Tr("agent.settings.audit.refresh")).Style(s.Height(24), s.FontSize(11)).
				OnClick(func() { ai.loadAudit(ai.auditPage) })
			ui.Button(bridge.Tr("agent.settings.audit.exportJson")).Style(s.Height(24), s.FontSize(11)).
				OnClick(func() { ai.exportAudit("json") })
			ui.Button(bridge.Tr("agent.settings.audit.exportCsv")).Style(s.Height(24), s.FontSize(11)).
				OnClick(func() { ai.exportAudit("csv") })
		})

		ui.Show(func() bool {
			return len(ai.auditEntries.Get()) == 0 && !ai.auditLoading.Get()
		}, func() {
			ui.Text(bridge.Tr("agent.settings.audit.empty")).Style(settingsHint)
		}, func() {})

		ui.Box().Style(s.Height(300), s.Width(s.Fill), s.NoShrink(true),
			s.BorderWidth(1), s.BorderColor(colorSeparator), s.Radius(6)).Children(func() {
			ui.Table(ai.auditEntries, func(e storage.AgentAuditEntry) string { return e.ID },
				[]ui.TableColumn{
					{Title: bridge.Tr("agent.settings.audit.colTime"), Width: 120},
					{Title: bridge.Tr("agent.settings.audit.colConn"), Width: 110},
					{Title: bridge.Tr("agent.settings.audit.colClass"), Width: 70},
					{Title: bridge.Tr("agent.settings.audit.colSql"), Width: 240},
					{Title: bridge.Tr("agent.settings.audit.colStatus"), Width: 90},
					{Title: bridge.Tr("agent.settings.audit.colRows"), Width: 70, Align: s.End},
					{Title: bridge.Tr("agent.settings.audit.colDuration"), Width: 90, Align: s.End},
				},
				func(e storage.AgentAuditEntry, col int) {
					text := auditCell(e, col)
					if col == 1 {
						text = ai.connName(e.ConnID)
					}
					ui.Text(text).Style(s.FontSize(11), s.Font("monospace"), s.NoWrap(true)).
						Tooltip(e.SQL)
				}).RowHeight(24).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})

		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(bridge.Tr("agent.settings.audit.prev")).Style(s.Height(22), s.FontSize(11)).
				Disabled(func() bool { return ai.auditPage == 0 }).
				OnClick(func() { ai.loadAudit(ai.auditPage - 1) })
			ui.Text(func() string {
				return tr("agent.settings.audit.page", "n", strconv.Itoa(ai.auditPage+1))
			}).Style(settingsHint)
			ui.Button(bridge.Tr("agent.settings.audit.next")).Style(s.Height(22), s.FontSize(11)).
				Disabled(func() bool { return !ai.auditHasMore.Get() }).
				OnClick(func() { ai.loadAudit(ai.auditPage + 1) })
			ui.Box().Style(s.Grow(1))
			ui.Text(bridge.Tr("agent.settings.audit.keepDays")).Style(settingsHint)
			ui.TextInput(ai.retention).Style(s.Width(46), s.Height(22), s.FontSize(11))
			ui.Button(bridge.Tr("agent.settings.audit.clear")).Style(s.Height(22), s.FontSize(11)).
				OnClick(func() { ai.clearAt.Set(true) })
		})
		ui.Text(func() string { return ai.auditStatus.Get() }).Style(settingsHint)
	})

	ui.DialogFor(ai.clearAt, func(bool, ui.Element) {
		ui.Column().Style(s.Width(420), s.Gap(10)).Children(func() {
			ui.Text(bridge.Tr("agent.settings.audit.clearConfirmTitle")).Style(s.FontSize(15),
				s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(tr("agent.settings.audit.clearConfirm", "days", ai.retention.Peek())).Style(welcomeHint)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(func() { ai.clearAt.Set(false) })
				ui.Button(bridge.Tr("agent.settings.audit.clear")).Style(s.TextColor(colorDanger)).
					OnClick(ai.clearAudit)
			})
		})
	})
}

// --- model pricing -----------------------------------------------------------

// pricingRow is one editable model + unit prices per 1M tokens.
type pricingRow struct {
	key    string
	model  *ui.Signal[string]
	input  *ui.Signal[string]
	output *ui.Signal[string]
	cache  *ui.Signal[string]
}

func newPricingRow(key, model string, p llmconfig.ModelPricing) *pricingRow {
	num := func(v float64) *ui.Signal[string] {
		return ui.NewSignal(strconv.FormatFloat(v, 'f', -1, 64))
	}
	return &pricingRow{
		key:    key,
		model:  ui.NewSignal(model),
		input:  num(p.InputPer1M),
		output: num(p.OutputPer1M),
		cache:  num(p.CacheReadPer1M),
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
	ai.pricing.Set(rows)
	ai.pricingAt = len(rows)
}

func (ai *settingsAI) addPricingRow() {
	rows := append(ai.pricing.Peek(), newPricingRow("p"+strconv.Itoa(ai.pricingAt), "", llmconfig.ModelPricing{}))
	ai.pricingAt++
	ai.pricing.Set(rows)
}

func (ai *settingsAI) removePricingRow(remove *pricingRow) {
	out := make([]*pricingRow, 0, len(ai.pricing.Peek()))
	for _, r := range ai.pricing.Peek() {
		if r != remove {
			out = append(out, r)
		}
	}
	ai.pricing.Set(out)
}

func priceValue(sig *ui.Signal[string]) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(sig.Peek()), 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func (ai *settingsAI) savePricing() {
	svc := ai.sw.app.deps.AgentSettings
	if svc == nil {
		return
	}
	next := ai.runtime
	next.Pricing = map[string]llmconfig.ModelPricing{}
	for _, r := range ai.pricing.Peek() {
		model := strings.TrimSpace(r.model.Peek())
		if model == "" {
			continue
		}
		next.Pricing[model] = llmconfig.ModelPricing{
			InputPer1M: priceValue(r.input), OutputPer1M: priceValue(r.output),
			CacheReadPer1M: priceValue(r.cache),
		}
	}
	ai.status.Set(bridge.Tr("common.saving"))
	go func() {
		err := svc.SetAgentSettings(context.Background(), next)
		ai.sw.post(func() {
			if err != nil {
				ai.status.Set(tr("settings.ai.saveFailed", "error", err.Error()))
				return
			}
			ai.runtime = next
			ai.status.Set(bridge.Tr("agent.settings.pricing.saved"))
		})
	}()
}

// pricingSection draws the per-model price table used for cost estimates.
func (ai *settingsAI) pricingSection() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("agent.settings.pricing.title")).Style(settingsTitle)
		ui.Text(bridge.Tr("agent.settings.pricing.hint")).Style(settingsHint)
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("agent.settings.pricing.model")).Style(priceCol)
			ui.Text(bridge.Tr("agent.settings.pricing.input")).Style(priceNum)
			ui.Text(bridge.Tr("agent.settings.pricing.output")).Style(priceNum)
			ui.Text(bridge.Tr("agent.settings.pricing.cacheRead")).Style(priceNum)
			ui.Text(bridge.Tr("agent.settings.pricing.perMillion")).Style(settingsHint)
		})
		ui.For(ai.pricing, func(r *pricingRow) string { return r.key }, func(r *pricingRow) {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(r.model).Placeholder(bridge.Tr("agent.settings.pricing.modelPlaceholder")).
					Style(priceCol, s.Height(24), s.FontSize(11))
				ui.TextInput(r.input).Style(priceNum, s.Height(24), s.FontSize(11))
				ui.TextInput(r.output).Style(priceNum, s.Height(24), s.FontSize(11))
				ui.TextInput(r.cache).Style(priceNum, s.Height(24), s.FontSize(11))
				ui.Box().Style(iconButton, s.Width(20), s.Height(20)).Role(ui.RoleButton).Focusable().
					Label(bridge.Tr("agent.settings.pricing.remove")).
					OnClick(func() { ai.removePricingRow(r) }).Children(func() {
					ui.Icon(icons.close).Style(s.Width(10), s.Height(10))
				})
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return len(ai.pricing.Get()) == 0 }, func() {
				ui.Text(bridge.Tr("agent.settings.pricing.empty")).Style(settingsHint)
			}, func() {})
			ui.Box().Style(s.Grow(1))
			ui.Button(bridge.Tr("agent.settings.pricing.addRow")).Style(s.Height(24), s.FontSize(11)).
				OnClick(ai.addPricingRow)
			ui.Button(bridge.Tr("common.save")).Style(s.Height(24), s.FontSize(11)).
				OnClick(ai.savePricing)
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
