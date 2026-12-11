package nativeapp

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// Icons are the SVG set the Vue front-end used, embedded so the native shell
// draws the same glyphs. MyGo recolors them from the text color.
//
//go:embed icons/*.svg
var iconFiles embed.FS

func mustIcon(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("nativeapp: missing icon " + name)
	}
	return ui.MustParseSVG(b)
}

var icons = struct {
	sidebar       *ui.SVG
	plus          *ui.SVG
	unplug        *ui.SVG
	transfer      *ui.SVG
	structureSync *ui.SVG
	dataSync      *ui.SVG
	newQuery      *ui.SVG
	agent         *ui.SVG
	settings      *ui.SVG
	sun           *ui.SVG
	moon          *ui.SVG
	monitor       *ui.SVG
	database      *ui.SVG
	close         *ui.SVG
	chevronDown   *ui.SVG
	refresh       *ui.SVG
	github        *ui.SVG
	scanEye       *ui.SVG
	schema        *ui.SVG
	pencil        *ui.SVG
	trash         *ui.SVG
	lock          *ui.SVG
	search        *ui.SVG
	history       *ui.SVG
	copy          *ui.SVG
}{
	sidebar:       mustIcon("sidebar.left"),
	plus:          mustIcon("plus"),
	unplug:        mustIcon("unplug"),
	transfer:      mustIcon("arrow-left-right"),
	structureSync: mustIcon("table-2"),
	dataSync:      mustIcon("database-zap"),
	newQuery:      mustIcon("file-code-corner"),
	agent:         mustIcon("bot"),
	settings:      mustIcon("settings"),
	sun:           mustIcon("sun"),
	moon:          mustIcon("moon"),
	monitor:       mustIcon("monitor"),
	database:      mustIcon("database"),
	close:         mustIcon("x"),
	chevronDown:   mustIcon("chevron-down"),
	refresh:       mustIcon("rotate-ccw"),
	github:        mustIcon("github"),
	scanEye:       mustIcon("scan-eye"),
	schema:        mustIcon("schema"),
	pencil:        mustIcon("pencil"),
	trash:         mustIcon("trash"),
	lock:          mustIcon("lock"),
	search:        mustIcon("search"),
	history:       mustIcon("history"),
	copy:          mustIcon("copy"),
}
