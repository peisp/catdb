package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

type traceSection struct {
	title, body string
	folded      bool
}

func traceDetails(event traceEvent, raw bool) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), widgets.Gap(8)).Children(func() {
		if raw || event.kind == "JSONL" {
			ui.Text(tracePreview(prettyTrace(event.raw), 200_000)).Style(agentMono, s.TextColor(widgets.ColorTextPrimary)).Selectable()
			return
		}
		if event.summary != "" && event.kind != "user" && event.kind != "error" {
			summary := ui.Text(event.summary).Style(agentCardTitle, widgets.Pad(4, 6)).Selectable()
			if event.failed {
				summary.Style(s.TextColor(widgets.ColorDanger))
			}
		}
		sections := traceSections(event)
		for _, section := range sections {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), widgets.Pad(6), s.Background(widgets.ColorContent), s.Radius(6)).Children(func() {
				open := ui.NewSignal(!section.folded)
				disclosure(open, section.title, func() {
					ui.Text(section.title).Style(agentCardTitle, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				})
				ui.Show(open.Get, func() {
					ui.Text(tracePreview(section.body, 200_000)).Style(agentMono, widgets.Fs(12), widgets.Pad(5), s.TextColor(widgets.ColorTextPrimary)).Selectable()
				}, func() {})
			})
		}
	})
}

func traceValue(v any) string {
	if text, ok := v.(string); ok {
		if strings.HasPrefix(strings.TrimSpace(text), "{") || strings.HasPrefix(strings.TrimSpace(text), "[") {
			return prettyTrace(text)
		}
		return text
	}
	data, _ := json.MarshalIndent(v, "", "  ")
	return string(data)
}

// Only decode the active event. Keep unrecognized fields available even when
// opening a trace written by another version of the agent.
func traceSections(event traceEvent) []traceSection {
	var record struct{ Data map[string]any }
	decoder := json.NewDecoder(strings.NewReader(event.raw))
	decoder.UseNumber()
	if decoder.Decode(&record) != nil || len(record.Data) == 0 {
		return []traceSection{{"JSON", prettyTrace(event.raw), false}}
	}
	data := record.Data
	var sections []traceSection
	take := func(fields map[string]any, key, title string, folded bool) {
		value := fields[key]
		delete(fields, key)
		if value == nil || value == "" {
			return
		}
		if items, ok := value.([]any); ok && len(items) == 0 {
			return
		}
		sections = append(sections, traceSection{title, traceValue(value), folded})
	}
	take(data, "error", locales.AgentTraceError(), false)
	take(data, "warning", locales.AgentTraceWarning(), false)
	take(data, "reason", locales.AgentTraceReason(), false)
	take(data, "text", locales.AgentTraceText(), false)
	take(data, "partialText", locales.AgentTraceText(), false)
	take(data, "goal", locales.AgentTraceGoal(), false)
	take(data, "sql", "SQL", false)
	take(data, "statements", "SQL", false)
	take(data, "args", locales.AgentTraceArgs(), false)
	take(data, "result", locales.AgentTraceResult(), false)
	take(data, "toolCalls", locales.AgentTraceCalls(), false)
	take(data, "summary", locales.AgentTraceSummary(), false)
	take(data, "thinking", locales.AgentThoughts(), true)
	take(data, "usage", locales.AgentTraceUsage(), true)
	if req, ok := data["req"].(map[string]any); ok {
		system, _ := req["System"].(string)
		take(req, "System", locales.AgentTraceSystem(), len(system) > 600)
		if messages, ok := req["Messages"].([]any); ok {
			delete(req, "Messages")
			// Keep the latest input visible above long conversation histories.
			for i := len(messages) - 1; i >= 0; i-- {
				item := messages[i]
				msg, ok := item.(map[string]any)
				if !ok {
					sections = append(sections, traceSection{fmt.Sprintf("#%d", i+1), traceValue(item), true})
					continue
				}
				role, _ := msg["Role"].(string)
				delete(msg, "Role")
				switch role {
				case "user":
					role = locales.AgentYou()
				case "assistant":
					role = locales.AgentAssistant()
				case "tool":
					role = locales.AgentTool()
				}
				text, _ := msg["Text"].(string)
				delete(msg, "Text")
				if result, ok := msg["ToolResult"].(map[string]any); ok {
					if content, ok := result["Content"].(string); ok {
						text += content
						delete(result, "Content")
					}
				}
				for k, v := range msg {
					if v == nil {
						delete(msg, k)
					}
				}
				if len(msg) > 0 {
					text = strings.TrimSpace(text + "\n\n" + traceValue(msg))
				}
				title := fmt.Sprintf("%02d   %s", i+1, role)
				if i < len(messages)-1 {
					preview, _, _ := strings.Cut(text, "\n")
					title += "   ·   " + tracePreview(preview, 100)
				}
				sections = append(sections, traceSection{title, text, i < len(messages)-1})
			}
		}
		take(req, "Tools", locales.AgentTraceTools(), true)
	}
	if len(data) > 0 {
		sections = append(sections, traceSection{locales.AgentTraceMetadata(), traceValue(data), len(sections) > 0})
	}
	return sections
}
