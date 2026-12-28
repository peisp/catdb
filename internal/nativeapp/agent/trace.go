package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/llm"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

type traceEvent struct {
	line    int
	kind    string
	at      string
	summary string
	failed  bool
	raw     string
	request string
}

func parseTrace(raw string) []traceEvent {
	var events []traceEvent
	for line := range strings.SplitSeq(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		event := traceEvent{line: len(events) + 1, kind: "JSONL", raw: line}
		var record struct {
			Time string                     `json:"t"`
			Kind string                     `json:"kind"`
			Data map[string]json.RawMessage `json:"data"`
		}
		if json.Unmarshal([]byte(line), &record) == nil && record.Kind != "" {
			event.kind = record.Kind
			if at, err := time.Parse(time.RFC3339Nano, record.Time); err == nil {
				event.at = at.Local().Format("15:04:05")
			}
			event.request = string(record.Data["req"])
			event.summary, event.failed = traceSummary(record.Kind, record.Data)
		}
		event.failed = event.failed || event.kind == "error"
		events = append(events, event)
	}
	return events
}

func traceSummary(kind string, data map[string]json.RawMessage) (string, bool) {
	var summary string
	for _, key := range []string{"error", "name", "goal", "verb", "text", "stopReason", "summary"} {
		if json.Unmarshal(data[key], &summary) == nil && summary != "" {
			break
		}
	}
	switch kind {
	case "request":
		var req struct {
			Model    string
			Messages []json.RawMessage
		}
		if json.Unmarshal(data["req"], &req) == nil {
			summary = req.Model
			if string(data["purpose"]) == `"compact-summary"` {
				summary = locales.AgentCompact() + " · " + summary
			}
			if req.Messages != nil {
				summary += " · " + locales.AgentTraceMessages(strconv.Itoa(len(req.Messages)))
			}
			if est := data["estTokens"]; len(est) > 0 {
				summary += " · ~" + locales.AgentTokensTotal(string(est))
			}
		}
	case "response":
		var usage llm.Usage
		if len(data["error"]) == 0 && json.Unmarshal(data["usage"], &usage) == nil {
			in := usage.InputTokens + usage.CacheReadTokens + usage.CacheWriteTokens
			summary = locales.AgentUsage(strconv.Itoa(in), strconv.Itoa(usage.OutputTokens))
		}
	case "approval", "plan":
		switch string(data["approved"]) {
		case "true":
			summary = locales.AgentApproved() + " · " + summary
		case "false":
			summary = locales.AgentRejected() + " · " + summary
		}
	case "compact":
		summary = locales.AgentTraceMessages(string(data["foldedCount"])) + " · " + string(data["before"]) + " → " + string(data["after"])
	case "edit":
		summary = "seq ≥ " + string(data["fromSeq"])
	case "repair":
		summary = string(data["missing"])
	}
	// Keep timeline rows short while leaving the full payload available in details.
	summary, _, _ = strings.Cut(summary, "\n")
	summary = tracePreview(summary, 160)
	if duration := data["durationMs"]; len(duration) > 0 {
		if summary != "" {
			summary += " · "
		}
		summary += string(duration) + " ms"
	}
	return summary, len(data["error"]) > 0 || string(data["isError"]) == "true" || string(data["approved"]) == "false"
}

