# CatDB

**English** | [简体中文](README.zh-CN.md)

> A cross-platform desktop database management tool, with a native Go UI.

**English / 简体中文** UI · MySQL / MariaDB / PostgreSQL / SQLite / DM (Dameng) through compile-time driver plugins.

![platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows-blue)
![go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![mygo](https://img.shields.io/badge/UI-MyGo%20native-4B32C3)
![license](https://img.shields.io/badge/license-Apache--2.0-green)

> **Native UI:** catdb runs on **MyGo native UI** (all Go, no WebView). See
> [`ARCHITECTURE.md`](ARCHITECTURE.md) for the layering and [`CLAUDE.md`](AGENT.md) for
> repository rules and implementation notes.

## Features

- **Connections**: create / edit / group / test, saved profiles in SQLite, passwords in the OS
  keyring, SSL and SSH tunnels; a standalone native connection editor window.
- **Object tree**: lazy-loaded database → tables / views / queries, category counts, refresh,
  context menus, table overview tab.
- **Query workspace**: per-connection tabs, native `ui/editor` SQL editor with syntax highlighting,
  Run / Run Selection / Cancel, a virtualized result grid that auto-loads the full result and pages
  it (500 rows by default; 200 / 500 / 1000 / All), row count, executed SQL with copy, and
  CSV / Excel / JSON / SQL export in the result footer; saved SQL and copy cells.
- **Table browser**: paged data, WHERE / ORDER BY filters, on-demand row count, inline cell editing,
  set NULL, add / delete rows, batch save / discard, read-only tables without a unique key.
- **Structure editor**: directly edit columns, indexes (a list + master-detail column editor),
  foreign keys and the table options each database supports (engine / charset / collation on
  MySQL and MariaDB, comments where available) as one draft, with a live SQL preview at the
  bottom of each section and a DDL tab; create table uses the same editor and previews
  `CREATE TABLE` live.
- **Import / export**: streamed CSV / Excel / JSON / SQL table exports, query exports, CSV / Excel / JSON / SQL
  imports.
- **Data tools**: transfer, structure sync and data sync between connections / databases, with
  destructive actions off by default.
- **AI assistant**: right-side agent panel in the main window, with sessions, streaming Markdown
  answers, tool result tables, approvals / plans, task transaction commit / rollback and model selection.
  Manage providers, API keys and the default model in Settings.
- **Desktop integration**: light / dark / system theme, language switch, native menus and dialogs,
  single instance, `-con` / DBeaver-style command line, auto-update support via MyGo's updater.

## Tech stack

| Layer | Choice |
|---|---|
| Language | Go 1.27+ |
| UI | [MyGo](https://github.com/egoist/mygo) `v1.0.0-beta.16` (native Go-rendered windows; pinned) |
| SQL editor | MyGo `ui/editor` with `editor.DefaultTheme` |
| Tables | MyGo `ui.Table` (query results, table data, structure lists) |
| State | MyGo `ui.Signal` / views; all service calls through the Go services layer |
| Storage | `modernc.org/sqlite` (pure Go), `zalando/go-keyring` |
| Drivers | MySQL / MariaDB / PostgreSQL / SQLite / DM plugins registered at compile time |
| Updates | MyGo `plugins/updater` (signed releases) |

No Vue, no WebView, no Node.js toolchain.

## Build and run

```bash
go tool mygo dev       # native window with live reload
GOFLAGS=-tags=mygo_nowebview,production go tool mygo build   # packaged app (.app / .dmg on macOS) into build/
task test              # Go unit + contract tests
go tool mygo vet .     # native UI checks (signals, view lifetime)
go vet ./...
```

Go 1.27+ is required. `go.mod` pins `go tool mygo`, and `mygo.json` configures
the build. The shared transparent icon is in `resources/icon.png`, and the
macOS bundle uses the white-backed `packaging/macos/AppIcon.icns`.
The packaged build uses the `production` identity (`catdb`) for its SQLite data
and keyring entries, matching the Wails3 builds. `go tool mygo dev` keeps using
the isolated `catdb-dev` identity.

### Windows install scope

The Windows installer's first wizard page asks the install scope: **All users** installs to
`%ProgramFiles%\catdb`, adds an all-users Start menu shortcut and an HKLM uninstall entry,
and requests administrator rights; **Only the current user** keeps the per-user install in
`%LOCALAPPDATA%\Programs\catdb`. An existing per-user install is preselected; otherwise All
users is. Silent installs keep the per-user default unless `/ALLUSERS` is passed;
`/CURRENTUSER` forces the per-user install. An all-users install can check for updates
with standard permissions. Choose **Install and Restart** to approve the update in Windows UAC.

Build the Windows installer with `bash scripts/build-windows.sh -platform windows/amd64`
(or `task build:windows`); the release workflow uses the same script. It installs a small
`makensis` wrapper that inserts the scope page before the destination page. A direct
`go tool mygo build` for Windows fails at packaging if that page is missing.

## Project layout

```
main.go                 # wiring: storage, sessions, services, single instance, -con, app
bridge/                 # MyGo anti-corruption layer: events, dialogs, theme, locale, menus
internal/nativeapp/     # native UI: main window, connection editor, settings, agent panel
internal/services/      # services used by the UI (connection, query, metadata, edit, transfer, sync, agent)
internal/dbdriver/      # driver contracts (Driver / Querier / Metadata / Dialect / Editor)
internal/core/          # sessions, scanner, schemadiff, datasync, sqlscript
internal/agent/         # AI agent loop, safety, prompts, task transactions
internal/llm/           # provider abstraction + Anthropic / OpenAI-compatible adapters
internal/storage/       # SQLite profiles + keyring secrets + agent sessions/audit
plugins/                # MySQL / MariaDB / PostgreSQL / SQLite / DM drivers
```

## Docs

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — layering, driver contracts, data flow.
- [`CLAUDE.md`](AGENT.md) — repository rules and current implementation notes.
- [`docs/AGENT_DESIGN.md`](docs/AGENT_DESIGN.md) — AI agent design.
- [`docs/CLI_CON_DESIGN.md`](docs/CLI_CON_DESIGN.md) — DBeaver `-con` compatibility.
- [`docs/异构数据库同步与传输方案.md`](docs/异构数据库同步与传输方案.md) — cross-database sync plan.

## License

Apache-2.0. See [`LICENSE`](LICENSE).
