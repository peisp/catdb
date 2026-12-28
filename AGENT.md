# CLAUDE.md

> Claude Code 在本仓库工作时**必须先读本文件**。这里是工作规约（约束 + 约定 + 命令），不是功能说明。功能与设计见 `ARCHITECTURE.md`。

## 项目一句话

跨平台数据库管理工具（类 Navicat/DBeaver/TablePlus）。内置 MySQL / MariaDB / PostgreSQL / SQLite / 达梦（DM）驱动，均通过**编译期注册的 Go 接口插件**接入；新增数据库只需实现 `dbdriver` 契约（见 `ARCHITECTURE.md` §3）。

## 当前实现（MyGo native）

UI 使用 **MyGo 原生界面**（`github.com/egoist/mygo`，Go 直接绘制窗口，无 WebView、无前端构建链）。新增界面使用 MyGo 原生控件，不重新引入 Wails、WebView 或 Vue 前端。

- `main.go`：装配 storage / session / 设置 / 连接 / Agent 服务，处理单实例与 `-con`，启动 MyGo App。
- `internal/nativeapp/`：主窗口（隐藏标题栏 + 侧栏毛玻璃 + 记忆位置）、连接侧栏（真实数据、分组、右键菜单、连接/断开、状态）、工具栏、Tab 条、状态栏、原生菜单、明暗主题；
  连接编辑器子窗口（驱动 schema 动态表单、测试连接、密码保留/清除）；对象树（库 → 表/视图/查询，懒加载、计数、刷新）；
  查询工作区（多 Tab 且重启恢复（`ui.workspace` 快照；未保存的 SQL 与脏状态一并恢复，关闭单个 Tab 仍询问）、可横向滚动/右键移动的 Tab 条、一次确认的批量关闭、`ui/editor` SQL 编辑器（上下文感知补全：表/视图/列/库、自动别名与别名槽、CTE/子查询作用域、INSERT/SET 列过滤、JOIN ON 条件、ORDER/GROUP BY 选择别名、类型值、片段与方言函数；表/列/函数/别名 hover 与函数参数提示）、SQL 格式化、运行/选中/取消、EXPLAIN、手动事务、数据库/ Schema 命名空间下拉、虚拟化结果网格（自动加载全部结果 + 分页、行数、执行 SQL 与导出）、单表主键结果就地编辑与 Copy as INSERT/UPDATE、保存/打开 SQL、对象树联动）；
  表 Tab（数据分页浏览、WHERE/ORDER BY 过滤、多行选择 / 复制 TSV、双击单元格就地编辑 + Tab 换格、新增 / 批量删除行、设为 NULL、批量保存/放弃、无唯一键只读、右侧列抽屉（筛选 / 显示隐藏 / 点击定位列）与 DDL 侧栏（互斥）、结构编辑（打开即直接编辑；列 / 索引 / 外键 / 表选项分标签，索引为左侧列表 + 右侧主从编辑，列支持拖动排序；底部实时 SQL 预览与放弃 / 复制 / 应用，另有 DDL 标签页）、建表（默认带一列）、CSV/Excel/JSON/SQL 导出、CSV/Excel/JSON/SQL 导入）；
  数据库表总览 Tab（表列表、过滤、双击打开表、重命名 / 清空 / 删除表）；设置窗口（原生侧栏导航，通用含外观和语言，另有更新、关于、模型服务与默认模型、隐私与限额、模型定价、审计日志）；
  数据库编辑器（对象树新建 / 编辑数据库，驱动选项表单 + DDL 预览）；
  数据工具对话框（传输 / 结构同步 / 数据同步，源与目标可用当前表 Tab 预填；数据库下拉与表选择 sheet）；
  Agent 面板（主窗口内可拖动宽度，独立选择连接，隐藏后继续接收事件，查看历史不连接数据库；草稿会话（首条消息才落库）、抽屉内会话历史页（搜索 / 最后使用时间 / 重命名删除）、流式 Markdown（保留单换行、SQL 块可插入编辑器或新查询）、顶部连接 / 数据库 / Schema 选择、Enter 发送、@表行内高亮、补全和搜索多选、工具结果表（排序 / 复制 / 历史保留精简副本）、审批与计划、事务栏、底部输入区的模式 / 模型选择与写入权限、消息编辑重发、思考过程折叠、错误条、Trace、压缩上下文、跳转到 AI 设置，事件经 `agent:*`）。
