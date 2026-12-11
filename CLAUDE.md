# CLAUDE.md

> Claude Code 在本仓库工作时**必须先读本文件**。这里是工作规约（约束 + 约定 + 命令），不是功能说明。功能与设计见 `ARCHITECTURE.md`。

## 项目一句话

跨平台数据库管理工具（类 Navicat/DBeaver/TablePlus）。当前只支持 **MySQL**；其他数据库通过**编译期注册的 Go 接口插件**扩展。

**正在从 Wails v3 + Vue 3 迁移到 MyGo native UI**（`github.com/egoist/mygo`，Go 绘制原生界面），见下方「迁移现状」。

## 迁移现状（MyGo native，进行中）

已完成 **M1–M12**：主窗口、连接与对象树、查询工作区、表浏览与编辑、数据编辑、结构编辑、系统能力、数据工具、索引/外键、Agent 面板、表选项与建表、Excel/JSON 导入、DBeaver `-f`、表重命名/清空/删除、数据库编辑器、Agent 打磨（范围/@表/grants/编辑重发/Trace/压缩）、AI 设置、EXPLAIN、手动事务、Tab 级数据库选择。剩余见「未迁移」。

- `main.go`：装配 storage / session / 设置 / 连接服务，启动 MyGo App。
- `internal/nativeapp/`：主窗口（隐藏标题栏 + 毛玻璃 + 记忆位置）、连接侧栏（真实数据、分组、右键菜单、连接/断开、状态）、工具栏、Tab 条、状态栏、原生菜单、明暗主题；
  连接编辑器子窗口（驱动 schema 动态表单、测试连接、密码保留/清除）；对象树（库 → 表/视图/查询，懒加载、计数、刷新）；
  查询工作区（多 Tab 且重启恢复（`ui.workspace` 快照）、可横向滚动/右键移动的 Tab 条、一次确认的批量关闭、`ui/editor` SQL 编辑器 + 关键字/方言函数/表/列补全、SQL 格式化、运行/选中/取消、EXPLAIN、手动事务、数据库/ Schema 命名空间下拉、虚拟化结果网格 + 分页、单表主键结果就地编辑与 Copy as INSERT/UPDATE、保存/打开 SQL、对象树联动）；
  表 Tab（数据分页浏览、WHERE/ORDER BY 过滤、多行选择 / 复制 TSV、双击单元格就地编辑 + Tab 换格、新增 / 批量删除行、设为 NULL、批量保存/放弃、无唯一键只读、列面板与 DDL 侧栏、列 / 索引 / 外键 / 表选项结构编辑 + ALTER 预览、建表、CSV/Excel/JSON/SQL 导出、CSV/Excel/JSON/SQL 导入）；
  数据库表总览 Tab（表列表、过滤、双击打开表、重命名 / 清空 / 删除表）；设置窗口（外观 / 语言 / 更新 / 关于 / AI Provider、默认模型、隐私与限额、审计日志、模型定价）；
  数据库编辑器（对象树新建 / 编辑数据库，驱动选项表单 + DDL 预览）；
  数据工具对话框（传输 / 结构同步 / 数据同步，源与目标可用当前表 Tab 预填；数据库下拉与表选择 sheet）；
  Agent 面板（主窗口内可拖动宽度，不新开窗口；草稿会话（首条消息才落库）、会话历史对话框（搜索 / 最后使用时间 / 重命名删除）、流式 Markdown（保留单换行、SQL 块可插入编辑器或新查询）、Enter 发送、@表内联补全、工具结果表（排序 / 复制 / 历史保留精简副本）、审批与计划、事务栏、会话模型（Provider 模型下拉）、数据库 / Schema 范围、写入权限、消息编辑重发、错误条、Trace、压缩上下文、Provider 配置，事件经 `agent:*`）。
