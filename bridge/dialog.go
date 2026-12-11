package bridge

import (
	"catdb/locales"
	"strings"

	"github.com/egoist/mygo"
)

// SimpleFilter is a JSON-friendly file filter shape callers can pass through
// without importing the UI framework. Re-exported via (Open|Save)FileSimple.
type SimpleFilter struct {
	DisplayName string `json:"displayName"`
	Pattern     string `json:"pattern"`
}

// toFilters converts the catdb filter shape ("*.sql", "*.csv;*.txt") into the
// framework's per-extension filters.
func toFilters(in []SimpleFilter) []mygo.FileFilter {
	out := make([]mygo.FileFilter, 0, len(in))
	for _, f := range in {
		var exts []string
		for _, p := range strings.Split(f.Pattern, ";") {
			p = strings.TrimSpace(p)
			p = strings.TrimPrefix(p, "*")
			p = strings.TrimPrefix(p, ".")
			if p != "" {
				exts = append(exts, p)
			}
		}
		if len(exts) == 0 {
			continue
		}
		out = append(out, mygo.FileFilter{Name: f.DisplayName, Extensions: exts})
	}
	return out
}

// OpenFileSimple shows a native open-file dialog. Returns "" when canceled.
func OpenFileSimple(title string, filters []SimpleFilter) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  MainWindow(),
		Title:   title,
		Filters: toFilters(filters),
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

// SaveFileSimple shows a native save-file dialog. Returns "" when canceled.
func SaveFileSimple(message, defaultFilename string, filters []SimpleFilter) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      MainWindow(),
		Message:     message,
		DefaultPath: defaultFilename,
		Filters:     toFilters(filters),
	})
}

// Info shows a native information dialog.
func Info(title, message string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  MainWindow(),
		Type:    mygo.MessageInfo,
		Title:   title,
		Message: message,
	})
}

// Error shows a native error dialog.
func Error(title, message string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  MainWindow(),
		Type:    mygo.MessageError,
		Title:   title,
		Message: message,
	})
}

// Question asks a Yes/No question with a native dialog. It blocks until the
// user answers; call it from a goroutine.
func Question(title, message string) bool {
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:        MainWindow(),
		Type:          mygo.MessageQuestion,
		Title:         title,
		Message:       message,
		Buttons:       []string{locales.CommonNo(), locales.CommonYes()},
		DefaultButton: 1,
		CancelButton:  0,
	})
	return err == nil && res.Button == 1
}
