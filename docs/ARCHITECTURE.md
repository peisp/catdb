# 架构设计文档（ARCHITECTURE.md）

> 当前 UI 使用 **MyGo 原生界面**（`github.com/egoist/mygo`，Go 直接绘制窗口，无 WebView、无 TypeScript 绑定）。

> 本文档说明系统**为什么这样分层、接口契约是什么、数据如何流动、关键取舍的理由**。在动接口、写核心层、加新驱动前应先读本文。开发规约见 [AGENTS.md](../AGENTS.md)。

---

## 1. 设计目标与约束

| 目标 | 设计回应 |
|---|---|
| 多库可扩展 | 统一 `dbdriver` 抽象接口 + 编译期注册插件 |
| 大结果集不卡死 | 后端分批 fetch + `ui.Table` 虚拟化 + 流式导出 |
| 长查询可取消/可超时 | 全链路 `context.Context` |
| 框架风险可控 | 锁定 MyGo `v1.0.0-beta.16`；`bridge/` 隔离框架 API |
| 跨平台单二进制分发 | 纯 Go 依赖优先（modernc sqlite），避免 CGO |
| 长事务不拖垮共享连接 | 会话管理器 + 独占连接 |

---

## 2. 分层架构

```
┌─────────────────────────────────────────────────────────────┐
│  原生 UI（MyGo，Go 绘制，无 WebView）                         │
│  internal/nativeapp/  主窗口 / 侧栏 / 对象树 / Tab / 表格 /   │
│  SQL 编辑器 / 设置 / 连接编辑器 / Agent 面板                  │
│  状态：ui.Signal；控件：ui / style / ui/editor                │
└───────────────────────────┬─────────────────────────────────┘
        Go 方法调用（进程内，无 IPC；首参 ctx）
        bridge.Emit / Subscribe（进程内事件，监听器在 UI 主线程）
┌───────────────────────────┴─────────────────────────────────┐
│  Service 层  internal/services/*Service                      │
│  Connection / Query / Metadata / Edit / Transfer / Sync /     │
│  Settings / Agent …                                          │
│  仅做参数校验 + 调核心层 + 发进度事件，不放业务逻辑            │
└───────────────────────────┬─────────────────────────────────┘
┌───────────────────────────┴─────────────────────────────────┐
│  Go 核心层  internal/core, agent, llm, storage, tunnel        │
│  会话/连接管理器 · 动态扫描器 · 结构 diff · 数据同步归并 ·    │
│  SQL 脚本切分 · Agent 循环 · LLM Provider · 配置/凭据 · SSH   │
└───────────────────────────┬─────────────────────────────────┘
┌───────────────────────────┴─────────────────────────────────┐
│  驱动插件层  plugins/*  +  internal/dbdriver(接口) + registry  │
│  [MySQL✓] [MariaDB✓] [PostgreSQL✓] [SQLite✓] [DM✓]           │
└─────────────────────────────────────────────────────────────────┘
```

**每层职责边界（重要，决定代码放哪）：**

- **原生 UI（`internal/nativeapp/`）**：窗口、视图与交互。视图直接调用 Service，不感知数据库方言；状态放 `ui.Signal`，结构变化用 `ui.Show/For/Dynamic`。
- **防腐层（`bridge/`）**：给不能 import MyGo 的 services 提供事件总线、原生对话框、主题、语言/菜单重建、主窗口登记、单实例关闭守卫。
- **Service 层**：**薄**——只做入参校验、调用核心层、发进度事件。不写 SQL、不写连接逻辑。
- **核心层**：真正的业务。连接生命周期、查询执行、结果扫描、元数据组装、DDL 生成、结构 diff、数据同步、Agent 循环、存储、隧道。**不依赖具体数据库**，只依赖 `dbdriver` 接口。
- **驱动插件层**：实现 `dbdriver` 接口，封装具体数据库的 SQL/协议/方言。

---

## 3. 驱动抽象契约（系统承重墙）

> 这是整个可扩展性的核心。改这里之前务必想清楚：**任何改动都要让所有驱动同步实现，并通过契约测试套件。**

### 3.1 关键原则

