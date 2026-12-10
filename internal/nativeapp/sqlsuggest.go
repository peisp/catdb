package nativeapp

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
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

// sqlSuggestion is one completion: the word and what kind of word it is.
type sqlSuggestion struct {
	word string
	kind int
}

// sqlSuggestState is the completion of one input: whether its suggestions
// show, which they are, and the one Highlighted.
type sqlSuggestState struct {
	open   *ui.Signal[bool]
	items  *ui.Signal[[]sqlSuggestion]
	active *ui.Signal[int]
	// justAccepted suppresses the refresh the accepted edit causes, so the
	// list does not spring back after a word is taken.
	justAccepted bool
}

func newSQLSuggestState() *sqlSuggestState {
	return &sqlSuggestState{
		open:   ui.NewSignal(false),
		items:  ui.NewSignalFunc[[]sqlSuggestion](nil, func(a, b []sqlSuggestion) bool { return slices.Equal(a, b) }),
		active: ui.NewSignal(0),
	}
}

// sqlFragmentInput returns the input of a WHERE / ORDER BY snippet, which
// suggests the table's columns and the clause's keywords below it: Up and
// Down move among them, Enter or Tab takes one, Escape closes them.
func (a *App) sqlFragmentInput(t *tableState, value *ui.Signal[string], order bool, state *sqlSuggestState) *ui.TextInputElement {
	input := ui.TextInput(value)
	// Leaving the data pane closes the suggestions it was showing.
	ui.OnCleanup(func() { state.open.Set(false) })
	ui.Popover(input.Element, state.open, func(panel ui.Element) {
		panel.Style(s.MinWidth(180), s.MaxWidth(360), s.Padding(4))
		ui.ScrollView().Style(s.MaxHeight(220), s.NoShrink(true)).Children(func() {
			ui.Column().Style(gap(1)).Children(func() {
				ui.For(state.items, func(it sqlSuggestion) string { return it.word }, func(it sqlSuggestion) {
					word := it.word
					active := func() bool {
						for i, x := range state.items.Get() {
							if x.word == word {
								return i == state.active.Get()
							}
						}
						return false
					}
					ui.Row().Style(s.Height(22), s.NoShrink(true), pad(0, 6), s.Radius(4), gap(8),
						s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.Hover(s.Background(colorHoverFill)),
						s.Background(func() s.Color {
							if active() {
								return colorSelectionSoft
							}
							return s.Transparent
						})).
						OnClick(func() { a.acceptSQLSuggestion(input, value, state, word) }).
						Children(func() {
							ui.Text(it.word).Style(gridCell)
							ui.Box().Style(s.Grow(1))
							ui.Text(sqlSuggestionKind(it.kind)).Style(fs(10), s.TextColor(colorTextTertiary))
						})
				})
			})
		})
	}, ui.Placement{Align: s.Start, MatchWidth: true})
	ui.Watch(func() string { return value.Get() }, func(string, string) {
		a.refreshSQLSuggestions(t, input, value, order, state)
	})
	input.OnTextKey(func(k ui.TextKey) bool {
		if !state.open.Peek() {
			return false
		}
		items := state.items.Peek()
		switch k.Key {
		case ui.KeyDown:
			if i := state.active.Peek(); i+1 < len(items) {
				state.active.Set(i + 1)
			}
			return true
		case ui.KeyUp:
			if i := state.active.Peek(); i > 0 {
				state.active.Set(i - 1)
			}
			return true
		case ui.KeyEnter, ui.KeyTab:
			if k.Mods != 0 {
				return false
			}
			if i := state.active.Peek(); i >= 0 && i < len(items) {
				a.acceptSQLSuggestion(input, value, state, items[i].word)
				return true
			}
			state.open.Set(false)
			return false
		case ui.KeyEscape:
			state.open.Set(false)
			return true
		case ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd:
			state.open.Set(false)
		}
		return false
	})
	return input
}

// refreshSQLSuggestions shows the words of the token before the caret.
func (a *App) refreshSQLSuggestions(t *tableState, input *ui.TextInputElement, value *ui.Signal[string], order bool, state *sqlSuggestState) {
	if state.justAccepted {
		state.justAccepted = false
		state.open.Set(false)
		return
	}
	if !input.Focused() {
		state.open.Set(false)
		return
	}
	text := []rune(value.Peek())
	_, caret := input.TextSelection()
	start, _ := sqlTokenAt(text, caret)
	items := sqlSuggestions(t, order, string(text[start:caret]))
	if len(items) == 0 {
		state.open.Set(false)
		return
	}
	state.items.Set(items)
	state.active.Set(0)
	state.open.Set(true)
}

// sqlSuggestions matches the table's columns and the clause's words with
// the token being typed. A word matched exactly comes first, then the
// phrases it begins or contains (IS before IS NOT, IN before NOT IN), then
// the other prefixes; the words order by score, then alphabetically. A
// list holding only the token itself is no suggestion at all, so Enter
// still runs the filter once the word is complete.
func sqlSuggestions(t *tableState, order bool, prefix string) []sqlSuggestion {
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
	if br := t.browse.Peek(); br != nil {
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
	out := make([]sqlSuggestion, len(found))
	for i, f := range found {
		out[i] = sqlSuggestion{word: f.word, kind: f.kind}
	}
	return out
}

// acceptSQLSuggestion replaces the word being typed with a suggestion, and
// a space after it unless what follows is a separator already.
func (a *App) acceptSQLSuggestion(input *ui.TextInputElement, value *ui.Signal[string], state *sqlSuggestState, word string) {
	text := []rune(value.Peek())
	_, caret := input.TextSelection()
	start, end := sqlTokenAt(text, caret)
	insert := word
	if end >= len(text) || !sqlSeparator(text[end]) {
		insert += " "
	}
	state.justAccepted = true
	input.ReplaceText(start, end, insert)
	state.open.Set(false)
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
		return bridge.Tr("table.suggestColumn")
	}
	return bridge.Tr("table.suggestKeyword")
}
