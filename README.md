<p align="center">
  <img src="resources/icon.png" alt="CatDB logo" width="112" height="112">
</p>

<h1 align="center">CatDB</h1>

<p align="center">A cross-platform database client built on the MyGo desktop application framework.</p>

<p align="center">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-blue?style=flat-square" alt="macOS, Windows and Linux">
  <img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.27.4">
  <img src="https://img.shields.io/badge/Desktop-MyGo-4B32C3?style=flat-square" alt="MyGo desktop framework">
  <img src="https://img.shields.io/badge/license-Apache--2.0-green?style=flat-square" alt="Apache 2.0 license">
</p>

<p align="center">
  <a href="#download">Download</a> · <a href="README.zh-CN.md" lang="zh-CN">简体中文</a>
</p>

CatDB supports MySQL, MariaDB, PostgreSQL, SQLite and DM (Dameng) through
compile-time driver plugins. Write and run SQL, browse and edit table data
and schemas, and transfer or synchronize data across databases.

## Download

Choose a package for your platform from [GitHub Releases](https://github.com/peisp/catdb/releases).

| Platform | Release targets |
|---|---|
| macOS | Universal DMG for Apple Silicon and Intel |
| Windows | x64 and ARM64 installers |
| Linux | x64 and ARM64 packages |

In Settings, choose the **Stable** or **Beta** update channel and select **Check for Updates**. The Beta channel also offers prereleases.

## Features

- **Connections**: create / edit / group / test, saved profiles in SQLite, saved passwords in the OS
  keyring, SSL and SSH tunnels; a standalone native connection editor window.
- **Object tree**: lazy-loaded database → tables / views / queries, category counts, refresh,
  context menus, table overview tab.
- **Query workspace**: per-connection tabs, native `ui/editor` SQL editor with syntax highlighting, database-aware
  completion, SQL formatting, Run / Run Selection / Cancel, a virtualized result grid that auto-loads the full result and pages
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
  Configure Anthropic or OpenAI-compatible providers, API keys and the default model in Settings.
- **Desktop integration**: light / dark / system theme, native menus and dialogs,
  single instance, `-con` / DBeaver-style command line, auto-update support via MyGo's updater.

## Tech stack

| Layer | Choice |
|---|---|
| Language | Go 1.27.4+ |
| Desktop framework | [MyGo](https://github.com/egoist/mygo) `v1.0.0-beta.16` for native Go UI, app lifecycle, single-instance handling, and second-launch argument forwarding |
| SQL editor | MyGo `ui/editor` with `editor.DefaultTheme` |
| Tables | MyGo `ui.Table` (query results, table data, structure lists) |
| State | MyGo `ui.Signal` / views; all service calls through the Go services layer |
| Storage | `modernc.org/sqlite` (pure Go), `zalando/go-keyring` |
| Drivers | MySQL / MariaDB / PostgreSQL / SQLite / DM plugins registered at compile time |
| Updates | MyGo `plugins/updater` (signed releases) |
| Desktop tooling | `go tool mygo` for live reload, UI checks, and release packaging |

Database drivers and business logic have no direct MyGo imports. Services use
`bridge/` where they need desktop events, dialogs, or other platform services.

## Build and run

Install Go 1.27.4 or newer and run these commands from the repository root. The
MyGo version is pinned in `go.mod` and the build is configured in `mygo.json`.

```bash
go tool mygo dev   # Run the desktop app with live reload
```

On macOS and Linux, build the release packages into `build/` with:

```bash
GOFLAGS=-tags=mygo_nowebview,production go tool mygo build
```

For Windows packaging, use the script in the next section. If you have Task
installed, `task dev` runs the app and `task build` selects the build command for
your platform.

The shared transparent icon is in `resources/icon.png`, and the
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
with standard permissions. When a release is available, review its notes in the update dialog.
Choosing **Install and Restart** triggers Windows UAC for an all-users install. After the update,
CatDB restarts as the original user.

Build the Windows installer with `bash scripts/build-windows.sh -platform windows/amd64`
(or `task build:windows`); the release workflow uses the same script. It installs a small
`makensis` wrapper that inserts the scope page before the destination page. A direct
`go tool mygo build` for Windows fails at packaging if that page is missing.

## Tests

```bash
go test ./internal/... ./plugins/... ./bridge/... .
go tool mygo vet .
go vet ./...
```

The first command is also available as `task test` and runs unit and contract
tests. Database integration tests use Docker:

```bash
go test -tags=integration ./internal/... ./plugins/...
```

## Project layout

```
main.go                 # wiring: storage, sessions, services, single instance, -con, app
bridge/                 # desktop integration: events, dialogs, theme, menus, updates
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

- [`ARCHITECTURE.md`](docs/ARCHITECTURE.md) — layering, driver contracts, data flow.
- [`AGENTS.md`](AGENTS.md) — repository conventions and verification commands.
- [`CHANGELOG.md`](CHANGELOG.md) — changes by release.
- [`docs/AGENT_DESIGN.md`](docs/AGENT_DESIGN.md) — AI agent design.
- [`docs/CLI_CON_DESIGN.md`](docs/CLI_CON_DESIGN.md) — DBeaver `-con` compatibility.
- [`docs/异构数据库同步与传输方案.md`](docs/异构数据库同步与传输方案.md) — cross-database sync plan.

## License

Apache-2.0. See [`LICENSE`](LICENSE).
