# Changelog

<!--
For each new release, add a section at the top using this format.
新版说明请在同一个版本小节中编写中文和英文，供 GitHub 和应用内更新提示共用。

## <version>

### 中文

- 写明这一版本对用户可见的变动。

### English

- Describe the same changes in English.
-->

## 0.3.1

### 中文

- 检查更新时，双语发布说明只显示与应用界面语言对应的小节。旧版本只有一种语言的说明时，显示原文。
- 数据工具统一了选表交互，并改善了同步窗口的布局稳定性。

### English

- When you check for updates, bilingual release notes appear in the app’s display language. Older notes published in a single language appear as written.
- Data tools now use a consistent table picker, and the sync window keeps its layout stable.

## 0.3.0

### 中文

- CatDB 改用 MyGo 原生界面，窄窗口下可收起侧栏，在连接列表和编辑器之间切换。
- 支持 MySQL、MariaDB、PostgreSQL、SQLite 和达梦，可浏览数据库对象、执行 SQL、查看表数据和编辑表结构。
- 应用内提供稳定版和测试版两个签名更新渠道。

### English

- CatDB now uses a native MyGo interface. In narrow windows, collapse the sidebar to switch between the connection list and the editor.
- MySQL, MariaDB, PostgreSQL, SQLite and DM drivers, with a connection
  sidebar, object tree, query workspace, table browser and table structure
  editor.
- Signed in-app updates through MyGo's updater, with a stable and a beta
  channel.

## 0.3.0-beta.13

### 中文

- Windows 所有用户安装可在请求管理员授权前查看更新说明。
- 修复 SQL 格式化对 `@` 变量、运算符、数据库链接和账户语法的处理。
- 侧栏数据库筛选按钮仅在筛选框打开时高亮。
- 更新应用图标和中英文项目文档。

### English

- Review update notes before granting administrator approval on Windows all-users installations.
- Preserve `@` variables, operators, database links and account syntax when formatting SQL.
- Highlight the sidebar database filter button only while the filter is open.
- Refresh the application icon and the English and Simplified Chinese project documentation.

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