- `bridge/`：小型防腐层，只服务不能 import 框架的 services：事件总线、原生对话框、主题应用、应用菜单重建、主窗口登记、单实例关闭守卫。剪贴板（`ui.Current().Clipboard()`）与语言（`mygo.App.SetLocale` + `locales` catalog）直接用 MyGo。
- **连接 live 状态**：`session.Manager` 的连接开关经 `connection:live-changed` 通知 UI；侧栏 live 标记、服务器信息与对象树跟随真实会话集合（查询/元数据/Agent/数据工具的懒连接也会点亮连接）。恢复的查询 Tab 不会自动连接；对未连接的连接执行 SQL 先询问“连接并执行”，元数据与补全加载也等到连接 live 后再开始。
- **系统能力**：MyGo `plugins/updater` 自动更新（About 下方菜单项；`mygo.json` 的 `updates` 指向 GitHub 发布，稳定/测试通道存 `updater.channel`，启动与设置切换时经 `bridge.SetUpdateChannel` 应用到 `mygo.Updater.SetPrereleases`）、单实例（`RequestSingleInstanceLock` + `OnSecondInstance`）、`-con` / DBeaver 命令行（`internal/cli` + `internal/launch`）、启动鉴权弹窗（`LaunchPasswordBroker` → `connection:password-request` → 原生密码对话框；Windows 走 `bridge.PromptPasswordNative` 的 Win32 对话框 + `SWT_Window0` marker，兼容堡垒机 UI 自动化）。
- **AI Agent**：`main.go` 装配 `agent.Engine`（`llmconfig.Resolve`）+ `AgentService` / `AgentSettingsService`；右侧面板消费 `agent:*` 事件并回写审批 / 计划 / 事务决策。
- **刻意不实现**：DBeaver 的 `-newInstance`（评估结论：单实例 + 共享 SQLite/钥匙串下不实现，识别并警告）。
- **刻意适配**：结果内联编辑只在“单表 SELECT + 结果含主键 + 非手动事务”时启用；发布流程用 `MYGO_UPDATER_PRIVATE_KEY` 签名并用 `mygo build -upload` 传到草稿 Release（macOS universal、Windows amd64/arm64、Linux amd64/arm64），版本说明取 `CHANGELOG.md` 对应版本小节；macOS/Windows 另传旧 Wails 命名（`darwin-*.dmg`、`windows-*-installer.exe`）的兼容资产，供 ≤ v0.2.5 的旧更新器识别。
- **刻意适配（连接侧栏）**：侧栏保留自绘，没有换成 `ui.Sidebar`——`ui.SidebarSection` 的分组头不能作为拖放目标，换控件会丢掉“把连接拖进分组”；`ui.Split` 等适用控件已经用上。
- **MyGo 1.0.0-beta.16（当前锁定版本）**：发布构建使用 `mygo_nowebview,production`，语言切换与剪贴板走 MyGo API；`production` 同时选择对 Wails3 兼容的 `catdb` 数据目录/钥匙串身份并关闭 Agent trace（仅 `dev` 使用隔离的 `catdb-dev`）；`go tool mygo skills` 提供与锁定版本一致的 agent 指南。构建输出在 `build/`（gitignored）。
- **Windows 安装范围**：`mygo.json` 的 `windows.installerInclude` 指向 `packaging/windows/installer.nsh`，`packaging/windows/installer-page.nsh` 是安装向导第一页（所有用户 / 仅当前用户；已有当前用户安装时预选当前用户，否则预选所有用户）。用 `scripts/build-windows.sh`（或 `task build:windows`）构建：`tools/nsiswrap` 的 `makensis` wrapper 在 `MUI_PAGE_DIRECTORY` 前插入该页；CI 的 Windows 构建也走此脚本。直接 `go tool mygo build` 缺少向导页时会终止打包，避免生成带独立弹窗的安装程序。所有用户安装需 UAC，写 `%ProgramFiles%\catdb`、HKLM 卸载项；静默安装默认当前用户，`/ALLUSERS` / `/CURRENTUSER` 指定范围。普通权限可检查全员安装的更新。选择「安装并重启」后，仅更新进程通过 UAC 提权，由 MyGo 验证签名并安装，主程序以原用户身份重启。
- **框架约束**：UI 使用 MyGo 原生控件；不要重新引入 Wails、WebView 或 Vue 前端。

