package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// Keep the disclosure in view when FollowEnd would otherwise jump past
// the beginning of newly expanded SQL, tool output or reasoning.
func disclosure(open *ui.Signal[bool], label string, content func()) ui.Element {
	row := ui.Row().Style(s.MinWidth(0), widgets.Gap(6), widgets.Pad(4, 5), s.Align(s.Center), s.Radius(5), s.Hover(s.Background(widgets.ColorHoverFill))).Role(ui.RoleButton).Focusable().Label(label)
	ui.Watch(open.Get, func(expanded, _ bool) {
		if expanded {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
	})
	row.OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		content()
		ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.NoShrink(true), s.TextColor(widgets.ColorTextSecondary), s.Rotate(func() float32 {
			if open.Get() {
				return 0
			}
			return -90
		}))
	})
	return row
}

func activityBody(open *ui.Signal[bool], body func()) {
	ui.Show(open.Get, func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), widgets.Gap(5), widgets.Pad(4, 10), s.BorderWidth(0, 0, 0, 2), s.BorderColor(widgets.ColorSeparator)).Children(body)
	}, func() {})
}

func (w *AgentPanel) thinkingBlock(open *ui.Signal[bool], text func() string, live bool) {
	ui.Column().Style(widgets.Gap(4)).Children(func() {
		disclosure(open, locales.AgentThoughts(), func() {
			active := func() bool {
				return live && w.Running.Get() && w.live.Get() == "" && !w.awaitingDecision() && !w.toolRunning()
			}
			ui.Show(active, func() { ui.Spinner().Style(s.Width(12), s.Height(12)) }, func() {
				ui.Icon(widgets.Icons.WandSparkles).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorTextSecondary))
			})
			ui.Text(func() string {
				if active() {
					return locales.AgentThinking()
				}
				return locales.AgentThoughts()
			}).Style(widgets.Fs(11.5), s.TextColor(widgets.ColorTextSecondary))
		})
		activityBody(open, func() {
			body := func() {
				ui.Text(text).Style(widgets.Fs(12), s.LineHeight(1.55), s.TextColor(widgets.ColorTextSecondary)).Selectable()
			}
			if live {
				ui.ScrollView().ScrollbarStyle(agentScrollStyle).FollowEnd().
					Style(s.Width(s.Fill), s.Height(func() float32 { return ui.Current().Theme().Rem(6 * 12 * 1.55 / 13) })).Children(body)
			} else {
				body()
			}
		})
	})
}

func (w *AgentPanel) toolRunning() bool {
	for _, step := range w.ToolSteps.Get() {
		if step.running {
			return true
		}
	}
	return false
}

func (w *AgentPanel) copySQLButton(sql string) {
	w.headerButton(widgets.Icons.Copy, locales.AgentToolCopySql(), func() {
		ui.Current().Clipboard().SetText(sql)
		core.Toast(w.App, locales.CommonCopied())
	}).Style(s.Width(20), s.Height(20))
}