- `bridge/`：框架防腐层，取代已删除的 `wailsbridge/`：事件总线、对话框、剪贴板、主题、多语言、Windows 子窗口占位。
- **系统能力（M7）**：MyGo `plugins/updater` 自动更新（About 下方菜单项）、单实例（`RequestSingleInstanceLock` + `OnSecondInstance`）、`-con` / DBeaver 命令行（`internal/cli` + `internal/launch`）、启动鉴权弹窗（`LaunchPasswordBroker` → `connection:password-request` → 原生密码对话框）。
- **AI Agent（M10）**：`main.go` 装配 `agent.Engine`（`llmconfig.Resolve`）+ `AgentService` / `AgentSettingsService`；右侧面板消费 `agent:*` 事件并回写审批 / 计划 / 事务决策。
- **未迁移**：DBeaver 的 `-newInstance`（评估结论：单实例 + 共享 SQLite/钥匙串下不实现，识别并警告）。
- **刻意适配**：结果内联编辑只在“单表 SELECT + 结果含主键 + 非手动事务”时启用（原生结果网格没有旧 Vue 的整表编辑状态）；发布更新仍需在 `mygo.json` 补 `updates` 源，仓库内不虚构签名源。
- **适配记录**：旧 Vue 的全屏会话历史页不再照搬，改为原生 sheet（搜索 + 列表 + 右键重命名/删除）；清空只作用于当前连接，与原生面板“一次只显示一个连接”的模型一致。
- 旧 `frontend/`（Vue）、`build/`（Wails 打包）、`wailsbridge/` 已删除；仓库只保留 Go 原生实现。**新增代码不要再写 Wails。**

## 技术栈（不要擅自替换）

- **后端/UI**：Go 1.27+，MyGo **锁定 `v1.0.0-beta.7`**（`go.mod` 与 `go tool mygo` 都钉死，禁止 `@latest`）。原生界面用 `ui` / `style` 包，经 `bridge/` 与 `internal/nativeapp/` 使用。
- **无前端构建链**：旧 Vue / Vite / Node 工程已删除；native UI 直接由 Go 绘制，没有 TypeScript 绑定。
- **多语言**：native UI 用 `internal/i18n` 消息目录（Go 侧唯一来源，en-US 基线 + zh-CN）；规约见下方「多语言（i18n）」。
- **UI 规范**：不维护自建设计 token，外观一律用 MyGo 的推荐值——默认主题跟随桌面外观/强调色/对比度/字号（`mygo.Theme.SetSource`），颜色只用 `style.Palette`，控件只用 MyGo `ui` / `style`，SQL 编辑器用 `editor.DefaultTheme`。`DESIGN.md` 已退役。
- **SQL 编辑器**：native 用 `ui/editor`（SQL 高亮，主题在 `internal/nativeapp/query.go`）
- **自动更新**：MyGo 的 `plugins/updater`（签名更新 / 后台检查），发布配置在 `mygo.json` 的 `updates`；旧 `UpdateService` 不再作为 native 主路径
- **表格渲染**：native 表格统一用 `ui.Table`（查询结果、表数据、结构列表）
- **MySQL 驱动**：`github.com/go-sql-driver/mysql`
- **本地配置存储**：`modernc.org/sqlite`（纯 Go，**禁止引入 CGO SQLite 驱动**）
- **凭据存储**：`github.com/zalando/go-keyring`
- **Excel 导出**：`github.com/xuri/excelize/v2`（用 StreamWriter）
- **SSH 隧道**：`golang.org/x/crypto/ssh`

## 常用命令

```bash
go tool mygo dev           # 热重载开发（原生窗口）
go tool mygo build         # 生产构建（.app / .dmg）
task test                  # Go 单元测试 + 契约测试
task test:integration      # testcontainers 起真实 MySQL 的集成测试（需 Docker）
go tool mygo vet .         # 原生 UI 静态检查（信号、视图生命周期）
go vet ./...
```

> native UI 没有 TypeScript 绑定：视图直接调用 Service。

## 目录结构（新增代码放对位置）

