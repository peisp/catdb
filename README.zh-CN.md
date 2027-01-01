<p align="center">
  <img src="resources/icon.png" alt="CatDB 标志" width="112" height="112">
</p>

<h1 align="center">CatDB</h1>

<p align="center">基于 MyGo 桌面应用框架的跨平台数据库客户端。</p>

<p align="center">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-blue?style=flat-square" alt="macOS、Windows 和 Linux">
  <img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square&amp;logo=go&amp;logoColor=white" alt="Go 1.27.4">
  <img src="https://img.shields.io/badge/Desktop-MyGo-4B32C3?style=flat-square" alt="MyGo 桌面应用框架">
  <img src="https://img.shields.io/badge/license-Apache--2.0-green?style=flat-square" alt="Apache 2.0 许可证">
</p>

<p align="center">
  <a href="#下载">下载</a> · <a href="README.md" lang="en">English</a>
</p>

CatDB 通过编译期驱动插件支持 MySQL、MariaDB、PostgreSQL、SQLite 和 DM（达梦）。
你可以编写和执行 SQL、浏览和编辑表数据及表结构，也可以在不同数据库之间传输或同步数据。

## 下载

在 [GitHub Releases](https://github.com/peisp/catdb/releases) 下载对应平台的安装包。

| 平台 | 发布包 |
|---|---|
| macOS | 通用 DMG，支持 Apple 芯片和 Intel 芯片 |
| Windows | x64 和 ARM64 安装程序 |
| Linux | x64 和 ARM64 软件包 |

在设置中选择稳定版或测试版更新通道，再点击「检查更新」。测试版通道也会提供预发布版本。

## 功能

- **连接管理**：新建 / 编辑 / 分组 / 测试；配置保存在 SQLite，已保存的密码存入系统钥匙串；支持 SSL 与
  SSH 隧道；独立的原生连接编辑器窗口。
- **对象树**：库 → 表 / 视图 / 查询，懒加载、分类计数、刷新、右键菜单、表总览 Tab。
- **查询工作区**：每连接多 Tab，原生 `ui/editor` SQL 编辑器（语法高亮、基于数据库结构的补全、SQL 格式化、运行 / 运行选中 / 取消），
  虚拟化结果网格（自动加载全部结果并分页，默认每页 500 行，可选 200 / 500 / 1000 / 全部），
  底部显示行数、执行过的 SQL（可复制）与导出（CSV / Excel / JSON / SQL）；保存 / 打开 SQL，
  复制单元格。
- **表浏览与编辑**：分页、WHERE / ORDER BY 过滤、按需统计行数、双击单元格就地编辑、
  设为 NULL、新增 / 删除行、批量保存 / 放弃；无唯一键的表只读。
- **结构编辑**：直接编辑列、索引（列表 + 右侧列编辑器）、外键和数据库支持的
  表选项（MySQL / MariaDB 的引擎 / 字符集 / 排序规则，以及可用时的注释），同一份草稿在底部
  实时显示 SQL 预览，另有 DDL 标签页；建表复用同一编辑器并实时预览 `CREATE TABLE`。
- **导入导出**：流式导出 CSV / Excel / JSON / SQL（表与查询），导入 CSV / Excel / JSON / SQL。
- **数据工具**：传输、结构同步、数据同步；破坏性操作默认关闭。
- **AI 助手**：主窗口右侧 Agent 面板，会话、流式 Markdown、工具结果表、审批 / 计划、
  任务事务提交 / 回滚和会话模型切换。在设置中配置 Anthropic 或 OpenAI 兼容服务、API 密钥和默认模型。
- **桌面集成**：明暗 / 跟随系统主题、原生菜单与对话框、单实例、
  `-con` / DBeaver 风格命令行、MyGo 自动更新支持。

## 技术栈

| 层 | 选择 |
|---|---|
| 语言 | Go 1.27.4+ |
| 桌面框架 | [MyGo](https://github.com/egoist/mygo) `v1.0.0-beta.16`，负责原生 Go 界面、应用生命周期、单实例管理和二次启动参数转发 |
| SQL 编辑器 | MyGo `ui/editor` + `editor.DefaultTheme` |
| 表格 | MyGo `ui.Table`（查询结果、表数据、结构列表） |
| 状态 | MyGo `ui.Signal` / 视图；业务调用统一走 Go services |
| 存储 | `modernc.org/sqlite`（纯 Go）、`zalando/go-keyring` |
| 驱动 | MySQL / MariaDB / PostgreSQL / SQLite / DM 编译期插件 |
| 更新 | MyGo `plugins/updater`（签名发布） |
| 桌面工具链 | `go tool mygo` 提供热重载、UI 静态检查和发布打包 |

数据库驱动和业务逻辑不直接导入 MyGo。服务层需要发出桌面事件、调用系统对话框或使用其他桌面能力时，
通过 `bridge/` 接入。

## 构建与运行

安装 Go 1.27.4 或更新版本，在仓库根目录执行以下命令。`go.mod` 锁定 MyGo 版本，
`mygo.json` 保存构建配置。

```bash
go tool mygo dev   # 启动桌面应用并启用热重载
```

在 macOS 或 Linux 上执行以下命令，打包产物会输出到 `build/`。

```bash
GOFLAGS=-tags=mygo_nowebview,production go tool mygo build
```

Windows 打包请使用下一节的脚本。已安装 Task 时，可以用 `task dev` 启动应用，
用 `task build` 执行当前平台的打包命令。

通用透明图标为 `resources/icon.png`，macOS 应用包使用白底图标
`packaging/macos/AppIcon.icns`。
打包构建使用 `production` 应用身份（`catdb`）读写 SQLite 数据和系统钥匙串，与 Wails3
版本一致；`go tool mygo dev` 继续使用隔离的 `catdb-dev` 身份。

### Windows 安装范围

Windows 安装向导第一页选择安装范围：**所有用户**会安装到 `%ProgramFiles%\catdb`，创建所有用户的
开始菜单快捷方式和 HKLM 卸载项，并请求管理员权限；**仅当前用户**沿用
`%LOCALAPPDATA%\Programs\catdb` 的当前用户安装。已有当前用户安装时预选“仅当前用户”，否则预选
“所有用户”。静默安装默认仍为当前用户，传入 `/ALLUSERS` 改为所有用户，传入 `/CURRENTUSER`
强制当前用户。所有用户安装可以用普通权限检查更新。发现新版本时，可先在更新对话框中查看版本说明。
在所有用户安装中选择「安装并重启」后，Windows 会请求管理员授权。更新完成后，CatDB 以原用户身份重启。

请用 `task build:windows`（或 `bash scripts/build-windows.sh -platform windows/amd64`）构建
Windows 安装包；发布 workflow 用的是同一个脚本。它会构建一个小型 `makensis` wrapper，把安装范围页
插到目标目录页之前。直接运行 `go tool mygo build` 构建 Windows 安装包时，缺少该页会导致打包失败。

## 测试

```bash
go test ./internal/... ./plugins/... ./bridge/... .
go tool mygo vet .
go vet ./...
```

第一条命令运行单元测试和驱动契约测试，也可通过 `task test` 执行。数据库集成测试需要 Docker。

```bash
go test -tags=integration ./internal/... ./plugins/...
```

## 目录

```
main.go                 # 装配 storage / session / services；单实例、-con、启动 App
bridge/                 # 桌面集成：事件、对话框、主题、菜单、更新
internal/nativeapp/     # 原生 UI：主窗口、连接编辑器、设置、Agent 面板
internal/services/      # UI 使用的服务（连接 / 查询 / 元数据 / 编辑 / 传输 / 同步 / Agent）
internal/dbdriver/      # 驱动契约（Driver / Querier / Metadata / Dialect / Editor）
internal/core/          # 会话、扫描器、结构 diff、数据同步、SQL 脚本切分
internal/agent/         # AI Agent 循环、安全闸、提示词、任务事务
internal/llm/           # Provider 抽象 + Anthropic / OpenAI 兼容适配
internal/storage/       # SQLite 配置 + keyring 凭据 + Agent 会话/审计
plugins/                # MySQL / MariaDB / PostgreSQL / SQLite / DM 驱动
```

## 文档

- [`ARCHITECTURE.md`](docs/ARCHITECTURE.md) — 分层、驱动契约与数据流。
- [`AGENTS.md`](AGENTS.md) — 开发约定与验证命令。
- [`CHANGELOG.md`](CHANGELOG.md) — 各版本的变更记录。
- [`docs/AGENT_DESIGN.md`](docs/AGENT_DESIGN.md) — AI Agent 设计。
- [`docs/CLI_CON_DESIGN.md`](docs/CLI_CON_DESIGN.md) — DBeaver `-con` 兼容方案。
- [`docs/异构数据库同步与传输方案.md`](docs/异构数据库同步与传输方案.md) — 跨库同步方案。

## 许可证

Apache-2.0，见 [`LICENSE`](LICENSE)。
