package query

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// The filter bar's WHERE and ORDER BY inputs complete the table's columns
// and the keywords of their clause, so the names are at hand while typing.

const (
	suggColumn = iota
	suggKeyword
)

// The words a WHERE and an ORDER BY clause can be built from, as the old
// FilterBar offered them: operators, single words and the phrases they
// begin. A phrase matches on any of its words, so NOT finds NOT LIKE.
var (
	sqlWhereKeywords = []string{
		"=", "!=", "<", ">", "<=", ">=",
		"LIKE", "NOT LIKE",
		"IN", "NOT IN",
		"IS", "IS NOT", "IS NULL", "IS NOT NULL",
		"NOT", "AND", "OR", "BETWEEN", "NULL",
	}
	sqlOrderKeywords = []string{"ASC", "DESC"}
)

func NewSQLSuggestState() *wtab.SQLSuggestState {
	return &wtab.SQLSuggestState{
		Open:   ui.NewSignal(false),
		Items:  ui.NewSignalFunc[[]wtab.SQLSuggestion](nil, func(a, b []wtab.SQLSuggestion) bool { return slices.Equal(a, b) }),
		Active: ui.NewSignal(0),
	}
}

// sqlFieldBox is the look of a SQL filter field: a surface with a hairline
// and the clear button inside its end.
var sqlFieldBox = s.Of(s.Height(24), s.Padding(0, 6, 0, 8), widgets.Gap(4), s.Align(s.Center),
	s.MinWidth(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6))

// sqlFieldInput is the input inside the field: a box of its own no longer,
// it fills the room the clear button leaves and clips its text there.
var sqlFieldInput = s.Of(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill),
	s.Padding(0), s.BorderWidth(0), s.Radius(0), s.Background(s.Transparent))

// sqlFieldKeyword names the clause inside the field, as the legacy filter
// bar did.
var sqlFieldKeyword = s.Of(widgets.Fs(10), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorAccent),
	s.NoWrap(true), s.NoShrink(true))

// SQLFragmentInput returns the field of a WHERE / ORDER BY snippet: the
// input with its clear button at the end and the suggestions of the table's
// columns and the clause's keywords below it: Up and Down move among them,
// Enter or Tab takes one, Escape closes them. apply runs the filter on
// Enter; clear wipes the snippet and runs it again. The clear button shows
// only while the input holds a value and stays out of reach while the table
// is busy with a filter or a pending edit.
func SQLFragmentInput(a *core.App, t *wtab.TableState, value *ui.Signal[string], order bool, state *wtab.SQLSuggestState, apply, clear func()) ui.Element {
	keyword, label, hint, clearLabel := locales.TableFilterWhereKeyword(), locales.TableFilterWhere(),
		locales.TableFilterWhereHint(), locales.TableClearWhere()
	if order {
		keyword, label, hint, clearLabel = locales.TableFilterOrderKeyword(), locales.TableFilterOrder(),
			locales.TableFilterOrderHint(), locales.TableClearOrder()
	}
	field := ui.Row().Style(sqlFieldBox)
	field.Style(s.BorderColor(func() s.Color {
		if field.FocusWithin() {
			return s.Palette.Accent
		}
		return s.Palette.Border
	}))
	var input *ui.TextInputElement
	field.Children(func() {
		ui.Text(keyword).Style(sqlFieldKeyword)
		input = ui.TextInput(value)
		input.Placeholder(hint)
		input.Label(label)
		input.OnSubmit(apply)
		input.Style(sqlFieldInput)
		ui.Show(func() bool { return value.Get() != "" }, func() {
			busy := func() bool { return t.PendingCount() > 0 || t.Loading.Get() }
			widgets.ClearButton(clearLabel, busy, func() {
				input.Focus()
				if clear != nil {
					clear()
				}
			})
		})
	})
	// Leaving the data pane closes the suggestions it was showing.
	ui.OnCleanup(func() { state.Open.Set(false) })
	ui.Popover(input.Element, state.Open, func(panel ui.Element) {
		panel.Style(s.MinWidth(180), s.MaxWidth(360), s.Padding(4))
		ui.ScrollView().Style(s.MaxHeight(220), s.NoShrink(true)).Children(func() {
			ui.Column().Style(widgets.Gap(1)).Children(func() {
				ui.For(state.Items, func(it wtab.SQLSuggestion) string { return it.Word }, func(it wtab.SQLSuggestion) {
					word := it.Word
					active := func() bool {
						for i, x := range state.Items.Get() {
							if x.Word == word {
								return i == state.Active.Get()
							}
						}
						return false
					}
					ui.Row().Style(s.Height(22), s.NoShrink(true), widgets.Pad(0, 6), s.Radius(4), widgets.Gap(8),
						s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(widgets.ColorHoverFill)),
						s.Background(func() s.Color {
							if active() {
								return widgets.ColorSelectionSoft
							}
							return s.Transparent
						})).
						OnClick(func() { acceptSQLSuggestion(a, input, value, state, word) }).
						Children(func() {
							ui.Text(it.Word).Style(widgets.GridCell)
							ui.Box().Style(s.Grow(1))
							ui.Text(sqlSuggestionKind(it.Kind)).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary))
						})
				})
			})
		})
	}, ui.Placement{Align: s.Start, MatchWidth: true})
	ui.Watch(func() string { return value.Get() }, func(string, string) {
		refreshSQLSuggestions(a, t, input, value, order, state)
	})
	input.OnTextKey(func(k ui.TextKey) bool {
		if !state.Open.Peek() {
			return false
		}
		items := state.Items.Peek()
		switch k.Key {
		case ui.KeyDown:
			if i := state.Active.Peek(); i+1 < len(items) {
				state.Active.Set(i + 1)
			}
			return true
		case ui.KeyUp:
			if i := state.Active.Peek(); i > 0 {
				state.Active.Set(i - 1)
			}
			return true
		case ui.KeyEnter, ui.KeyTab:
			if k.Mods != 0 {
				return false
			}
			if i := state.Active.Peek(); i >= 0 && i < len(items) {
				acceptSQLSuggestion(a, input, value, state, items[i].Word)
				return true
			}
			state.Open.Set(false)
			return false
		case ui.KeyEscape:
			state.Open.Set(false)
			return true
		case ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd:
			state.Open.Set(false)
		}
		return false
	})
	return field
}