func (w *AgentPanel) toolCard(id, name, summary, args, result string, isError, running bool, tables []AgentResult) {
	isSQL := name == "run_sql"
	open := w.toolOpenFor(id, isSQL)
	if name == "" {
		name = locales.AgentTool()
	}
	sql := toolSQL(args)
	if running {
		summary = locales.AgentToolRunning()
	} else if isError && summary == "" {
		summary = locales.AgentToolFailed()
	} else if !isError && len(tables) > 0 {
		// Summarize the grid without repeating the model's raw JSON rows.
		count, truncated := 0, false
		for _, table := range tables {
			count += len(table.Rows)
			truncated = truncated || table.Truncated
		}
		summary = locales.AgentResultRows(fmt.Sprint(count))
		if truncated {
			summary += " · " + locales.AgentTruncated()
		}
	}
	var affected struct {
		Rows *int64 `json:"rowsAffected"`
	}
	if isSQL && !running && !isError && len(tables) == 0 && json.Unmarshal([]byte(result), &affected) == nil && affected.Rows != nil {
		summary = locales.AgentRowsAffected(fmt.Sprint(*affected.Rows))
	}
	ui.Column().Style(s.MinWidth(0), s.Width(s.Fill), widgets.Gap(4), widgets.Pad(4, 6), s.Radius(7), s.Background(widgets.ColorChrome)).Children(func() {
		ui.Row().Style(widgets.Gap(3), s.Align(s.Center)).Children(func() {
			header := func() {
				color := widgets.ColorTextSecondary
				switch {
				case running:
					ui.Spinner().Style(s.Width(12), s.Height(12))
				case isError:
					color = widgets.ColorDanger
					ui.Icon(widgets.Icons.Alert).Style(s.Width(13), s.Height(13), s.TextColor(color))
				default:
					ui.Icon(widgets.Icons.Check).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorSuccess))
				}
				ui.Text(name).Style(widgets.Fs(11.5), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary), s.MinWidth(0), s.MaxWidth(s.Percent(48)), s.SingleLine(true)).TooltipTruncated()
				ui.Text(summary).Style(widgets.Fs(11), s.TextColor(color), s.MinWidth(0), s.Grow(1), s.SingleLine(true)).TooltipTruncated()
			}
			if args != "" || result != "" || len(tables) > 0 {
				disclosure(open, name, header).Style(s.Grow(1))
			} else {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), widgets.Gap(6), widgets.Pad(4, 5), s.Align(s.Center)).Children(header)
			}
			if sql != "" {
				w.copySQLButton(sql)
			}
		})
		if isSQL {
			ui.Show(open.Get, func() {
				w.sqlResultBody(sql, args, result, tables, isError, affected.Rows != nil)
			}, func() {})
			return
		}
		activityBody(open, func() {
			if args != "" {
				var fields map[string]json.RawMessage
				if sql != "" && json.Unmarshal([]byte(args), &fields) == nil && len(fields) == 1 {
					ui.Text("SQL").Style(agentHint)
					ui.Text(sql).Style(agentMono).Selectable()
				} else {
					ui.Text(locales.AgentArguments()).Style(agentHint)
					ui.Text(prettyJSON(args)).Style(agentMono).Selectable()
				}
			}
			if result != "" {
				ui.Text(locales.AgentOutput()).Style(agentHint)
				ui.Text(truncateText(result, 6000)).Style(agentMono).Selectable()
			}
			for _, table := range tables {
				w.resultTable(table)
			}
		})
	})
}

// Show the table or affected row count first. Keep the raw model payload
// and additional call parameters available without repeating rows inline.
func (w *AgentPanel) sqlResultBody(sql, args, result string, tables []AgentResult, isError, hasAffected bool) {
	ui.Column().Style(s.MinWidth(0), widgets.Gap(6), widgets.Pad(0, 0, 3, 0)).Children(func() {
		if sql != "" {
			ui.Text(sql).Style(agentMono, widgets.Pad(2, 5), s.TextColor(widgets.ColorTextPrimary), s.MaxLines(3)).Selectable().TooltipTruncated()
		}
		for _, table := range tables {
			w.resultTable(table)
		}
		rawDetails := result != "" && !isError && (len(tables) > 0 || hasAffected)
		if result != "" && !rawDetails {
			color := widgets.ColorTextSecondary
			if isError {
				color = widgets.ColorDanger
			}
			ui.Text(truncateText(result, 6000)).Style(agentMono, widgets.Pad(2, 5), s.TextColor(color)).Selectable()
		}
		var fields map[string]json.RawMessage
		extraArgs := args != "" && (sql == "" || json.Unmarshal([]byte(args), &fields) != nil || len(fields) > 1)
		if extraArgs || rawDetails {
			details := ui.NewSignal(false)
			disclosure(details, locales.AgentDetails(), func() { ui.Text(locales.AgentDetails()).Style(agentHint) })
			activityBody(details, func() {
				if extraArgs {
					ui.Text(prettyJSON(args)).Style(agentMono).Selectable()
				}
				if rawDetails {
					ui.Text(truncateText(result, 6000)).Style(agentMono).Selectable()
				}
			})
		}
	})
}