## 技术栈（不要擅自替换）

- **后端/UI**：Go 1.27+，MyGo **锁定 `v1.0.0-beta.16`**（`go.mod` 与 `go tool mygo` 都钉死，禁止 `@latest`）。原生界面用 `ui` / `style` 包，经 `bridge/` 与 `internal/nativeapp/` 使用。
- **无前端构建链**：旧 Vue / Vite / Node 工程已删除；native UI 直接由 Go 绘制，没有 TypeScript 绑定。
- **多语言**：MyGo catalog（`locales/en.json` + `locales/zh-CN.json`，`go tool mygo generate` 生成 `locales/catalog_gen.go`），运行时用 `mygo.App.SetLocale` 切换；规约见下方「多语言（i18n）」。
- **UI 规范**：不维护自建设计 token/规范文件，外观一律用 MyGo 的推荐值——默认主题跟随桌面外观/强调色/对比度/字号（`mygo.Theme.SetSource`），颜色只用 `style.Palette`，控件只用 MyGo `ui` / `style`，SQL 编辑器用 `editor.DefaultTheme`。
- **SQL 编辑器**：native 用 `ui/editor`（SQL 高亮，主题用 `editor.DefaultTheme`，编辑器视图在 `internal/nativeapp/query/view.go`；补全的上下文分析与候选在 `sqlcontext.go` / `completion.go`，hover 与函数的参数提示在 `hover.go`）
- **自动更新**：MyGo 的 `plugins/updater`（签名更新 / 后台检查），发布配置在 `mygo.json` 的 `updates`
- **表格渲染**：native 表格统一用 `ui.Table`（查询结果、表数据、结构列表）
- **数据库驱动**：MySQL（`go-sql-driver/mysql`）、MariaDB（复用 mysqldrv）、PostgreSQL（`jackc/pgx/v5`）、SQLite（`modernc.org/sqlite`）、达梦 DM；都在 `plugins/` 下编译期注册。
- **本地配置存储**：`modernc.org/sqlite`（纯 Go，**禁止引入 CGO SQLite 驱动**）
- **凭据存储**：`github.com/zalando/go-keyring`
- **Excel 导出**：`github.com/xuri/excelize/v2`（用 StreamWriter）
- **SSH 隧道**：`golang.org/x/crypto/ssh`

## 常用命令

```bash
go tool mygo dev           # 热重载开发（原生窗口）
GOFLAGS=-tags=mygo_nowebview,production go tool mygo build   # 生产构建（.app / .dmg）：纯 native 应用不带 WebKit
task test                  # Go 单元测试 + 契约测试
task test:integration      # testcontainers 起真实 MySQL / MariaDB / PostgreSQL 的集成测试（需 Docker）
go tool mygo vet .         # 原生 UI 静态检查：binding 外/里面读信号、view 外造元素、goroutine 里的 ui.Current()、binding/Effect/goroutine 里写信号、Watch/Effect 先读普通值、不稳定的 For key、style 里会 panic 的动态值
go tool mygo generate .    # 生成 locales/catalog_gen.go（改了 locales/*.json 之后必须跑）
go tool mygo i18n check .  # 校验 catalog：解析、参数、复数、缺失
go tool mygo skills        # 与 go.mod 锁定版本一致的 agent 指南（maintenance / native-modules / automation）
go vet ./...
```