func tracePreview(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

func (w *AgentPanel) traceDialog() {
	service := w.App.Deps.Traces
	if service == nil {
		return
	}
	ui.DialogFor(w.traceOpen, func(_ bool, panel ui.Element) {
		window := ui.Current()
		size := window.Size()
		panel.Style(s.Width(func() float32 { return min(1060, max(0, size.Get().Width-48)) }))
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)

		sessions := ui.NewSignalFunc([]services.TraceSession(nil), slices.Equal)
		sessionID := ui.NewSignal("")
		raw := ui.NewSignal("")
		events := ui.NewSignalFunc([]traceEvent(nil), slices.Equal)
		selected := ui.NewSignal(0)
		busy := ui.NewSignal(false)
		confirmClear := ui.NewSignal(false)
		status := ui.NewSignal("")
		detail := ui.NewMemo(func() traceEvent {
			id := selected.Get()
			list := events.Get()
			if id < 1 || id > len(list) {
				return traceEvent{}
			}
			return list[id-1]
		})
		load := func(id string, refresh, clear bool) {
			busy.Set(true)
			status.Set("")
			known := sessions.Peek()
			go func() {
				var err error
				if clear {
					err = service.ClearTraces(ctx)
				}
				if refresh {
					latest, listErr := service.ListTraceSessions(ctx)
					if err == nil {
						err = listErr
					}
					if listErr == nil {
						known = latest
					}
				}
				if !slices.ContainsFunc(known, func(session services.TraceSession) bool { return session.SessionID == id }) {
					id = ""
					if len(known) > 0 {
						id = known[0].SessionID
					}
				}
				var contents string
				if id != "" {
					var readErr error
					contents, readErr = service.GetTrace(ctx, id)
					if err == nil {
						err = readErr
					}
				}
				list := parseTrace(contents)
				window.Post(func() {
					if ctx.Err() != nil {
						return
					}
					sessions.Set(known)
					raw.Set(contents)
					events.Set(list)
					if id != sessionID.Peek() || selected.Peek() > len(list) || clear {
						selected.Set(min(1, len(list)))
					}
					sessionID.Set(id)
					busy.Set(false)
					if err != nil {
						status.Set(err.Error())
					} else if clear {
						status.Set(locales.AgentTraceCleared())
					}
				})
			}()
		}
		load(w.CurrentID.Peek(), true, false)

		sessionLabel := func() string {
			for _, session := range sessions.Get() {
				if session.SessionID == sessionID.Get() {
					return traceSessionTitle(session)
				}
			}
			return locales.AgentTraceNoSessions()
		}
		copyText := func(text string) {
			window.WriteClipboardThen(text, func(err error) {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					status.Set(err.Error())
					return
				}
				status.Set(locales.AgentTraceCopied())
			})
		}

		ui.Column().Style(widgets.Gap(10), s.MinWidth(0)).Children(func() {
			ui.Row().Style(widgets.Gap(14), s.Align(s.Center)).Children(func() {
				ui.Text(locales.AgentTraceTitle()).Style(widgets.Fs(16), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary), s.NoShrink(true))
				ui.Text(locales.AgentTraceHint()).Style(widgets.WelcomeHint, s.MinWidth(0))
			})
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(sessionLabel).Label(locales.AgentTraceSessions()).Tooltip(sessionLabel).
					Style(s.Grow(1), s.MinWidth(0)).
					Disabled(func() bool { return busy.Get() || len(sessions.Get()) == 0 }).
					Menu(func(m *ui.Menu) {
						for _, session := range sessions.Peek() {
							label := traceSessionTitle(session)
							if session.Size > 0 {
								label += fmt.Sprintf(" · %.1f KiB", float64(session.Size)/1024)
							}
							if !session.UpdatedAt.IsZero() {
								label += " · " + session.UpdatedAt.Local().Format("2006-01-02 15:04")
							}
							m.Item(label).Checked(session.SessionID == sessionID.Peek()).
								OnClick(func() { load(session.SessionID, false, false) })
						}
					})
				ui.Button(locales.AgentTraceRefresh()).Disabled(busy).
					OnClick(func() { load(sessionID.Peek(), true, false) })
			})
			ui.Row().Style(s.Height(func() float32 { return min(660, max(160, size.Get().Height-295)) }), s.MinHeight(0), s.Align(s.Stretch), widgets.Gap(10)).Children(func() {
				ui.Column().Style(s.Width(s.Percent(37)), s.MinWidth(0), widgets.Gap(6)).Children(func() {
					traceTimeline(events, selected)
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), widgets.Gap(6)).Children(func() {
					rawView := ui.NewSignal(false)
					ui.Row().Style(s.Height(28), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							event := detail.Get()
							if event.line == 0 {
								return locales.AgentDetails()
							}
							return fmt.Sprintf("#%d   %s   %s", event.line, traceKind(event.kind), event.at)
						}).Style(agentCardTitle, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						ui.Checkbox(rawView, locales.AgentTraceRaw()).Disabled(func() bool { return detail.Get().line == 0 })
					})
					ui.Show(busy.Get, func() {
						ui.Spinner().Style(s.Width(14), s.Height(14))
					}, func() {
						ui.Show(func() bool { return detail.Get().line != 0 }, func() {
							ui.Dynamic(func() {
								event := detail.Get()
								raw := rawView.Get()
								ui.ScrollView().ScrollbarStyle(agentScrollStyle).
									Style(s.Grow(1), s.MinHeight(0), s.Background(widgets.ColorChrome), s.Radius(6), widgets.Pad(8)).
									Children(func() {
										traceDetails(event, raw)
									})
							})
							ui.Row().Style(widgets.Gap(8), s.Wrap(true)).Children(func() {
								ui.Button(locales.AgentTraceCopyEvent()).OnClick(func() { copyText(prettyTrace(detail.Get().raw)) })
								ui.Show(func() bool { return len(detail.Get().request) > 0 }, func() {
									ui.Button(locales.AgentTraceCopyRequest()).OnClick(func() { copyText(prettyTrace(detail.Get().request)) })
								}, func() {})
							})
						}, func() {
							ui.Text(func() string {
								if len(events.Get()) == 0 {
									return locales.AgentTraceEmpty()
								}
								return locales.AgentTracePickEvent()
							}).Style(widgets.WelcomeHint)
						})
					})
				})
			})
			ui.Show(func() bool { return status.Get() != "" }, func() {
				ui.Text(status).Style(widgets.WelcomeHint).Selectable()
			}, func() {})
			ui.Show(confirmClear.Get, func() {
				ui.Text(locales.AgentTraceClearConfirm()).Style(widgets.WelcomeHint)
				ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(locales.CommonCancel()).OnClick(func() { confirmClear.Set(false) })
					ui.Button(locales.AgentTraceClear()).Style(s.TextColor(widgets.ColorDanger)).OnClick(func() {
						confirmClear.Set(false)
						load("", true, true)
					})
				})
			}, func() {
				ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(locales.AgentTraceClear()).Style(s.TextColor(widgets.ColorDanger)).Disabled(func() bool { return busy.Get() || len(sessions.Get()) == 0 }).
						OnClick(func() { confirmClear.Set(true) })
					ui.Box().Style(s.Grow(1))
					ui.Button(locales.AgentTraceCopy()).Disabled(func() bool { return busy.Get() || raw.Get() == "" }).
						OnClick(func() { copyText(raw.Peek()) })
					ui.PrimaryButton(locales.CommonClose()).OnClick(func() { w.traceOpen.Set(false) })
				})
			})
		})
	})
}