1. **接口不绑定 `database/sql` 类型。** 用自定义 `ResultSet`/`ColumnMeta`/`ExecResult`/`TxOptions`/`ErrTxDone`。这样 MySQL 插件内部可用 `*sql.DB`，PostgreSQL 插件内部用 pgx 原生 `*pgxpool.Pool`，对核心层完全透明。**抽象层定义"做什么"，插件自选"怎么做"。**
2. **能力声明驱动 UI。** `Capabilities()` 让 UI 按库的能力显隐功能（如 ClickHouse 无事务则隐藏事务开关；`Schemas` 决定对象树是否插入 schema 层）。
3. **连接参数自描述。** `ConnectionSchema()` 返回字段列表，UI 据此**动态渲染连接表单**，新增数据库无需改 UI 表单代码。
4. **UI 方言自描述。** `UIDialect()` 是驱动的声明式 UI 契约：标识符引号、SQL 编辑器方言 id、结构编辑器类型目录/参数规则/类型别名、表选项与注释能力、自增约束、补全函数/关键字/片段、系统库清单、默认字符集等。UI 组件不写任何 per-database 知识，全部从描述符读取——**新增数据库无需改 UI 组件**。
5. **方言 SQL 只在插件里。** 通用层（core/services）禁止出现方言 SQL 字面量（information_schema、USE、反引号等）；`internal/services/leakguard_test.go` 用 AST 扫描强制这一点。默认库切换走 `Dialect.DefaultNamespaceSQL`，脚本分割规则走 `Dialect.ScriptRules`，类型归一化走 `Dialect.NormalizeType`，视图定义走 `Metadata.ListViewDefinitions`。

### 3.2 接口定义

> 下面是契约骨架；字段、常量与可选扩展以 `internal/dbdriver/` 源码为准。

