package locales

import (
	"strings"

	"github.com/egoist/mygo/i18n"
)

// Say says the message with key in the language the app shows, or key itself
// when the catalogs have no such message; args fill its {name} placeholders.
//
// Use it for keys the code composes at run time — a driver's schema labels,
// a type group's key — and the generated accessors for every other message,
// which the compiler checks.
func Say(key string, args map[string]any) string {
	// The catalogs name a message by underscores (a message's key is also its
	// Go function's name); code composes keys with dots.
	return Catalog.Format(i18n.Locale(), strings.ReplaceAll(key, ".", "_"), args)
}