> native UI 没有 TypeScript 绑定：视图直接调用 Service。

## 目录结构（新增代码放对位置）

```
bridge/             # 防腐层：只服务不能 import 框架的 services（事件、对话框、主题、语言/菜单重建、单实例/主窗口登记）
internal/
  nativeapp/        # 原生 UI 装配层：New/Start、窗口、菜单、工具栏、状态栏、对话框聚合、启动鉴权
    core/           # App/Deps、服务接口、全部状态类型（连接侧栏 model、对象树、Tab 模型在 tab/）、跨功能动作 Actions
    tab/            # Tab 与表的状态模型及其纯逻辑（结果复制/行内编辑），不依赖 core
    widgets/        # 主题别名、数据网格助手、图标、共用小部件与样式
    sidebar/        # 连接侧栏视图、分组/连接右键菜单与其对话框
    workspace/      # Tab 条、空状态、Tab 关闭/移动、Tab 级对话框
    query/          # 查询 Tab：运行/事务/保存/补全/建议/结果行内编辑与视图
    table/          # 表 Tab 的逻辑与结构编辑（列/索引/外键/表选项）
    tableview/      # 表 Tab 的视图（数据网格、单元格编辑、结构侧栏）
    structureview/  # 结构编辑视图
    tables/         # 数据库表总览 Tab
    tree/           # 对象树
    agent/          # Agent 面板
    settings/       # 设置窗口（外观/AI/审计/定价）
    conneditor/     # 连接编辑器与数据库编辑器
    datatools/      # 数据工具与导入导出
  dbdriver/         # 统一抽象接口（Driver/Connection/Querier/Metadata/Dialect/Editor…）—— 接口是承重墙，改前先看 ARCHITECTURE.md
  registry/         # 编译期驱动注册表
  core/             # 会话/连接管理器、动态扫描器、结构 diff、数据同步归并、SQL 脚本切分
  services/         # Service：Connection/Query/Metadata/Edit/Transfer/Sync/Settings/Agent…
  agent/            # Agent 业务核心：多轮工具循环、安全五闸、提示词、任务事务
  agenttrace/       # Agent 交互 Trace（dev）
  llm/              # Provider 抽象 + anthropic / openaicompat 适配
  llmconfig/        # Provider 配置与解析
  cli/              # DBeaver 风格命令行解析与翻译
  launch/           # 命令行启动执行（连接/打开 SQL/鉴权）
  sqlclass/         # 通用 SQL 语句分类
  sqlformat/        # SQL 格式化
  storage/          # 连接配置(SQLite)、keyring 凭据、Agent 会话/审计
  tunnel/           # SSH 隧道（含 pgx LookupFunc 处理）
locales/            # 语言目录（MyGo catalog）：en.json + zh-CN.json，`go tool mygo generate .` 生成 catalog_gen.go
plugins/
  plugins_all.go    # 包文档
  plugins_<name>.go # 每驱动一个 build-tag 匿名导入（如 plugins_mysql.go: //go:build !no_mysql）
  mariadbdrv/ mysqldrv/ postgresdrv/ sqlitedrv/ dmdrv/  # 编译期驱动插件
```

`internal/nativeapp/` 的子包**只允许单向依赖**：`tab` ← `core` ← `widgets` ← 各功能包 ← `sidebar`/`workspace` ← 根包。`tab` 不 import `core`（core 因 App 字段引用它）；`core` 不 import 任何功能包。功能包之间按功能树直接 import（例如 `tableview` → `table` → `query`），不能成环；环由编译器发现。**跨功能动作**（打开查询 Tab、显示设置、刷新对象树、选择连接等）统一走 `core.Actions` 接口，由根包 `actions.go` 实现——不要为了让功能包调用根包函数而给 `App` 加方法。

