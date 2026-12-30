package widgets

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

// Icons are the SVG set the native shell draws. MyGo recolors them from the
// text color.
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

var Icons = struct {
	PanelLeftClose  *ui.SVG
	PanelLeftOpen   *ui.SVG
	Plus            *ui.SVG
	Unplug          *ui.SVG
	Transfer        *ui.SVG
	StructureSync   *ui.SVG
	DataSync        *ui.SVG
	Backup          *ui.SVG
	NewQuery        *ui.SVG
	Agent           *ui.SVG
	Settings        *ui.SVG
	Sun             *ui.SVG
	Moon            *ui.SVG
	Monitor         *ui.SVG
	Database        *ui.SVG
	MySQL           *ui.SVG
	MariaDB         *ui.SVG
	Postgres        *ui.SVG
	SQLite          *ui.SVG
	Close           *ui.SVG
	ChevronDown     *ui.SVG
	Refresh         *ui.SVG
	Github          *ui.SVG
	ScanEye         *ui.SVG
	Schema          *ui.SVG
	Pencil          *ui.SVG
	PencilLine      *ui.SVG
	TableProperties *ui.SVG
	Play            *ui.SVG
	TextSelect      *ui.SVG
	CircleStop      *ui.SVG
	ListTree        *ui.SVG
	WandSparkles    *ui.SVG
	Save            *ui.SVG
	GitBranch       *ui.SVG
	Undo2           *ui.SVG
	Check           *ui.SVG
	Trash           *ui.SVG
	Lock            *ui.SVG
	Search          *ui.SVG
	History         *ui.SVG
	Copy            *ui.SVG
	ArrowUp         *ui.SVG
	ArrowLeft       *ui.SVG
	Compress        *ui.SVG
	PanelRight      *ui.SVG
	Code            *ui.SVG
	RowAdd          *ui.SVG
	RowDelete       *ui.SVG
	TableRefresh    *ui.SVG
	TableOfContents *ui.SVG
	CornerDownLeft  *ui.SVG
	CircleX         *ui.SVG
	Eye             *ui.SVG
	EyeOff          *ui.SVG
	Alert           *ui.SVG
	Grip            *ui.SVG
}{
	PanelLeftClose:  mustIcon("panel-left-close"),
	PanelLeftOpen:   mustIcon("panel-left-open"),
	Plus:            mustIcon("plus"),
	Unplug:          mustIcon("unplug"),
	Transfer:        mustIcon("arrow-left-right"),
	StructureSync:   mustIcon("table-2"),
	DataSync:        mustIcon("database-zap"),
	Backup:          mustIcon("backup"),
	NewQuery:        mustIcon("file-code-corner"),
	Agent:           mustIcon("bot"),
	Settings:        mustIcon("settings"),
	Sun:             mustIcon("sun"),
	Moon:            mustIcon("moon"),
	Monitor:         mustIcon("monitor"),
	Database:        mustIcon("database"),
	MySQL:           mustIcon("mysql"),
	MariaDB:         mustIcon("mariadb"),
	Postgres:        mustIcon("postgresql"),
	SQLite:          mustIcon("sqlite"),
	Close:           mustIcon("x"),
	ChevronDown:     mustIcon("chevron-down"),
	Refresh:         mustIcon("rotate-ccw"),
	Github:          mustIcon("github"),
	ScanEye:         mustIcon("scan-eye"),
	Schema:          mustIcon("schema"),
	Pencil:          mustIcon("pencil"),
	PencilLine:      mustIcon("pencil-line"),
	TableProperties: mustIcon("table-properties"),
	Play:            mustIcon("play"),
	TextSelect:      mustIcon("text-select"),
	CircleStop:      mustIcon("circle-stop"),
	ListTree:        mustIcon("list-tree"),
	WandSparkles:    mustIcon("wand-sparkles"),
	Save:            mustIcon("save"),
	GitBranch:       mustIcon("git-branch"),
	Undo2:           mustIcon("undo-2"),
	Check:           mustIcon("check"),
	Trash:           mustIcon("trash"),
	Lock:            mustIcon("lock"),
	Search:          mustIcon("search"),
	History:         mustIcon("history"),
	Copy:            mustIcon("copy"),
	ArrowUp:         mustIcon("arrow-up"),
	ArrowLeft:       mustIcon("arrow-left"),
	Compress:        mustIcon("compress"),
	PanelRight:      mustIcon("panel-right"),
	Code:            mustIcon("code"),
	RowAdd:          mustIcon("row-add"),
	RowDelete:       mustIcon("row-delete"),
	TableRefresh:    mustIcon("table-refresh"),
	TableOfContents: mustIcon("table-of-contents"),
	CornerDownLeft:  mustIcon("corner-down-left"),
	CircleX:         mustIcon("circle-x"),
	Eye:             mustIcon("eye"),
	EyeOff:          mustIcon("eye-off"),
	Alert:           mustIcon("triangle-alert"),
	Grip:            mustIcon("grip-vertical"),
}

// DriverIcon is the brand logo of a database driver. Drivers without a
// logo of their own fall back to the generic database-zap icon.
func DriverIcon(driver string) *ui.SVG {
	switch driver {
	case "mysql":
		return Icons.MySQL
	case "mariadb":
		return Icons.MariaDB
	case "postgres":
		return Icons.Postgres
	case "sqlite":
		return Icons.SQLite
	}
	return Icons.DataSync
}