// refreshSQLSuggestions shows the words of the token before the caret.
func refreshSQLSuggestions(a *core.App, t *wtab.TableState, input *ui.TextInputElement, value *ui.Signal[string], order bool, state *wtab.SQLSuggestState) {
	if state.JustAccepted {
		state.JustAccepted = false
		state.Open.Set(false)
		return
	}
	if !input.Focused() {
		state.Open.Set(false)
		return
	}
	text := []rune(value.Peek())
	_, caret := input.TextSelection()
	start, _ := sqlTokenAt(text, caret)
	items := SQLSuggestions(t, order, string(text[start:caret]))
	if len(items) == 0 {
		state.Open.Set(false)
		return
	}
	state.Items.Set(items)
	state.Active.Set(0)
	state.Open.Set(true)
}

// SQLSuggestions matches the table's columns and the clause's words with
// the token being typed. A word matched exactly comes first, then the
// phrases it begins or contains (IS before IS NOT, IN before NOT IN), then
// the other prefixes; the words order by score, then alphabetically. A
// list holding only the token itself is no suggestion at all, so Enter
// still runs the filter once the word is complete.
func SQLSuggestions(t *wtab.TableState, order bool, prefix string) []wtab.SQLSuggestion {
	prefix = strings.ToUpper(strings.TrimSpace(prefix))
	if prefix == "" {
		return nil
	}
	type scored struct {
		word  string
		kind  int
		score int
	}
	seen := map[string]bool{}
	var found []scored
	consider := func(word string, kind int) {
		key := strings.ToUpper(word)
		if key == "" || seen[key] {
			return
		}
		parts := strings.Fields(key)
		score := -1
		switch {
		case len(parts) == 1 && parts[0] == prefix:
			score = 0
		case len(parts) == 1:
			if strings.HasPrefix(parts[0], prefix) {
				score = 1
			}
		case parts[0] == prefix:
			score = 0
		default:
			for i, p := range parts {
				if p == prefix {
					score = 1
					if i == 0 {
						score = 0
					}
					break
				}
				if strings.HasPrefix(p, prefix) {
					if score < 0 {
						if i == 0 {
							score = 2
						} else {
							score = 3
						}
					}
				}
			}
		}
		if score < 0 {
			return
		}
		seen[key] = true
		found = append(found, scored{word: word, kind: kind, score: score})
	}
	if br := t.Browse.Peek(); br != nil {
		for _, c := range br.Columns {
			consider(c.Name, suggColumn)
		}
	}
	keywords := sqlWhereKeywords
	if order {
		keywords = sqlOrderKeywords
	}
	for _, kw := range keywords {
		consider(kw, suggKeyword)
	}
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score < found[j].score
		}
		return strings.ToLower(found[i].word) < strings.ToLower(found[j].word)
	})
	if len(found) > 50 {
		found = found[:50]
	}
	if len(found) == 1 && strings.EqualFold(found[0].word, prefix) {
		return nil
	}
	out := make([]wtab.SQLSuggestion, len(found))
	for i, f := range found {
		out[i] = wtab.SQLSuggestion{Word: f.word, Kind: f.kind}
	}
	return out
}

// acceptSQLSuggestion replaces the word being typed with a suggestion, and
// a space after it unless what follows is a separator already.
func acceptSQLSuggestion(a *core.App, input *ui.TextInputElement, value *ui.Signal[string], state *wtab.SQLSuggestState, word string) {
	text := []rune(value.Peek())
	_, caret := input.TextSelection()
	start, end := sqlTokenAt(text, caret)
	insert := word
	if end >= len(text) || !sqlSeparator(text[end]) {
		insert += " "
	}
	state.JustAccepted = true
	input.ReplaceText(start, end, insert)
	state.Open.Set(false)
	input.Focus()
}

// sqlTokenAt is the word around the caret, as runes of the text; words end
// at space, parentheses and commas.
func sqlTokenAt(text []rune, caret int) (int, int) {
	if caret < 0 {
		caret = 0
	}
	if caret > len(text) {
		caret = len(text)
	}
	start := caret
	for start > 0 && !sqlSeparator(text[start-1]) {
		start--
	}
	end := caret
	for end < len(text) && !sqlSeparator(text[end]) {
		end++
	}
	return start, end
}

// sqlSeparator says whether a rune ends a word of a filter fragment.
func sqlSeparator(r rune) bool {
	return unicode.IsSpace(r) || r == '(' || r == ')' || r == ','
}

// sqlSuggestionKind names what a suggestion is, beside it.
func sqlSuggestionKind(kind int) string {
	if kind == suggColumn {
		return locales.TableSuggestColumn()
	}
	return locales.TableSuggestKeyword()
}