这样分包是为了构建缓存：Go 的缓存按包存编译归档，改一个文件只重编它所在的包。拆开后改侧栏不再重编整个工作区，单次构建的缓存增量从约 120 MB 降到 15–35 MB。

## 铁律（违反会埋雷，务必遵守）

1. **UI 层与业务层隔离**：`github.com/egoist/mygo` 只允许出现在 `bridge/`、`internal/nativeapp/`（含子包）和生成的 `locales/` 里。Service/core/plugins 不得 import 框架。`bridge/` 是给不能 import 框架的 services 用的防腐层（事件总线、原生对话框、主题/语言应用、应用菜单重建、主窗口登记、单实例关闭守卫）；剪贴板/Toast/`Post` 直接用 `ui.Current()`（主题偏好由 services 经 `bridge.ApplyTheme` 落到 `mygo.Theme.SetSource`）。
2. **原生 UI 主线程规则（MyGo 模型）**：视图（`func()`）只在窗口打开时跑一次，组件就是普通函数、需要什么用参数传；信号（`ui.Signal`）是唯一状态，只在事件处理器里写；结构变化用 `ui.Show/For/Dynamic`，不要用只跑一次的 `if`/`for`。**启动 goroutine 之前**先取 `c := ui.Current()`，再用 `c.Post(...)` 回主线程写信号——禁止在 goroutine 或 `init` 里调 `ui.Current()`，也禁止在 goroutine 里造元素（会 panic）。元素/分支消失时用 `ui.OnCleanup` 取消它启动的活。
3. **长任务必须吃 ctx**：Service 方法首参 `context.Context`，查询一律 `QueryContext/ExecContext(ctx, ...)`。用户取消 → ctx 取消 → 查询中断。禁止写不可取消的阻塞查询。
4. **SQL 一律参数化**：永远用占位符 + args，**禁止字符串拼接用户值**。表数据的 UPDATE/DELETE **必须基于主键/唯一键**；探测不到唯一键的表 → 标记只读，不生成写语句。
5. **大结果集**：后端分批 fetch（`ResultSet.Next(batch)`），行数据用 `[][]any` 数组（不是 `map[string]any`），列元数据单独传一次；**渲染交给虚拟化控件**——`ui.Table`/`ui.List`/`ui.Tree` 只挂载可见行，整份结果放进信号不会撑爆布局，内存上限由分页和行数上限控制（增量取页用 `EndReached`，不要自己手写窗口化）；列很多（宽表、结果集）再加 `VirtualColumns()`。大导出走**流式写文件**。
6. **抽象层不绑定 `database/sql` 类型**：`dbdriver` 接口用自定义 `ResultSet/ColumnMeta`，这样 MySQL 插件内部可用 `*sql.DB`、PostgreSQL 插件可用 pgx 原生。改接口前先读 ARCHITECTURE.md 的契约说明。
7. **驱动靠 `init()` 注册**：新驱动在自己包的 `init()` 里 `registry.Register(...)`，并在 `plugins/plugins_<name>.go` 匿名导入（带 `//go:build !no_<name>`）。不要写运行时动态加载（go plugin / Goja），那不是本项目主线。
8. **密码绝不明文落盘**：连接配置（host/port/user/options）存 SQLite，密码只进 keyring。代码评审看到明文密码持久化直接拒绝。
9. **并发隔离**：事务/独占操作走会话管理器分离的独立连接（`Manager.OpenDedicated`），事务期间该物理连接不被共享池借调。不要把未提交事务放在共享连接池上裸跑。
10. **平台与构建**：交付目标是 Windows + macOS（**macOS 13 起**：MyGo 1.0 的默认最低版本，Go 程序本身就要求 13），发布矩阵同时产出 Linux amd64/arm64 构建。MyGo 自绘 UI 在 Linux（OpenGL/Vulkan）和手机端同样能跑，但**不为非交付目标写平台特例**。硬约束是 `CGO_ENABLED=0`：依赖必须是纯 Go（`modernc.org/sqlite`，禁止 cgo 的 SQLite），这样任何机器都能交叉编译。本项目窗口全是 native UI，发布/打包构建带 `-tags=mygo_nowebview,production`（`GOFLAGS=-tags=mygo_nowebview,production go tool mygo build`，见 `Taskfile.yml`、`scripts/build-windows.sh`、`.github/workflows/release.yml`），别让 WebKit 进产物；缺 `production` 会误用 `catdb-dev` 数据身份。
11. **UI 外观用 MyGo 的推荐值**：不自建主题色板/字阶/控件样式，也不新增自建设计规范文件。外观由 `mygo.Theme.SetSource` 指定（light/dark/system，窗口不调 `SetTheme`），颜色只用 `style.Palette` 的 token（`internal/nativeapp/widgets/theme.go` 里的 `color*` 是它们的语义别名），控件与对话框用 MyGo `ui`，SQL 配色用 `editor.DefaultTheme`；尺寸用主题的 `Radius/FontSize/Spacing` 与 `Theme.Space/Rem`（`internal/nativeapp/widgets/theme.go` 的 `fs/gap/pad/tracking` 已按主题取值，新样式沿用它，别写裸字号/间距）。需要新外观先看 MyGo 的 `docs/ui/`。
12. **数据库差异只落在两处**：针对特定数据库类型的行为/SQL 方言/quirk，只能写在 ① `dbdriver` 接口层的通用原语（由 `Capabilities`/`Dialect`/可选扩展接口如 `DatabaseRouter` 驱动，例：`NamespacedQuerier`）或 ② 对应驱动插件内部。`core`/`services`/`agent` 等通用层**禁止**出现 `if driver == "mysql"` 式分支或手写方言 SQL——发现通用层缺能力时，先在接口层补通用原语，再让驱动实现契约。目标：新数据库接入只需实现驱动契约，通用层零改动。