```go
package dbdriver

import "context"

// Driver —— 一个数据库类型的插件入口
type Driver interface {
	Name() string
	Version() string
	ConnectionSchema() []ConnParamField // UI 动态渲染连接表单
	Capabilities() Capabilities         // UI 据此显隐功能
	UIDialect() UIDialect               // 声明式 UI 契约（类型目录/引号/补全目录…）
	Dialect() Dialect
	Open(ctx context.Context, cfg ConnConfig) (Connection, error)
}

type ConnParamField struct {
	Key, Label, Type, Default, Help string // Type: text|number|password|select|bool
	Required bool
	Options  []string
	Group    string // 稳定 key："general"|"advanced"|"ssl"|"ssh"；UI 查 catalog 本地化
}

type Capabilities struct {
	Schemas, StoredProcedures, Triggers, Views bool
	Transactions, ExplainPlan                  bool
	// DatabaseEditor：Metadata 实现了建库/改库扩展；FileBackedDatabase：
	// "database" 是本地文件路径（SQLite），通用层据此解析相对路径。
	DatabaseEditor, FileBackedDatabase bool
}

type ConnConfig struct {
	Host, Port, User, Password, Database string
	Params    map[string]string // charset/loc/tls 等驱动特定参数
	SSL       *SSLConfig
	SSHTunnel *SSHConfig
}

// Connection —— 已建立的连接（封装连接池）
type Connection interface {
	Ping(ctx context.Context) error
	Close() error
	ServerInfo(ctx context.Context) (ServerInfo, error) // 服务器版本 / 当前用户
	Querier() Querier
	Metadata() Metadata
	Editor() Editor
	Begin(ctx context.Context, opts *TxOptions) (Tx, error) // 自定义 TxOptions，不绑 database/sql
}

type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (ExecResult, error)
	Query(ctx context.Context, sql string, args ...any) (ResultSet, error)
	Explain(ctx context.Context, sql string) (ResultSet, error)
}

// ResultSet —— 流式分批读取，绝不一次性载入全部
type ResultSet interface {
	Columns() []ColumnMeta
	Next(batch int) (rows [][]any, done bool, err error)
	Close() error
}

type Metadata interface {
	ListDatabases(ctx context.Context) ([]string, error)
	ListSchemas(ctx context.Context, db string) ([]string, error)
	ListTables(ctx context.Context, db, schema string) ([]TableInfo, error)
	ListViews(ctx context.Context, db, schema string) ([]ViewInfo, error)
	// 结构同步用：一次取全某命名空间下所有视图定义（避免 N+1）
	ListViewDefinitions(ctx context.Context, db, schema string) (map[string]string, error)
	// ListColumns 必须返回完整精确的 NativeType（如 varchar(255)），
	// 数据浏览用它覆盖 scanner 的裸类型名
	ListColumns(ctx context.Context, db, schema, table string) ([]ColumnMeta, error)
	ListIndexes(ctx context.Context, db, schema, table string) ([]IndexInfo, error)
	ListForeignKeys(ctx context.Context, db, schema, table string) ([]ForeignKeyInfo, error)
	ListRoutines(ctx context.Context, db, schema string) ([]RoutineInfo, error)
	GetCreateTable(ctx context.Context, db, schema, table string) (string, error)
}

// 可选扩展（类型断言探测）：
//   BulkMetadata       整库批量元数据，结构同步把 ~3N 次往返压成 3 次
//   DatabaseRouter     库是硬隔离边界的驱动（PostgreSQL）按库路由 Querier/Tx
//   RowKeys            Copy as UPDATE 的行标识：主键优先，无主键用唯一键
//   DatabaseEditor     建库/改库 UI：驱动自描述选项字段 + CREATE/ALTER DDL
//   ExternalCompat     外部工具连接词汇翻译（DBeaver `-con`，见 CLI 设计文档）
//   StatementClassifier 覆盖方言特有语句（COPY / LOAD DATA）的分类

type Dialect interface {
	QuoteIdentifier(name string) string     // MySQL `x` / PG "x"
	QuoteString(s string) string            // 字面量：'' 加倍，MySQL 另转义反斜杠
	QuoteBytes(b []byte) string             // 二进制字面量：X'…' / '\x…'
	// 设定会话默认命名空间的语句：MySQL "USE `x`"、PG "SET search_path"；
	// 空串 = 该库没有此类语句
	DefaultNamespaceSQL(name string) string
	// SQL 脚本分割的词法规则（反引号/反斜杠转义/#注释/DELIMITER/dollar-quoting）
	ScriptRules() ScriptRules
	// 第 i 个参数（1-based）的占位符：MySQL "?"、PG "$i"。
	Placeholder(i int) string
	Paginate(baseSQL string, limit, offset int) string // LIMIT/OFFSET vs OFFSET FETCH
	MapType(nativeType string) LogicalType
	// 类型串归一化（schemadiff 比较用；折叠 UNSIGNED 位置、ZEROFILL 等方言噪音）
	NormalizeType(nativeType string) string
	GenerateCreateTable(t TableSchema) (string, error)
	GenerateAlterTable(db, schema, table string, cs ChangeSet) ([]string, error)
	RenameTableSQL(db, schema, table, newName string) string
	TruncateTableSQL(qualified string) string
	ReplaceViewSQL(qualified, definition string) []string
}

// Editor —— 基于主键生成安全的增删改
type Editor interface {
	PrimaryKeys(ctx context.Context, db, schema, table string) ([]string, error)
	BuildInsert(db, schema, table string, row map[string]any) (string, []any, error)
	BuildUpdate(db, schema, table string, pk, changes map[string]any) (string, []any, error)
	BuildDelete(db, schema, table string, pk map[string]any) (string, []any, error)
}

type Tx interface {
	Querier
	Commit() error   // 事务已结束时返回 dbdriver.ErrTxDone（驱动负责收敛映射）
	Rollback() error
}

type TxOptions struct {
	Isolation IsolationLevel
	ReadOnly  bool
}

type ExecResult struct{ RowsAffected, LastInsertID int64 }
```

### 3.3 编译期注册机制

```go
// internal/registry
var (
	mu      sync.RWMutex
	drivers = make(map[string]dbdriver.Driver)
)

func Register(d dbdriver.Driver) { /* 加锁写 map，重复名 panic */ }
func Get(name string) (dbdriver.Driver, error) { /* 加锁读 */ }
func List() []dbdriver.Driver { /* 供 UI 的"新建连接"下拉 */ }
```

驱动侧：

```go
// plugins/mysqldrv
func init() { registry.Register(mysqlDriver{}) }
```

聚合导入（每个驱动一个文件，build tag 可裁剪）：

```go
// plugins/plugins_mysql.go
//go:build !no_mysql
import _ "catdb/plugins/mysqldrv"
```

`go build -tags no_mysql` 即可不编进 MySQL 驱动。

### 3.4 新增一个数据库驱动的标准步骤

