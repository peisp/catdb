package agent

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

func (w *AgentPanel) modePicker() {
	parts := ui.SegmentedBase(w.Mode)
	parts.Group.Label(locales.AgentModeLabel()).
		Disabled(func() bool { return w.busy() || w.connection().ID == "" }).
		Style(s.Direction(s.Horizontal), s.NoShrink(true), widgets.Pad(2), widgets.Gap(1), s.Radius(7), s.Background(widgets.ColorChrome)).
		OnChange(w.modeChanged).Children(func() {
		for _, option := range []struct {
			label, hint string
			icon        *ui.SVG
		}{
			{locales.AgentModeAsk(), locales.AgentAskHint(), widgets.Icons.Agent},
			{locales.AgentModeAgent(), locales.AgentExecuteHint(), widgets.Icons.WandSparkles},
		} {
			parts.Segment().Label(option.label).Tooltip(option.hint).
				Style(s.Direction(s.Horizontal), s.Align(s.Center), widgets.Pad(5, 7), widgets.Gap(4), s.Radius(5),
					s.TextColor(widgets.ColorTextSecondary), s.Hover(s.Background(widgets.ColorHoverFill)),
					s.Checked(s.Background(widgets.ColorAccent), s.TextColor(widgets.ColorTextOnAccent))).Children(func() {
				ui.Icon(option.icon).Style(s.Width(12), s.Height(12))
				ui.Text(option.label).Style(widgets.Fs(11), s.FontWeight(s.Medium), s.NoWrap(true))
			})
		}
	})
}

func (w *AgentPanel) tablePicker() {
	anchor := ui.Box().Style(widgets.IconButton, s.Width(26), s.Height(26), s.Radius(6)).Role(ui.RoleButton).Focusable().Label(locales.AgentMention()).Tooltip(locales.AgentMentionHint()).
		Disabled(func() bool { return w.connection().ID == "" || w.TxStmts.Get() != nil }).OnClick(func() {
		w.atOpen.Set(false)
		w.tableOpen.Set(true)
		if !w.tablesLoaded && len(w.MenuTables.Peek()) == 0 {
			w.loadMentionTables()
		}
	}).Children(func() {
		ui.Text("@").Style(widgets.Fs(17), s.FontWeight(s.Medium), s.TextColor(widgets.ColorTextSecondary))
	})
	ui.Popover(anchor, w.tableOpen, func(panel ui.Element) {
		widgets.SearchChoices(panel, widgets.ChoiceList{
			Search: locales.AgentSearchTables(), Loading: w.tablesLoading, Empty: locales.AgentMentionEmpty(), Names: w.MenuTables.Get,
			Checked: func(name string) bool { return slices.Contains(w.Mentions.Get(), name) },
			Choose:  w.toggleTable,
		})
		ui.Row().Style(s.Align(s.Center), widgets.Gap(8)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%s  %d / 8", locales.AgentMention(), len(w.Mentions.Get())) }).Style(widgets.Fs(12), s.Grow(1), s.TextColor(widgets.ColorTextSecondary))
			ui.Button(locales.AgentDone()).OnClick(func() {
				w.tableOpen.Set(false)
				if input := w.composerInput; input != nil {
					input.Focus()
				}
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6})
}

func (w *AgentPanel) clearAttachments() {
	if names := w.Mentions.Peek(); len(names) > 0 {
		w.Composer.Set(unmarkTables(w.Composer.Peek(), names))
		w.Mentions.Set(nil)
	}
}