## 多语言（i18n）

> 文案目录是 **MyGo catalog**：`locales/en.json`（源语言）+ `locales/zh-CN.json`，由 `go tool mygo generate .` 生成 `locales/catalog_gen.go`（typed 访问器，**DO NOT EDIT**）。用户偏好存 `app_settings["ui.locale"]`，运行时切换、无需重启。

**第一原则：任何用户可见文案都必须走 catalog，禁止硬编码——中文和英文都不行。** 英文硬编码"看着没问题"，但切到中文不会变，等同漏译。

### 目录与生成
- 键用下划线分段（`table_renameFailed`），生成器把键变成函数名（`TableRenameFailed`）；参数写 `{name}`，生成器按出现顺序给出 typed 参数：`locales.TableRenamed(name string)`。
- 源语言在 `mygo.json` 的 `"i18n": {"dir": "locales", "source": "en"}`。加一条文案 = **两个 catalog 都加** + `go tool mygo generate .`；`go tool mygo i18n check .` 校验解析、参数、复数形式和缺失条目。
- 消息文本按 MyGo catalog 的引号规则解析：两个单引号只算一个（要显示 SQL 的 `DEFAULT ''` 就写 `DEFAULT ''''`），`'{'` 是字面花括号；普通撇号（`don't`）不用转义。
- `locales/catalog_gen.go` 要提交：`main.go` 空导入 `_ "catdb/locales"` 把语言注册给 MyGo。