1. 新建 `plugins/xxxdrv/` 包，实现 `Driver`/`Connection`/`Querier`/`Metadata`/`Dialect`/`Editor`，并编写 `UIDialect()` 描述符（类型目录、引号、补全函数目录等——参照 `plugins/mysqldrv/uidialect.go`）。可选实现 `BulkMetadata`（结构同步提速）、`DatabaseEditor`（建库/改库 UI）、`ExternalCompat`（命令行 `-con` 兼容的驱动别名/URL/属性翻译）。
2. `init()` 里 `registry.Register(...)`。
3. `plugins/plugins_<name>.go` 加匿名导入与 `//go:build !no_<name>`（`plugins_all.go` 只放包文档）。
4. **跑统一契约测试套件**（见 §7），全绿才算接入完成。套件覆盖：元数据/编辑/DDL 往返、Dialect（精确列类型、NormalizeType 幂等、DefaultNamespaceSQL 可执行）、视图定义、事务生命周期（ErrTxDone 哨兵）、UIDialect 静态校验（`contract.TestUIDialect` 也可在纯单测里跑，无需真实库）；实现了 `ExternalCompat` 的驱动另跑 `contract.TestExternalCompat` / `contract.CheckExternalProp`（同样无需真实库）。
5. UI 无需改动——连接表单由 `ConnectionSchema()` 渲染，功能按 `Capabilities()` 显隐（含对象树 schema 层），编辑器/补全/结构编辑器按 `UIDialect()` 适配。

### 3.5 各库扩展要点

| 库 | 驱动 | 内部实现 | 关键差异 |
|---|---|---|---|
| MySQL | go-sql-driver/mysql | `*sql.DB` | 元数据走 information_schema；DDL 用 `SHOW CREATE TABLE` |
| MariaDB | go-sql-driver/mysql | 复用 mysqldrv（嵌入 `mysqldrv.Driver`） | 完全兼容 MySQL 协议；仅覆写驱动名与 editor dialect |
| PostgreSQL | jackc/pgx/v5 | **pgx 原生 + pgxpool**（性能更优） | SSH 隧道需重写 `LookupFunc`（见 §6.2） |
| 达梦 DM | gitee.com/chunanyong/dm | `*sql.DB` | 模式折叠进数据库层级（同 MySQL 模型）；元数据走 ALL_*/SYSOBJECTS；DDL 用 `TABLEDEF()`；不支持 REPEATABLE READ |
| SQLite | modernc.org/sqlite | `*sql.DB` | 纯 Go，无 CGO；元数据走 `pragma_*` 表值函数（可参数化）；类型归一化折叠到 5 种亲和性；ALTER 仅 ADD/DROP/RENAME COLUMN（其余需重建表，生成器直接报错）；契约测试免 Docker |
| SQL Server | microsoft/go-mssqldb | `*sql.DB` | 分页 `OFFSET..FETCH`（规划，未接入） |
| Redis/Mongo | go-redis / mongo-driver | 独立 `KVDriver`/`DocDriver` | 不套 SQL 接口，独立 UI（规划） |

> **已知边界**：结构同步 / 数据传输的建表路径按同构/异构分叉（`createTableDDL`）：同构走源库 `GetCreateTable` 原生 DDL（保真度最高）；异构走 `TableSchema` + 目标库 `Dialect.GenerateCreateTable` 重新渲染，但**列类型暂原样传递**（无跨方言类型映射），MySQL 特有类型在 PG 上仍会建表失败。行数据传输/数据同步已异构可用（多值参数化 INSERT / Editor 参数化语句）。完整异构方案与路线图见 `docs/异构数据库同步与传输方案.md`。

---

## 4. UI ↔ Service 调用

### 4.1 直接调用，没有绑定层

原生视图就是 Go 函数，事件处理器直接调用 Service，没有 IPC、没有 TypeScript 绑定、没有序列化边界：

```go
// internal/nativeapp/query（视图事件处理器）
go func() {
    res, err := a.Deps.Query.RunQuery(ctx, connID, sql, opts)
    core.Post(a, func() { ApplyRunResult(a, t, res) }) // 回 UI 主线程写信号
}()
```

