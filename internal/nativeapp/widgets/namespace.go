package widgets

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/locales"
)

// NamespacePicker leaves metadata loading and persistence to the active
// query tab or conversation. The empty value can be a selectable default.
type NamespacePicker struct {
	Value                 *ui.Signal[string]
	Names                 func() []string
	Schema, DefaultOption bool
	Disabled              func() bool
	Loading               *ui.Signal[bool]
	Load                  func()
	Choose                func(string)
}

// NamespaceSelect provides the same searchable database and schema controls
// in the query toolbar and the Agent drawer.
func NamespaceSelect(p NamespacePicker) {
	label, fallback, search := locales.WorkspaceNamespace(), locales.WorkspaceDefaultDb(), locales.AgentSearchDB()
	width := float32(150)
	if p.Schema {
		label, fallback, search = locales.WorkspaceSchema(), locales.WorkspaceDefaultSchema(), locales.AgentSearchSchema()
		width = 130
	}
	open := ui.NewSignal(false)
	display := func(name string) string {
		if name == "" {
			return fallback
		}
		return name
	}
	current := func() string { return display(p.Value.Get()) }
	toggle := func() {
		open.Set(!open.Peek())
		if open.Peek() && p.Load != nil {
			p.Load()
		}
	}
	anchor := ui.Row().Style(s.Width(width), s.MinWidth(60), s.Height(22), Pad(0, 8), Gap(4), s.Align(s.Center),
		s.Background(ColorChrome), s.BorderWidth(1), s.BorderColor(ColorSeparator), s.Radius(6),
		s.Hover(s.Background(ColorHoverFill)), s.When(open.Get, s.BorderColor(ColorAccent)), s.Disabled(s.Opacity(.5))).
		Role(ui.RoleButton).Focusable().Label(label).Tooltip(current).Disabled(p.Disabled).OnClick(toggle).
		OnKey(func(e ui.KeyEvent) bool {
			if e.Mods == 0 && (e.Key == ui.KeyUp || e.Key == ui.KeyDown) {
				toggle()
				return true
			}
			return false
		}).Children(func() {
		ui.Text(current).Style(Fs(11), s.Grow(1), s.MinWidth(0), s.TextColor(ColorTextPrimary), s.SingleLine(true))
		ui.Icon(Icons.ChevronDown).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(ColorTextSecondary))
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		names := func() []string {
			if p.DefaultOption {
				return append([]string{""}, p.Names()...)
			}
			return p.Names()
		}
		SearchChoices(panel, ChoiceList{
			Search: search, Loading: p.Loading, Empty: locales.AgentNoResults(), Names: names, Display: display, Selected: p.Value,
			Choose: func(name string) {
				if !p.Disabled() && name != p.Value.Peek() {
					p.Choose(name)
				}
				open.Set(false)
			},
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
}

// ChoiceList supports a single selection or a checked set of table references.
type ChoiceList struct {
	Search, Empty string
	Loading       *ui.Signal[bool]
	Names         func() []string
	Display       func(string) string
	Selected      *ui.Signal[string]
	Checked       func(string) bool
	Choose        func(string)
	// Checklists render native checkboxes and expose the current search results
	// to bulk actions. The callback runs once, below the virtualized list.
	ChecklistFooter func(matches func() []string, focus func())
}

// SearchChoices keeps keyboard focus in the filter and virtualizes long catalogs.
func SearchChoices(panel ui.Element, choices ChoiceList) {
	display := choices.Display
	if display == nil {
		display = func(name string) string { return name }
	}
	checked := choices.Checked
	if choices.Selected != nil {
		checked = func(name string) bool { return choices.Selected.Get() == name }
	}
	loading := func() bool { return choices.Loading != nil && choices.Loading.Get() }
	panel.Style(s.Width(256), Pad(8), Gap(6))
	if choices.ChecklistFooter != nil {
		panel.Style(s.Width(304), Pad(10), Gap(8))
	}
	filter := ui.NewSignal("")
	index := ui.NewSignal(0)
	matches := func() []string {
		if loading() {
			return nil
		}
		query := strings.ToLower(strings.TrimSpace(filter.Get()))
		all := choices.Names()
		if query == "" {
			return all
		}
		var out []string
		for _, name := range all {
			if strings.Contains(strings.ToLower(display(name)), query) {
				out = append(out, name)
			}
		}
		return out
	}
	var input *ui.TextInputElement
	var listHeight float32
	if choices.ChecklistFooter != nil {
		// The list, empty state and both bulk actions share one search.
		matches = ui.NewMemoFunc(matches, slices.Equal[[]string]).Get
		input = SearchField(filter, choices.Search, choices.Search, s.Width(s.Fill), s.Height(28))
		// Keep the footer in place as the user narrows the list.
		listHeight = float32(min(7, len(choices.Names())) * 28)
	} else {
		input = ui.TextInput(filter).Search()
		input.Placeholder(choices.Search).Label(choices.Search).Style(s.Width(s.Fill))
	}
	input.Focus()
	ui.Show(loading, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) }, func() {
		ui.Show(func() bool { return len(matches()) == 0 }, func() {
			ui.Text(func() string {
				if len(choices.Names()) == 0 {
					return choices.Empty
				}
				return locales.AgentNoResults()
			}).Style(Pad(8), Fs(12), s.MinHeight(listHeight), s.TextColor(ColorTextSecondary))
		}, func() {})
	})
	list := ui.List(matches, func(name string) string { return name }, func(name string, r ui.ListRow) {
		row := s.Of(s.Width(s.Fill), s.Height(28), s.Align(s.Center), Pad(0, 8), Gap(6), s.Radius(5),
			s.When(func() bool { return r.Index() == index.Get() }, s.Background(ColorAccentSoft)), s.Hover(s.Background(ColorHoverFill)))
		choose := func() { index.Set(r.Index()); input.Focus(); choices.Choose(name) }
		if choices.ChecklistFooter != nil {
			on := ui.NewSignal(checked(name))
			ui.Effect(func() { on.Set(checked(name)) })
			ui.Checkbox(on, "").Style(row, Gap(8)).Label(display(name)).OnChange(choose).Children(func() {
				ui.Text(display(name)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), Fs(12)).TooltipTruncated()
			})
			return
		}
		ui.Row().Style(row).Role(ui.RoleButton).Label(display(name)).OnClick(choose).Children(func() {
			ui.Text(display(name)).Style(s.Grow(1), s.SingleLine(true), Fs(12)).TooltipTruncated()
			ui.Show(func() bool { return checked(name) }, func() {
				ui.Icon(Icons.Check).Style(s.Width(14), s.Height(14), s.TextColor(ColorAccent))
			}, func() {})
		})
	}).RowHeight(28).Style(s.Width(s.Fill), s.MaxHeight(196))
	if choices.ChecklistFooter != nil {
		list.Style(s.When(func() bool { return len(matches()) > 0 }, s.Height(listHeight)))
		choices.ChecklistFooter(matches, func() { input.Focus() })
	}
	// Resolve the cursor again when an asynchronous catalog arrives.
	type cursor struct {
		query string
		row   int
	}
	ui.Watch(func() cursor {
		c := cursor{query: filter.Get()}
		if c.query == "" && choices.Selected != nil {
			c.row = max(0, slices.Index(matches(), choices.Selected.Get()))
		}
		return c
	}, func(c, _ cursor) {
		index.Set(c.row)
		list.Reveal(c.row, 0, 28)
	})
	input.OnTextKey(func(k ui.TextKey) bool {
		if input.Composing() || k.Mods != 0 {
			return false
		}
		if k.Key != ui.KeyDown && k.Key != ui.KeyUp && k.Key != ui.KeyEnter {
			return false
		}
		items := matches()
		if len(items) == 0 {
			return true
		}
		i := min(index.Peek(), len(items)-1)
		switch k.Key {
		case ui.KeyEnter:
			choices.Choose(items[i])
			return true
		case ui.KeyDown:
			i = (i + 1) % len(items)
		case ui.KeyUp:
			i = (i + len(items) - 1) % len(items)
		}
		index.Set(i)
		list.Reveal(i, 0, 28)
		return true
	})
}