func (w *AgentPanel) cardRow(c AgentCard) {
	plan := c.Kind == "plan"
	pending := c.Status == ""
	title, preview := locales.AgentApproval(), c.Sql
	if plan {
		title, preview = locales.AgentPlan(), c.goal
	}
	open := ui.NewSignal(false)
	border := widgets.ColorSeparator
	if pending && c.Warning != "" {
		border = widgets.ColorDanger.Alpha(.5)
	}
	ui.Column().Style(agentCardStyle, widgets.Pad(8, 10), widgets.Gap(5), s.Width(s.Fill), s.MinWidth(0), s.BorderColor(border)).Children(func() {
		ui.Row().Style(s.Align(s.Center), widgets.Gap(6)).Children(func() {
			if pending {
				ui.Text(title).Style(agentCardTitle)
			} else {
				w.cardStatusLine(c)
			}
			if plan {
				ui.Text(locales.AgentStatementCount(fmt.Sprint(len(c.statements)))).Style(agentHint, s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			} else if pending && c.Verb != "" {
				ui.Text(strings.ToUpper(c.Verb)).Style(widgets.Fs(10), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextSecondary), widgets.Pad(2, 5), s.Radius(4), s.Background(widgets.ColorHoverFill), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			}
			ui.Box().Style(s.Grow(1))
			disclosure(open, locales.AgentDetails(), func() { ui.Text(locales.AgentDetails()).Style(widgets.Fs(11), s.TextColor(widgets.ColorAccent)) })
		})
		ui.Show(open.Get, func() {
			if plan {
				ui.Text(c.goal).Style(agentText).Selectable()
				for _, stmt := range c.statements {
					ui.Text(stmt).Style(agentMono).Selectable()
				}
			} else {
				ui.Row().Style(s.Align(s.Center), widgets.Gap(4)).Children(func() {
					ui.Text(c.Class).Style(agentHint, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					w.copySQLButton(c.Sql)
				})
				ui.Text(c.Sql).Style(agentMono, s.TextColor(widgets.ColorTextPrimary)).Selectable()
				if c.explain != "" {
					ui.Text(locales.AgentExecutionPlan()).Style(agentHint)
					ui.Text(c.explain).Style(agentMono).Selectable()
				}
			}
		}, func() {
			if plan {
				ui.Text(preview).Style(agentText, s.MaxLines(2)).Selectable()
			} else {
				ui.Text(strings.TrimSpace(preview)).Style(agentMono, s.TextColor(widgets.ColorTextPrimary), s.MaxLines(2)).Selectable()
			}
		})
		if c.impact != "" {
			ui.Text(c.impact).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
		}
		if c.Warning != "" {
			warning := c.Warning
			if warning == "no-where-clause" {
				warning = locales.AgentWarnNoWhere()
			}
			ui.Text(warning).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.LineHeight(1.35))
		}
		if !pending {
			return
		}
		reason := w.reasonFor(c.Id)
		showReason := ui.NewSignal(reason.Peek() != "")
		if !plan {
			ui.Show(showReason.Get, func() {
				ui.TextInput(reason).Placeholder(locales.AgentReasonPlaceholder()).Label(locales.AgentReasonPlaceholder()).AutoFocus().Style(s.Width(s.Fill), s.Height(24), widgets.Fs(11))
			}, func() {})

		}
		ui.Row().Style(widgets.Gap(6), s.Align(s.Center), s.Justify(s.End), s.Wrap(true)).Children(func() {
			if !plan {
				w.headerButton(widgets.Icons.Pencil, locales.AgentAddReason(), func() { showReason.Set(!showReason.Peek() || reason.Peek() != "") })
				ui.Box().Style(s.Grow(1))
			}
			ui.Button(locales.AgentReject()).OnClick(func() { w.Decide(c, false, "", strings.TrimSpace(reason.Peek())) })
			approve := locales.AgentApproveOnce()
			if plan {
				approve = locales.AgentApprovePlan()
			}
			ui.PrimaryButton(approve).OnClick(func() { w.Decide(c, true, "once", "") })
		})
	})
}