- Service 方法首参 `context.Context`；长任务放 goroutine，结果经 `core.Post` / `bridge.Post` 回主线程。
- Service 返回 Go 结构体（`[]ColumnMeta`、`[][]any` 等），UI 直接使用，不经 JSON。
- `main.go` 装配 Service 并注入 `nativeapp.Deps`；测试用接口切片替换依赖。

### 4.2 取消与进度

- **取消**：视图调用 `cancel()` 或 Service 的 `Cancel*` 方法 → `ctx` 取消 → 驱动 `QueryContext` 中断。流式结果句柄的生命周期独立于单次调用，关闭走 `Close`。
- **进度**：Service/核心层调 `bridge.Emit("transfer:progress", payload)`，原生视图用 `bridge.Subscribe` 收，监听器在 UI 主线程；事件包括 `agent:*`、`sync:*`、`transfer:*` 等。

### 4.3 UI 状态与线程

- 状态只放 `ui.Signal`，视图订阅信号；结构变化用 `ui.Show/For/Dynamic`。
- 启动 goroutine 前先取 `c := ui.Current()`（或 `core.Post`），禁止在 goroutine / `init` 里调 `ui.Current()` 或造元素。
- 元素消失时用 `ui.OnCleanup` 取消它启动的活。

---

## 5. 数据流：一次查询的完整路径

```
用户在查询 Tab 按「运行」（视图事件处理器，主线程）
  → nativeapp/query.RunQuery：写运行状态，起 goroutine
  → services.QueryService.RunQuery(ctx, connID, sql, opts)   // 薄：切分脚本、取连接、算超时
  → core/session.Manager.Get/Open → driver.Querier.Query(ctx, sql)
  → 插件返回 dbdriver.ResultSet
  → core/scanner 分批 Next(batch=500) → [][]any + []ColumnMeta
  → 首批 500 行经 core.Post 写进 Tab 信号；「加载更多」走 FetchMore 追加
  → widgets.GridView / ui.Table 只挂载可见行
```

**列元数据只传一次**（列名 + 类型），行数据用 `[][]any`。`ui.Table` 虚拟化，翻页/加载更多只改变行信号，不重建视图。

---

## 6. 关键技术机制

### 6.1 动态结果集扫描（核心层 core/scanner）

动态 SQL 的列名/列数/类型编译期未知，必须运行时反射扫描：

```go
func scanBatch(rows *sql.Rows, colTypes []*sql.ColumnType, batch int) (data [][]any, done bool, err error) {
	n := len(colTypes)
	for i := 0; i < batch; i++ {
		if !rows.Next() { done = true; break }
		holders := make([]any, n)
		raw := make([]sql.RawBytes, n)
		for j := range holders { holders[j] = &raw[j] }
		if err = rows.Scan(holders...); err != nil { return }
		row := make([]any, n)
		for j := range raw {
			row[j] = convert(raw[j], colTypes[j]) // 按 DatabaseTypeName 做 Type Switch
		}
		data = append(data, row)
	}
	return data, done, rows.Err()
}
```

- 用 `rows.ColumnTypes()` 的 `DatabaseTypeName`/`Nullable`/`DecimalSize` 做精确转换（BIGINT→int64、VARCHAR→string、DATETIME→格式化时间、NULL→nil）。
- **行数据用 `[]any` 不用 `map[string]any`**（避免 hashing + 内存碎片，减小行数据的内存与拷贝开销）。
- 高吞吐优化：`sync.Pool` 复用扫描缓冲；极致场景改一维平铺 `[]any` + 列数步长还原。

### 6.2 SSH 隧道（core/tunnel）

MySQL：建立 `*ssh.Client` 后用 `mysql.RegisterDialContext("mysql+ssh", dialer)`，dialer 内 `sshClient.Dial("tcp", addr)`。DSN：`user:pass@mysql+ssh(dbhost:3306)/db`。

**PostgreSQL 的 DNS 陷阱（务必注意）**：pgx 默认在客户端本地做 DNS 解析，内网私有域名会超时失败。必须在 `pgxpool.Config` 同时设置 `DialFunc`（透传 SSH）**和** `LookupFunc`（把域名解析也透传给跳板机）。只设 DialFunc 会"隧道通但连接挂"。

主机密钥用 `ssh.FixedHostKey` 校验，**禁止 `InsecureIgnoreHostKey`**。

### 6.3 连接生命周期与并发隔离（core/session）

