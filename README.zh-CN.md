# CatDB

[English](README.md) | **简体中文**

> 跨平台数据库管理工具，原生 Go UI。

**中 / 英** 界面 · MySQL / MariaDB / PostgreSQL / SQLite / DM（达梦）通过编译期驱动插件接入。

![platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows-blue)
![go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![mygo](https://img.shields.io/badge/UI-MyGo%20native-4B32C3)
![license](https://img.shields.io/badge/license-Apache--2.0-green)

> **原生 UI**：catdb 使用 **MyGo 原生界面**（全 Go，无 WebView）。
> 分层与驱动契约见 [`ARCHITECTURE.md`](ARCHITECTURE.md)，仓库规约与当前实现见
> [`CLAUDE.md`](AGENT.md)。

## 功能

- **连接管理**：新建 / 编辑 / 分组 / 测试；配置存 SQLite，密码只进系统钥匙串；支持 SSL 与
  SSH 隧道；独立的原生连接编辑器窗口。
- **对象树**：库 → 表 / 视图 / 查询，懒加载、分类计数、刷新、右键菜单、表总览 Tab。
- **查询工作区**：每连接多 Tab，原生 `ui/editor` SQL 编辑器（高亮、运行 / 运行选中 / 取消），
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
  任务事务提交 / 回滚和会话模型切换。模型服务、密钥与默认模型在设置中统一管理。
- **桌面集成**：明暗 / 跟随系统主题、运行时切换语言、原生菜单与对话框、单实例、
  `-con` / DBeaver 风格命令行、MyGo 自动更新支持。

## 技术栈

| 层 | 选择 |
|---|---|
| 语言 | Go 1.27+ |
| UI | [MyGo](https://github.com/egoist/mygo) `v1.0.0-beta.16`（原生 Go 绘制窗口，版本锁定） |
| SQL 编辑器 | MyGo `ui/editor` + `editor.DefaultTheme` |
| 表格 | MyGo `ui.Table`（查询结果、表数据、结构列表） |
| 状态 | MyGo `ui.Signal` / 视图；业务调用统一走 Go services |
| 存储 | `modernc.org/sqlite`（纯 Go）、`zalando/go-keyring` |
| 驱动 | MySQL / MariaDB / PostgreSQL / SQLite / DM 编译期插件 |
| 更新 | MyGo `plugins/updater`（签名发布） |

不再依赖 Vue、WebView 或 Node.js 工具链。

## 构建与运行

```bash
go tool mygo dev       # 原生窗口 + 热重载
GOFLAGS=-tags=mygo_nowebview,production go tool mygo build   # 打包（macOS 生成 .app / .dmg，输出到 build/）
task test              # Go 单元 + 契约测试
go tool mygo vet .     # 原生 UI 检查（信号、视图生命周期）
go vet ./...
```

需要 Go 1.27+。`go.mod` 锁定 `go tool mygo` 的版本，构建配置在 `mygo.json`。
通用透明图标为 `resources/icon.png`，macOS 应用包使用白底图标
`packaging/macos/AppIcon.icns`。
打包构建使用 `production` 应用身份（`catdb`）读写 SQLite 数据和系统钥匙串，与 Wails3
版本一致；`go tool mygo dev` 继续使用隔离的 `catdb-dev` 身份。

### Windows 安装范围

Windows 安装向导第一页选择安装范围：**所有用户**会安装到 `%ProgramFiles%\catdb`，创建所有用户的
开始菜单快捷方式和 HKLM 卸载项，并请求管理员权限；**仅当前用户**沿用
`%LOCALAPPDATA%\Programs\catdb` 的当前用户安装。已有当前用户安装时预选“仅当前用户”，否则预选
“所有用户”。静默安装默认仍为当前用户，传入 `/ALLUSERS` 改为所有用户，传入 `/CURRENTUSER`
强制当前用户。所有用户安装可以用普通权限检查更新。选择「安装并重启」后，Windows 会请求
管理员授权，更新完成后应用以原用户身份重启。

请用 `task build:windows`（或 `bash scripts/build-windows.sh -platform windows/amd64`）构建
Windows 安装包；发布 workflow 用的是同一个脚本。它会构建一个小型 `makensis` wrapper，把安装范围页
插到目标目录页之前。直接运行 `go tool mygo build` 构建 Windows 安装包时，缺少该页会导致打包失败。

## 目录

```
main.go                 # 装配 storage / session / services；单实例、-con、启动 App
bridge/                 # MyGo 防腐层：事件、对话框、主题、语言、菜单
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

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — 分层、驱动契约与数据流。
- [`CLAUDE.md`](AGENT.md) — 仓库规约与当前实现说明。
- [`docs/AGENT_DESIGN.md`](docs/AGENT_DESIGN.md) — AI Agent 设计。
- [`docs/CLI_CON_DESIGN.md`](docs/CLI_CON_DESIGN.md) — DBeaver `-con` 兼容方案。
- [`docs/异构数据库同步与传输方案.md`](docs/异构数据库同步与传输方案.md) — 跨库同步方案。

## License

Apache-2.0，见 [`LICENSE`](LICENSE)。