### 在视图里用
- 静态文案直接用生成的访问器：`ui.Text(locales.SidebarTitle())`、`ui.Button(locales.CommonSave())`。
- **文案会随语言就地更新**：`i18n.Say` 让 MyGo 在语言变化时就地重说这句文案；如果消息被存进信号、拼接或另作他用，MyGo 会把整个视图重挂一次（状态留在 App 的信号里，不会丢）。**不要**为了切语言重建窗口。
- 运行时拼出来的键（驱动 schema 的字段/分组、类型分组）用 `locales.Say(key, args)`：catalog 里查不到时它返回 key 本身，调用方再回退驱动给的英文基线。
- 应用菜单是原生控件、只构建一次：`bridge.SetLocale` 会调用 `bridge.SetMenuRebuilder` 注册的重建函数。

### 切换与启动
- `SettingsService.SetLocale` 持久化后调 `bridge.SetLocale(tag)` → `mygo.App.SetLocale(tag)`（MyGo 自己的菜单/控件/对话框一起换语言）+ 重建应用菜单；窗口内容由 MyGo 就地重说或重挂。
- 启动：`main.go` 读 `app_settings["ui.locale"]` 交给 `bridge.InitLocale`；空字符串就是「跟随系统」（`mygo.App.SetLocale("")`），不要再把它解析成具体语言——那会把系统语言固定下来。`bridge.CurrentLocale` 读 `mygo.App.ChosenLocale` / `App.Locale`，不另存一份。

### 本地化边界
- **Go 侧不要塞本地化文案**：用户可见的错误/状态从 service 返回**稳定 slug**（如 `fetch-failed`），视图映射到 catalog 条目；纯技术/日志错误保持英文。
- **驱动 `ConnectionSchema` 保持 locale 无关**：`Group` 用稳定 key（`general/advanced/ssl/ssh`），`Label`/`Help` 是英文基线；视图按 key 查 catalog 并**回退驱动英文**（未来驱动没有对应条目也能显示）。

## 代码风格

- Go：标准 `gofmt`/`go vet`；错误用 `fmt.Errorf("...: %w", err)` 包装并传递；公共接口写文档注释。
- **单元测试只写重要功能与必要场景**：核心逻辑、接口契约与边界、出过问题的回归点必须有测试；琐碎实现、纯样式细节、重复路径不写测试。断言行为，不复述实现，不为了覆盖率凑数。
- 提交前：`task test` 必须绿；改了驱动接口要让契约测试套件全过。
- 代码尽量简洁易读，不写多余的抽象和注释。
- **无关代码不要动**：只改问题涉及的代码，不顺手重构或格式化无关部分。

## 写代码前的自检清单

- [ ] 这段逻辑该放哪一层？（看上面目录结构）
- [ ] 涉及查询吗？带 ctx 了吗？参数化了吗？
- [ ] 涉及 MyGo API 吗？是不是该放在 `internal/nativeapp/`（含子包）或 `bridge/`？
- [ ] 在视图里读信号了吗？是不是应该把信号/函数交给属性绑定（否则只读一次）？
- [ ] 在 goroutine 里写信号了吗？是不是应该 `c.Post` / `bridge.Post`？
- [ ] 涉及新驱动吗？接口实现全了吗？契约测试过吗？
- [ ] 有新增/改动用户可见文案吗？加了 catalog 条目吗（en + zh-CN 都要）？跑过 `go tool mygo generate .` 吗？（看「多语言（i18n）」）
- [ ] 改了重要功能、契约或修了 bug 吗？补了对应的单元测试吗（只测重要功能与必要场景，不堆琐碎用例）？

## 不确定时

- 有不确定的问题就问用户，不要自己猜
- 接口语义、数据流、设计取舍 → 读 `ARCHITECTURE.md`
- 任何外观/交互怎么做才"像原生" → 用 MyGo 的默认主题与控件，细节读模块源码 `docs/ui/`
- MyGo API 细节 → 先跑 `go tool mygo skills`（指南与 `go.mod` 锁定的版本一致，不在仓库里存副本）；要看实现或完整文档再读 `go list -m -f '{{.Dir}}' github.com/egoist/mygo` 下的 `docs/` 与 `examples/`，**不要凭记忆**（beta 版 API 仍在变）