- 连接池按连接 ID 缓存在 `session.Manager`；`main.go` 用 `defer mgr.CloseAll()` 在退出时统一关闭。
- **并发风险**：长事务/独占操作若占用共享连接池，会让同一连接的普通查询排队甚至交叉。
- **解决**：事务与批量写（Agent 任务事务、数据同步）走 `Manager.OpenDedicated` 拿一条独立物理连接，结束即关闭；普通自动提交查询仍走共享池。`BeginTransaction` 把事务 ID 交给 `QueryService`，后续语句定向进入该事务。

### 6.4 表数据在线编辑（core + Editor）

- UPDATE/DELETE 必须 `WHERE pk=?` 参数化，pk 来自 `Editor.PrimaryKeys` 探测。
- 乐观锁可选 `WHERE pk=? AND col=?old`，受影响 0 行 → "数据已被他人修改"。
- **无主键/唯一键的表 → 标记只读**，不生成写语句（最稳妥）。

### 6.5 原生 UI 集成（bridge/ + internal/nativeapp/）

UI 全部是 Go 绘制的 MyGo 控件，没有 HTML/CSS/前端框架：

- **窗口**：`mygo.NewWindow`；主窗口隐藏标题栏（`TitleBarHiddenInset`）让工具栏当标题栏，macOS 侧栏用 `VibrancySidebar` 透出桌面材质，`StateKey` 记忆位置。连接编辑器与设置是独立原生窗口。
- **应用菜单**：`mygo.NewMenu` + `mygo.App.SetMenu`；语言切换时由 `bridge.SetMenuRebuilder` 重建。
- **上下文菜单**：`ui.Menu` 直接挂在控件上，纯 Go 回调，没有跨边界传递的不可信输入。
- **系统对话框**：确认/警告用原生 Dialog；文件打开/保存走 `bridge`（`mygo.Dialog`），Service 不直接 import 框架。
- **主题**：`mygo.Theme.SetSource(light|dark|system)`，窗口自身不调 `SetTheme`；颜色只用 `style.Palette` 的语义别名（`internal/nativeapp/widgets/theme.go`），尺寸用 `Theme.Space/Rem`。
- **跨功能动作**：查询 Tab、设置和对象树刷新由 `core.Actions` 交给根包处理，功能包保持单向依赖。
- **连接与结果编辑**：侧栏按实际会话集合更新，恢复查询 Tab 时等待用户连接。结果内联编辑仅用于含主键的单表 SELECT，手动事务期间关闭。
- **侧栏拖放**：侧栏保留现有视图，让连接可拖入分组。替换控件时验证分组仍可作为拖放目标。
- **事件**：`bridge.Emit` / `bridge.Subscribe` 是进程内发布订阅，监听器在 UI 主线程；窗口不存在时事件被丢弃。

### 6.6 结构 diff 引擎（core/schemadiff + Dialect DDL 渲染）

结构编辑器与结构同步共用一套 diff 引擎，分两层：

- **diff（驱动无关）**：`schemadiff.Diff(current dbdriver.TableSchema, desired schemadiff.Table, opts)` 产出结构化 `dbdriver.ChangeSet`（列 add/drop/modify/rename + 位置、PK drop/add、索引与外键的 drop+add 对、表注释），**不含任何 SQL 文本**。`desired` 里的 `OrigName` 承载改名语义：结构编辑器由 draft 提供；结构同步用 `FromTableSchema(src, target)` 按同名回填（同步场景无改名，源缺列=ADD、目标多列=DROP）。比较时对原生类型做归一化（`NormalizeNativeType`：大小写/括号内空白/UNSIGNED 位置/ZEROFILL），索引省略的 ASC/BTREE 与显式值视为相等，FK 的空 ON UPDATE/DELETE 视同 RESTRICT——都是为了消除"读回值 vs 书写值"的假差异。
- **渲染（方言相关）**：`Dialect.GenerateCreateTable(TableSchema)` 与 `Dialect.GenerateAlterTable(db, schema, table, ChangeSet)` 把结构/变更集渲染成目标数据库的 DDL。ChangeSet 类型定义在 `dbdriver`（Dialect 接口要引用它；schemadiff 又依赖 dbdriver，放 core 会成环）。