```
bridge/             # 防腐层：所有 MyGo 框架调用（窗口/对话框/菜单/剪贴板/主题）只能在这里出现
internal/
  nativeapp/        # 原生主窗口：视图、侧栏、工具栏、状态栏、主题、菜单
  dbdriver/         # 统一抽象接口（Driver/Connection/Querier/Metadata/Dialect/Editor）—— 接口是承重墙，改前先看 ARCHITECTURE.md
  registry/         # 编译期驱动注册表
  core/             # 连接/会话管理器、查询引擎、动态扫描器、元数据、DDL 生成
  storage/          # 连接配置(SQLite)、keyring 凭据
  tunnel/           # SSH 隧道（含 pgx LookupFunc 处理）
  services/         # Service：Connection/Query/Metadata/Edit/Transfer/Sync/Settings/Agent
plugins/
  plugins_all.go    # build-tag 控制的匿名导入聚合
  mysqldrv/ postgresdrv/ sqlitedrv/ dmdrv/  # 编译期驱动插件
```

## 铁律（违反会埋雷，务必遵守）

1. **隔离框架 API**：Go 侧所有 MyGo 调用只允许出现在 `bridge/`（对话框/菜单/剪贴板/主题/语言/事件）和 `internal/nativeapp/`（窗口与视图）。Service/core/plugins 不得直接 import `github.com/egoist/mygo`。
2. **原生 UI 主线程规则**：视图只在窗口打开时跑一次；信号（`ui.Signal`）是唯一状态，只在事件处理器里写；goroutine 里先取 `ui.Current()`，再用 `c.Post(...)` 回主线程写信号（或经 `bridge.Post`）。结构变化用 `ui.Show/For/Dynamic`，不要用会只跑一次的 `if`/`for`。
3. **长任务必须吃 ctx**：Service 方法首参 `context.Context`，查询一律 `QueryContext/ExecContext(ctx, ...)`。用户取消 → ctx 取消 → 查询中断。禁止写不可取消的阻塞查询。
4. **SQL 一律参数化**：永远用占位符 + args，**禁止字符串拼接用户值**。表数据的 UPDATE/DELETE **必须基于主键/唯一键**；探测不到唯一键的表 → 标记只读，不生成写语句。
5. **大结果集不许一次性读进内存**：后端分批 fetch（`ResultSet.Next(batch)`），行数据用 `[][]any` 数组（不是 `map[string]any`），列元数据单独传一次；结果网格按窗口分页取数，不把整份结果塞进 `ui.Table`。大导出走**流式写文件**。
6. **抽象层不绑定 `database/sql` 类型**：`dbdriver` 接口用自定义 `ResultSet/ColumnMeta`，这样 MySQL 插件内部可用 `*sql.DB`、未来 PG 插件可用 pgx 原生。改接口前先读 ARCHITECTURE.md 的契约说明。
7. **驱动靠 `init()` 注册**：新驱动在自己包的 `init()` 里 `registry.Register(...)`，并在 `plugins/plugins_all.go` 匿名导入。不要写运行时动态加载（go plugin / Goja），那不是本项目主线。
8. **密码绝不明文落盘**：连接配置（host/port/user/options）存 SQLite，密码只进 keyring。代码评审看到明文密码持久化直接拒绝。
9. **多窗口并发隔离**：事务/独占操作走会话管理器分离的独立连接并绑定窗口 ID，事务期间该物理连接不被其他窗口借调。不要把未提交事务放在共享连接池上裸跑。
10. **平台优先级**：只保证 Windows + macOS。Linux 跑 MyGo 的 GTK4 后端但非交付目标，不为它写平台特例。
11. **UI 外观用 MyGo 的推荐值**：不自建主题色板/字阶/控件样式。外观由 `mygo.Theme.SetSource` 指定（light/dark/system，窗口不调 `SetTheme`），颜色只用 `style.Palette` 的 token（`internal/nativeapp/theme.go` 里的 `color*` 是它们的语义别名），控件与对话框用 MyGo `ui`，SQL 配色用 `editor.DefaultTheme`；尺寸用主题的 `Radius/FontSize/Spacing` 与 `Theme.Space/Rem`（`internal/nativeapp/theme.go` 的 `fs/gap/pad/tracking` 已按主题取值，新样式沿用它，别写裸字号/间距）。`DESIGN.md` 已退役，不新增/不引用自建 token；需要新外观先看 MyGo 的 `docs/ui/`。
12. **数据库差异只落在两处**：针对特定数据库类型的行为/SQL 方言/quirk，只能写在 ① `dbdriver` 接口层的通用原语（由 `Capabilities`/`Dialect`/可选扩展接口如 `DatabaseRouter` 驱动，例：`NamespacedQuerier`）或 ② 对应驱动插件内部。`core`/`services`/`agent` 等通用层**禁止**出现 `if driver == "mysql"` 式分支或手写方言 SQL——发现通用层缺能力时，先在接口层补通用原语，再让驱动实现契约。目标：新数据库接入只需实现驱动契约，通用层零改动。

