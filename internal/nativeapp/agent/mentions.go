package agent

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// Plain names are easy to type. Quote unusual identifiers so that a space or
// punctuation in a name cannot turn it into a different table on send.
const plainTable = `[\pL\pN_$-]+(?:\.[\pL\pN_$-]+)*`

var simpleTable = regexp.MustCompile("^" + plainTable + "$")
var mentionRe = regexp.MustCompile("[@＠](?:`(?:[^`]+|``)+`|" + plainTable + ")")

func tableToken(name string) string {
	if simpleTable.MatchString(name) {
		return "@" + name
	}
	return "@`" + strings.ReplaceAll(name, "`", "``") + "`"
}

type tableRef struct {
	start, end int // rune offsets, matching MyGo's text selection
	name       string
}

func tableRefs(text string) []tableRef {
	var refs []tableRef
	pos, offset := 0, 0
	for _, pair := range mentionRe.FindAllStringIndex(text, -1) {
		token := text[pair[0]:pair[1]]
		_, n := utf8.DecodeRuneInString(token)
		name := token[n:]
		if strings.HasPrefix(name, "`") {
			name = strings.ReplaceAll(name[1:len(name)-1], "``", "`")
		}
		offset += utf8.RuneCountInString(text[pos:pair[0]])
		end := offset + utf8.RuneCountInString(token)
		refs = append(refs, tableRef{offset, end, name})
		pos, offset = pair[1], end
	}
	return refs
}

// ExtractMentions resolves only references still present in the draft. Previously
// selected names remain valid when editing offline history without a table list.
func ExtractMentions(text string, tables, selected []string) []string {
	var out []string
	for _, ref := range tableRefs(text) {
		for _, names := range [][]string{selected, tables} {
			i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(ref.name, name) })
			if i < 0 {
				continue
			}
			if !slices.Contains(out, names[i]) {
				out = append(out, names[i])
			}
			break
		}
		if len(out) >= 8 {
			break
		}
	}
	return out
}

func (w *AgentPanel) syncMentions() {
	w.Mentions.Set(ExtractMentions(w.Composer.Peek(), w.MenuTables.Peek(), w.Mentions.Peek()))
}

func inlineRanges(text string, names []string) []ui.TextRange {
	var out []ui.TextRange
	for _, ref := range tableRefs(text) {
		if slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, ref.name) }) {
			out = append(out, ui.TextRange{Start: ref.start, End: ref.end, Color: widgets.ColorAccent, Background: widgets.ColorSelectionRow, Radius: 4, PaddingX: 3, Weight: s.Medium})
		}
	}
	return out
}

// Older messages may have stored attachments without an inline marker.
func withTableRefs(text string, names []string) string {
	present := ExtractMentions(text, nil, names)
	for _, name := range names {
		if !slices.Contains(present, name) {
			if text != "" {
				text += " "
			}
			text += tableToken(name)
		}
	}
	return text
}

func messageSpans(text string, names []string) []ui.Span {
	runes := []rune(text)
	var spans []ui.Span
	start := 0
	for _, r := range inlineRanges(text, names) {
		if start < r.Start {
			spans = append(spans, ui.Span{Text: string(runes[start:r.Start])})
		}
		spans = append(spans, ui.Span{Text: string(runes[r.Start:r.End]), Style: s.Of(s.TextColor(r.Color), s.FontWeight(r.Weight), s.Background(widgets.ColorAccent.Alpha(.10)), s.Radius(4), s.Padding(1, 3))})
		start = r.End
	}
	if start < len(runes) {
		spans = append(spans, ui.Span{Text: string(runes[start:])})
	}
	return spans
}

func (w *AgentPanel) insertTable(name string, start, end int) {
	input := w.composerInput
	if input == nil || name == "" {
		return
	}
	if !w.HasMention(name) && len(w.Mentions.Peek()) >= 8 {
		w.Status.Set(locales.AgentMentionLimit())
		return
	}
	text := []rune(w.Composer.Peek())
	start = min(start, len(text))
	end = min(end, len(text))
	token := tableToken(name)
	if start == end && start > 0 && !unicode.IsSpace(text[start-1]) {
		token = " " + token
	}
	if end == len(text) || !unicode.IsSpace(text[end]) {
		token += " "
	}
	input.ReplaceText(start, end, token)
	w.Mentions.Set(ExtractMentions(w.Composer.Peek(), w.MenuTables.Peek(), append(slices.Clone(w.Mentions.Peek()), name)))
	w.atOpen.Set(false)
}

func (w *AgentPanel) toggleTable(name string) {
	input := w.composerInput
	if input == nil {
		return
	}
	if !w.HasMention(name) {
		w.AddMention(name)
		return
	}
	text := w.Composer.Peek()
	runes := []rune(text)
	for _, r := range slices.Backward(tableRefs(text)) {
		if strings.EqualFold(name, r.name) {
			if r.end < len(runes) && runes[r.end] == ' ' {
				r.end++
			}
			input.ReplaceText(r.start, r.end, "")
		}
	}
	w.syncMentions()
}

func unmarkTables(text string, names []string) string {
	runes := []rune(text)
	for _, ref := range slices.Backward(tableRefs(text)) {
		if slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, ref.name) }) {
			runes = slices.Delete(runes, ref.start, ref.start+1)
		}
	}
	return string(runes)
}
