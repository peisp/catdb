# CatDB

**English** | [简体中文](README.zh-CN.md)

> A cross-platform desktop database management tool, with a native Go UI.

**English / 简体中文** UI · MySQL / PostgreSQL / SQLite / DM (Dameng) through compile-time driver plugins.

![platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows-blue)
![go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![mygo](https://img.shields.io/badge/UI-MyGo%20native-4B32C3)
![license](https://img.shields.io/badge/license-Apache--2.0-green)

> **Migration status:** catdb has moved from Wails v3 + Vue to **MyGo native UI** (all Go,
> no WebView). The old Wails/Vue frontend has been removed; migration notes and screenshots
> are kept locally (not committed) — see [`CLAUDE.md`](CLAUDE.md) for the current status.

## Features

- **Connections**: create / edit / group / test, saved profiles in SQLite, passwords in the OS
  keyring, SSL and SSH tunnels; a standalone native connection editor window.
- **Object tree**: lazy-loaded database → tables / views / queries, category counts, refresh,
  context menus, table overview tab.
- **Query workspace**: per-connection tabs, native `ui/editor` SQL editor with syntax highlighting,
  Run / Run Selection / Cancel, virtualized result grid with paging and “load more”, saved SQL,
  copy cells, export to CSV / Excel / JSON / SQL.
- **Table browser**: paged data, WHERE / ORDER BY filters, on-demand row count, inline cell editing,
  set NULL, add / delete rows, batch save / discard, read-only tables without a unique key.
- **Structure editor**: columns, indexes, foreign keys and table options (engine / charset /
  collation / comment) as one draft with a read-only `ALTER TABLE` preview; create table with the
  same draft, previewed as `CREATE TABLE`.
- **Import / export**: streamed CSV / Excel / JSON / SQL table exports, query exports, CSV / Excel / JSON / SQL
  imports.
- **Data tools**: transfer, structure sync and data sync between connections / databases, with
  destructive actions off by default.
- **AI assistant**: right-side agent panel in the main window, with sessions, streaming Markdown
  answers, tool result tables, approvals / plans, task transaction commit / rollback and a provider setup.
- **Desktop integration**: light / dark / system theme, language switch, native menus and dialogs,
  single instance, `-con` / DBeaver-style command line, signed auto-updates via MyGo.

## Tech stack

| Layer | Choice |
|---|---|
| Language | Go 1.27+ |
| UI | [MyGo](https://github.com/egoist/mygo) `v1.0.0-beta.7` (native Go-rendered windows; pinned) |
| SQL editor | MyGo `ui/editor` with a catdb SQL theme |
| Tables | MyGo `ui.Table` (query results, table data, structure lists) |
| State | MyGo `ui.Signal` / views; all service calls through the Go services layer |
| Storage | `modernc.org/sqlite` (pure Go), `zalando/go-keyring` |
| Drivers | MySQL / PostgreSQL / SQLite / DM plugins registered at compile time |
| Updates | MyGo `plugins/updater` (signed releases) |

No Vue, no WebView, no Node.js toolchain.

## Build and run

```bash
go tool mygo dev       # native window with live reload
go tool mygo build     # packaged app (.app / .dmg on macOS) into build/
task test              # Go unit + contract tests
go tool mygo vet .     # native UI checks (signals, view lifetime)
go vet ./...
```

Go 1.27+ is required. `go tool mygo` is pinned by `go.mod`; the app icon lives in
`resources/icon.png` and the build configuration in `mygo.json`.

## Project layout

```
main.go                 # wiring: storage, sessions, services, single instance, -con, app
bridge/                 # MyGo anti-corruption layer: events, dialogs, theme, locale, clipboard
internal/nativeapp/     # native windows: main, connection editor, settings, agent
internal/services/      # services used by the UI (connection, query, metadata, edit, transfer, sync, agent)
internal/dbdriver/      # driver contracts (Driver / Querier / Metadata / Dialect / Editor)
internal/core/          # sessions, scanner, schemadiff, datasync
internal/storage/       # SQLite profiles + keyring secrets
plugins/                # MySQL / PostgreSQL / SQLite / DM drivers
```

## Docs

- [`DESIGN.md`](DESIGN.md) — retired: the native UI follows MyGo's themes and palette.
- [`ARCHITECTURE.md`](ARCHITECTURE.md) — layering and driver contracts (pre-migration parts are
  marked at the top).
- [`CLAUDE.md`](CLAUDE.md) — repository rules and migration status.

## License

Apache-2.0. See [`LICENSE`](LICENSE).