## 多语言（i18n）
> 基线语言 **en-US**，首批双语 **en-US / zh-CN**，回退 en-US。用户偏好持久化在 `app_settings["ui.locale"]`，支持运行时切换、无需重启。加一门语言 = 在 `internal/i18n` 增加一个 locale 目录，别的不用动。

**第一原则：任何用户可见文案都必须走 i18n，禁止硬编码——中文和英文都不行。** 英文硬编码"看着没问题"，但切到中文不会变，等同漏译。

### 旧 Vue 目录
- 已删除；旧前端的 vue-i18n 目录不再保留，Go 侧 `internal/i18n` 是唯一文案来源。

### Go 原生层
- 目录在 `internal/i18n`（纯 Go、locale 无关、en 基线 + zh，`T(loc,key)` 带回退）。新增条目两个 locale 都加，key 与 nativeapp/bridge 的菜单、侧栏、状态栏构建处对应。
- `bridge.Tr(key)` 按当前 locale 译；启动时 `bridge.InitLocale(stored)` 再建菜单/视图。
- 切换：`SettingsService.SetLocale` 持久化后调 `bridge.SetMenuLocale` 重建应用菜单，并发出 `app:locale-changed`；`nativeapp` 收到后**重建主窗口与已打开的设置窗口**（界面在窗口打开时构建一次，无法原地回译），查询 Tab、信号、Agent 面板等状态挂在 App 上因此保留。未重建的连接编辑器等子窗口在再次打开前仍显示旧语言。
- **Go 侧不要塞本地化文案**：用户可见的错误/状态从 service 返回**稳定 slug**（如 `fetch-failed`），前端映射 `error.*`；纯技术/日志错误保持英文。
- **驱动 `ConnectionSchema` 保持 locale 无关**：`Group` 用稳定 key（`general/advanced/ssl/ssh`），`Label`/`Help` 是英文基线；前端按字段 key 翻译并**回退驱动英文**（未来驱动无 i18n 条目也能显示）。

## 代码风格

- Go：标准 `gofmt`/`go vet`；错误用 `fmt.Errorf("...: %w", err)` 包装并传递；公共接口写文档注释。
- 提交前：`task test` 必须绿；改了驱动接口要让契约测试套件全过。
- 代码尽量简洁易读，不写多余的抽象和注释。
- **无关代码不要动**：只改问题涉及的代码，不顺手重构或格式化无关部分。

## 写代码前的自检清单

- [ ] 这段逻辑该放哪一层？（看上面目录结构）
- [ ] 涉及查询吗？带 ctx 了吗？参数化了吗？
- [ ] 涉及 MyGo API 吗？是不是该走 bridge/ 或 internal/nativeapp/？
- [ ] 在视图里读信号了吗？是不是应该把信号/函数交给属性绑定（否则只读一次）？
- [ ] 在 goroutine 里写信号了吗？是不是应该 `c.Post` / `bridge.Post`？
- [ ] 涉及新驱动吗？接口实现全了吗？契约测试过吗？
- [ ] 有新增/改动用户可见文案吗？走 i18n 了吗（中英都别硬编码）？en/zh 两个 locale 都加了吗？（看「多语言（i18n）」）

## 不确定时

- 有不确定的问题就问用户，不要自己猜
- 接口语义、数据流、设计取舍 → 读 `ARCHITECTURE.md`
- 任何前端外观/交互怎么做才"像原生" → 用 MyGo 的默认主题与控件，细节读模块源码 `docs/ui/`（`DESIGN.md` 已退役）
- MyGo API 细节 → 读模块源码 `go list -m -f '{{.Dir}}' github.com/egoist/mygo` 下的 `docs/` 与 `examples/`，**不要凭记忆**（beta 版 API 仍在变）