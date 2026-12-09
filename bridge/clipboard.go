package bridge

import "github.com/egoist/mygo"

// SetClipboardText writes text to the system clipboard. Returns false only
// when the app is not up yet.
func SetClipboardText(text string) bool {
	if MainWindow() == nil {
		return false
	}
	mygo.Clipboard.WriteText(text)
	return true
}

// ClipboardText returns the plain text on the system clipboard.
func ClipboardText() string {
	return mygo.Clipboard.ReadText()
}
