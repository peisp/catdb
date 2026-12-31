package backup

import (
	"encoding/json"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/storage"
	"catdb/locales"
)

type objectRow struct {
	id, kind, name, rows, engine string
}

func objectKind(kind string) string {
	switch kind {
	case "table":
		return locales.WorkspaceTableKindTable()
	case "view":
		return locales.WorkspaceTableKindView()
	case "procedure":
		return locales.BackupProcedure()
	case "function":
		return locales.BackupFunction()
	case "event":
		return locales.BackupEvent()
	case "trigger":
		return locales.BackupTrigger()
	}
	return kind
}

func objectRows(meta storage.BackupMetadata) []objectRow {
	mixed := make(map[string]string, len(meta.Mixed))
	for _, label := range meta.Mixed {
		if i := strings.LastIndex(label, " ("); i > 0 {
			mixed[label[:i]] = strings.TrimSuffix(label[i+2:], ")")
		}
	}
	objects := make([]objectRow, 0, len(meta.Objects))
	for i, label := range meta.Objects {
		// Only the first two spaces are separators. Names may contain spaces.
		id, rest, _ := strings.Cut(label, " ")
		kind, name, ok := strings.Cut(rest, " ")
		if !ok || id != strconv.Itoa(i+1) || kind == "" || name == "" {
			return nil
		}
		o := objectRow{id: id, kind: kind, name: name, rows: "—"}
		if kind == "table" {
			o.engine = mixed[name]
			if len(meta.Rows) == len(meta.Objects) {
				o.rows = strconv.FormatInt(meta.Rows[i], 10)
			}
		}
		objects = append(objects, o)
	}
	return objects
}

func fileDetails(a *core.App, b storage.BackupRecord) {
	if b.ID == "" {
		ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), widgets.Pad(16)).Children(func() {
			ui.Text(locales.BackupSelectFile()).Style(widgets.ResultHint)
		})
		return
	}
	ui.Row().Style(widgets.Pad(8, 10), widgets.Gap(16), s.Background(widgets.ColorChrome), s.Radius(6), s.Width(s.Fill)).Children(func() {
		field := func(title, value string, grow bool) {
			ui.Column().Style(widgets.Gap(2), s.MinWidth(0), s.When(grow, s.Grow(1), s.Basis(0)), s.MaxWidth(s.Percent(46))).Children(func() {
				ui.Text(title).Style(widgets.GroupTitle, s.SingleLine(true)).TooltipTruncated()
				ui.Text(value).Style(widgets.SectionTitle, s.SingleLine(true)).TooltipTruncated()
			})
		}
		field(locales.BackupSourceDatabase(), location(b), true)
		field(locales.BackupServerVersion(), b.Driver+" "+b.Version, false)
		field(locales.BackupObjectCount(), strconv.FormatInt(b.Objects, 10), false)
		field(locales.BackupTotalRows(), strconv.FormatInt(b.Rows, 10), false)
	})
	copyField := func(label, value, action string) {
		row(func() {
			ui.Text(label).Style(widgets.WelcomeHint, s.Width(64))
			ui.Text(value).Style(widgets.Fs(12), s.MinWidth(0), s.Grow(1), s.SingleLine(true)).TooltipTruncated()
			widgets.ToolButton(widgets.Icons.Copy, action, func() { core.CopyWithToast(a, value) }).Disabled(value == "")
		})
	}
	copyField(locales.BackupFilePath(), b.Path, locales.BackupCopyPath())
	copyField("SHA-256", b.Hash, locales.BackupCopyHash())
	var meta storage.BackupMetadata
	err := json.Unmarshal([]byte(b.Metadata), &meta)
	objects := objectRows(meta)
	if err != nil || int64(len(objects)) != b.Objects {
		ui.Text(locales.BackupIndexMissing()).Style(widgets.WelcomeHint)
		return
	}
	if len(objects) == 0 {
		ui.Text(locales.BackupNoObjects()).Style(widgets.WelcomeHint)
		return
	}
	search := ui.NewSignal("")
	matches := ui.NewMemoFunc(func() []objectRow {
		needle := strings.ToLower(strings.TrimSpace(search.Get()))
		if needle == "" {
			return objects
		}
		var rows []objectRow
		for _, o := range objects {
			if strings.Contains(strings.ToLower(o.id+" "+o.kind+" "+o.name+" "+objectKind(o.kind)+" "+o.engine), needle) {
				rows = append(rows, o)
			}
		}
		return rows
	}, core.EqualSlices[objectRow])
	row(func() {
		ui.Text(locales.BackupObjectList()).Style(widgets.SectionTitle)
		widgets.SearchField(search, locales.BackupObjectSearch(), locales.BackupObjectSearch(), s.Grow(1), s.MinWidth(0))
	})
	if len(meta.Rows) != len(objects) {
		ui.Text(locales.BackupRowsMissing()).Style(widgets.WelcomeHint)
	}
	ui.Show(func() bool { return len(matches.Get()) > 0 }, func() {
		ui.Table(matches.Get, func(o objectRow) string { return o.id }, []ui.TableColumn{
			{Title: locales.BackupObjectId(), ID: "id", Width: 56},
			{Title: locales.ToolsKind(), ID: "kind", Width: 100},
			{Title: locales.ToolsName(), ID: "name", MinWidth: 90},
			{Title: locales.BackupRows(), ID: "rows", Width: 88, Align: s.End},
		}, func(o objectRow, col int) {
			switch col {
			case 0:
				ui.Text(o.id).Style(widgets.GridRowNum).TooltipTruncated()
			case 1:
				if o.engine != "" {
					ui.Text(locales.BackupNonTransactional()).Style(widgets.Fs(12), s.TextColor(widgets.ColorDanger), s.SingleLine(true)).Tooltip(locales.BackupNonTransactional() + " · " + o.engine)
				} else {
					ui.Text(objectKind(o.kind)).Style(widgets.Fs(12), s.SingleLine(true)).TooltipTruncated()
				}
			case 2:
				ui.Text(o.name).Style(widgets.GridCell, s.SingleLine(true)).TooltipTruncated().ContextMenu(func(m *ui.Menu) {
					m.Item(locales.CtxTreeCopyName()).OnClick(func() { core.CopyWithToast(a, o.name) })
				})
			case 3:
				ui.Text(o.rows).Style(widgets.GridCell, s.SingleLine(true)).TooltipTruncated()
			}
		}).RowHeight(26).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(60))
	}, func() {
		ui.Text(locales.BackupNoObjects()).Style(widgets.ResultHint)
	})
}