调用方：`MetadataService.BuildAlterPlan/BuildCreateTable`（结构编辑器把 UI draft 交给后端算 diff）与 `SyncService.CompareSchemas`（结构同步，双端元数据读回后 diff，**用目标端 Dialect 渲染**——语句在目标服务器执行）。

### 6.7 数据同步归并引擎（core/datasync）

按主键排序的双端流式归并比对，内存与表大小无关：

- 两端各发一条 `SELECT <公共列> FROM t ORDER BY <pk>`，经 `ResultSet.Next(batch)` 流式拉取；双指针归并把每行分类为 insert（仅源有）/ update（键同值异，含变更列位置）/ delete（仅目标有），交给调用方注入的 Handlers。
- **Compare（dry-run）**：Handlers 只累计计数 + 保留有限采样（默认 100 条）给 UI 预览——差异明细不整批进界面状态。
- **Execute**：Handlers 用目标端 `Editor.BuildInsert/Update/Delete` 生成**参数化**语句，在 `session.Manager.OpenDedicated` 的**独立连接**上按批（默认 500 条/事务）提交——共享连接不被长事务占用（规约 9）。`AllowDelete=false` 时 delete 只计数不执行。
- 值比较前做归一化（[]byte↔string、整型宽度、float32→64）；NULL 排最前。已知限制：字符串主键在大小写不敏感 collation 下的服务端排序可能与 Go 侧比较不一致，可能错位归并——数值/二进制键（绝大多数场景）精确。
- 前置校验在 `SyncService.resolveTablePairs`：双端 PK 探测（`Editor.PrimaryKeys`）、PK 列集一致、公共列含全部 PK，不满足的表标记 skipped slug（`no-primary-key`/`pk-mismatch`/…）而非静默跳过。

---

## 7. 测试架构

- **单元测试**：Dialect 类型映射、Editor 语句生成、分页 SQL、DSN 构建、scanner 类型转换——纯逻辑，无需数据库。原生 UI 的纯逻辑（Tab 模型、行内编辑、复制/导出）在 `internal/nativeapp/` 里同包测试。
- **契约测试套件（关键）**：对 `dbdriver.Driver` 写一套通用测试（连接/Ping/查询/元数据/编辑/取消），**任何驱动都跑同一套**，保证接口语义一致。新驱动接入的验收标准 = 契约测试全绿。
- **集成测试**：`testcontainers-go/modules/mysql` / `mariadb` / `postgres` 起真实数据库，走 `task test:integration`（需 Docker）。
- **静态检查**：`go tool mygo vet .` 检查信号/视图生命周期/线程规则，`go vet ./...` 查常规问题。

---

## 8. 已知约束与缓解（影响设计的现实因素）

| 约束 | 缓解 |
|---|---|
| MyGo 仍是 beta，API 可能 break | 锁 `v1.0.0-beta.16`；`bridge/` 隔离框架 API |
| 自绘 UI 的控件能力有限 | 优先用 MyGo `ui`；缺口先看模块 `docs/ui/`，不手搓一套设计系统 |
| 桌面发布平台 | macOS 通用包、Windows 和 Linux 的 x64/ARM64 包，构建矩阵见 [release.yml](../.github/workflows/release.yml) |
| CGO 复杂化交叉编译 | SQLite 用 modernc 纯 Go；依赖优先纯 Go，发布构建带 `-tags=mygo_nowebview,production` |
| 大结果集撑爆内存/布局 | 后端分页 + `ui.Table` 虚拟化 + 行数上限 + 流式导出 |

---

## 9. 设计决策速查（FAQ）

- **为什么编译期注册而非动态加载？** 零运行时开销、类型安全、易于纯 Go 交叉编译。go plugin 仅 Linux/macOS 且版本脆弱，Goja 有性能/调试成本——都不是本项目主线。
- **为什么接口不直接用 `database/sql`？** 为了让 pgx 等能用原生高性能接口；抽象层只定义语义。
- **为什么 SQL 编辑器用 `ui/editor` 而不是嵌入 Monaco/CodeMirror？** 原生窗口没有 WebView；`ui/editor` 提供 SQL 高亮、多光标、查找替换和补全，主题跟随窗口，补全目录来自驱动的 `UIDialect`。
- **为什么行数据用数组不用 map？** 减少 hashing/内存碎片与拷贝；列名单独传一次即可。