func traceSessionTitle(session services.TraceSession) string {
	if session.Title != "" {
		return session.Title
	}
	return session.SessionID
}

func traceEventRow(event traceEvent, row ui.ListRow) {
	selected := s.When(row.Selected, s.TextColor(widgets.ColorTextOnAccent))
	ui.Column().Style(s.Width(s.Fill), widgets.Pad(7, 10), widgets.Gap(3)).Children(func() {
		ui.Row().Style(s.Align(s.Center), widgets.Gap(6)).Children(func() {
			ui.Text(fmt.Sprintf("%02d", event.line)).Style(agentMono, selected)
			title := ui.Text(traceKind(event.kind)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), agentCardTitle)
			if event.failed {
				title.Style(s.TextColor(widgets.ColorDanger))
				ui.Text("!").Style(agentCardTitle, s.TextColor(widgets.ColorDanger), selected)
			} else if event.kind == "request" || event.kind == "response" {
				title.Style(s.TextColor(widgets.ColorAccent))
			} else if event.kind == "tool" || event.kind == "done" {
				title.Style(s.TextColor(widgets.ColorSuccess))
			}
			title.Style(selected)
			ui.Text(event.at).Style(agentMono, s.NoShrink(true), selected)
		})
		ui.Text(event.summary).Style(widgets.WelcomeHint, s.SingleLine(true), selected).TooltipTruncated()
	})
}

func prettyTrace(raw string) string {
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(raw), "", "  "); err != nil {
		return raw
	}
	return out.String()
}

func traceKind(kind string) string {
	switch kind {
	case "user":
		return locales.AgentTraceUser()
	case "request":
		return locales.AgentTraceRequest()
	case "response":
		return locales.AgentTraceResponse()
	case "tool":
		return locales.AgentTool()
	case "approval":
		return locales.AgentTraceApproval()
	case "plan":
		return locales.AgentPlan()
	case "compact":
		return locales.AgentCompacted()
	case "repair":
		return locales.AgentTraceRepair()
	case "edit":
		return locales.AgentTraceEdit()
	case "done":
		return locales.AgentDone()
	case "error":
		return locales.AgentTraceError()
	default:
		return kind
	}
}

func traceTimeline(events *ui.Signal[[]traceEvent], selected *ui.Signal[int]) {
	var list *ui.ListElement[traceEvent, int]
	issues := ui.NewMemo(func() int {
		n := 0
		for _, event := range events.Get() {
			if event.failed {
				n++
			}
		}
		return n
	})
	ui.Row().Style(s.Height(28), s.Align(s.Center), widgets.Gap(6)).Children(func() {
		ui.Text(func() string {
			return fmt.Sprintf("%s · %d", locales.AgentTraceTimeline(), len(events.Get()))
		}).Style(agentCardTitle, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Show(func() bool { return issues.Get() > 0 }, func() {
			ui.Button(func() string { return locales.AgentTraceIssues(strconv.Itoa(issues.Get())) }).
				Style(s.TextColor(widgets.ColorDanger), widgets.Fs(11), s.Height(24)).
				OnClick(func() {
					rows := events.Peek()
					for offset := range rows {
						idx := (selected.Peek() + offset) % len(rows)
						if rows[idx].failed {
							selected.Set(rows[idx].line)
							list.ScrollTo(idx, s.Center)
							return
						}
					}
				})
		}, func() {})
	})
	list = ui.List(events, func(event traceEvent) int { return event.line }, traceEventRow)
	list.Select(selected).RowHeight(52).RowLabel(func(event traceEvent) string { return traceKind(event.kind) + " " + event.summary }).
		Style(s.Grow(1), s.MinHeight(0), s.Background(widgets.ColorChrome), s.Radius(6))
}
