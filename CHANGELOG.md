# Changelog

## 0.3.0-beta.12

- Keep the pinned workspace tab visible while other tabs scroll horizontally.
  The mouse wheel scrolls the tab strip sideways, and long table names show
  an ellipsis with the full name available on hover.
- Keep the update indicator and app version on the same line. Long connection
  details truncate within their own space so status bar labels stay readable.

## 0.3.0-beta.11

- Build the Windows x64 and ARM64 installers on a Windows x64 runner.
- Build the macOS universal installer and Linux packages on an Intel macOS runner.

## 0.3.0-beta.7

- Windows all-users installations can check for updates without administrator
  permissions. Windows requests approval when you choose Install and Restart.
  After installation, catdb restarts as the original user.

## 0.3.0-beta.4

- Refined the native AI agent panel, SQL tool workflow, and settings navigation.
- Added a Windows installer page for choosing a per-user or all-users install.
- Restored compatibility with existing Windows launch and automation workflows.
- Preserved the existing catdb data and keyring identity in packaged builds.
- Hid the settings window title text on Windows and Linux.

## 0.3.0-beta.1

- First beta of the MyGo native build, replacing the Wails web UI.
- MySQL, MariaDB, PostgreSQL, SQLite and DM drivers, with a connection
  sidebar, object tree, query workspace, table browser and table structure
  editor.
- Signed in-app updates through MyGo's updater, with a stable and a beta
  channel.

## 0.3.0

- Native MyGo interface replacing the Wails web UI.
- MySQL, MariaDB, PostgreSQL, SQLite and DM drivers, with a connection
  sidebar, object tree, query workspace, table browser and table structure
  editor.
- Signed in-app updates through MyGo's updater, with a stable and a beta
  channel.
