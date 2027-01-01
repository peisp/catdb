package widgets

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// RefreshEditorCommands makes an editor state redraw after the Edit menu's
// commands (Select All, Cut, Paste), which MyGo applies without asking the
// view to paint until the next pointer or key event.
func RefreshEditorCommands(st *editor.State) {
	if st == nil {
		return
	}
	prev := st.OnInput
	st.OnInput = func(ev editor.InputEvent) bool {
		if ev.Kind == editor.InputCommand {
			c := ui.Current()
			c.Post(st.Refresh)
		}
		return prev != nil && prev(ev)
	}
}

// DDLCode shows SQL DDL in a read-only editor with the app's SQL
// highlighting: every DDL preview shares it, so MySQL, PostgreSQL, SQLite
// and DM statements read alike. It has no line numbers, folds or active
// line, wraps its lines, and follows the text signal as it loads.
func DDLCode(text interface {
	Get() string
	Peek() string
}, label string) ui.Element {
	buf := editor.NewBuffer(text.Peek())
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	st := &editor.State{
		Buffer:          buf,
		Font:            editor.Font{Size: ui.Untrack(func() float32 { return ui.Current().Theme().Rem(12.0 / 13.0) })},
		ReadOnly:        true,
		SoftWrap:        true,
		LineNumbers:     editor.LineNumbersOff,
		NoFolding:       true,
		NoActiveLine:    true,
		NoScrollPastEnd: true,
		CursorShape:     editor.CursorNone,
		Label:           label,
	}
	RefreshEditorCommands(st)
	ui.Watch(text.Get, func(s, _ string) {
		if buf.String() != s {
			buf.Reset(s)
		}
	})
	return editor.View(st)
}
