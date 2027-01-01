# CatDB 开发规约

## 入口与分层

- `main.go` 装配应用。MyGo API 集中在 `bridge/` 和 `internal/nativeapp/`，应用装配和生成的 catalog 可直接导入 MyGo。Service、core 和驱动通过接口或 `bridge/` 使用所需能力。
- `internal/services/` 负责校验、编排和进度通知。`internal/core/` 负责会话、扫描、结构差异和同步。详细设计见 [架构文档](docs/ARCHITECTURE.md)。
- `internal/dbdriver/` 定义驱动契约，保持结果集和事务等类型独立于 `database/sql`。数据库差异通过 `Capabilities`、`Dialect` 或可选接口表达，方言 SQL 和驱动特例留在 `plugins/`。变更契约时同步检查所有驱动及契约测试。
- 新驱动通过 `init()` 调用 `registry.Register`，并在 `plugins/plugins_<name>.go` 中通过 `!no_<name>` 构建标签匿名导入。

## 数据库与存储

- 长任务传递 `context.Context`，使用可取消的查询与执行接口。生成的 SQL 使用占位符绑定用户值，表格 UPDATE/DELETE 必须用主键或唯一键定位，无唯一键的表格保持只读。
- 事务与独占操作使用 `session.Manager.OpenDedicated`。查询结果分批读取，表格使用虚拟化控件，大批量导出流式写入。
- 连接配置存 SQLite，密码和 API 密钥存系统 keyring。保持纯 Go 构建，SQLite 使用 `modernc.org/sqlite`。

## 原生 UI

- 使用 `go.mod` 锁定的 MyGo。改 UI 前用 `go tool mygo skills` 查阅对应版本指南。使用原生控件、`style.Palette` 和主题尺寸，SQL 编辑器沿用 `editor.DefaultTheme`。
- 视图用信号绑定和 `ui.Show/For/Dynamic` 表达动态结构。启动 goroutine 前取得 `ui.Current()`，用 `Post` 回 UI 线程更新信号，用 `ui.OnCleanup` 取消视图拥有的任务。
- `tab` 保持独立，`core` 不依赖功能包。跨功能动作通过 `core.Actions` 交给根包实现。
- 用户可见文案同步更新 `locales/en.json` 和 `locales/zh-CN.json`，使用生成的访问器。服务返回稳定错误标识，视图映射到文案，技术日志用英文。驱动表单使用稳定键和英文回退。改文案后运行生成和校验，提交生成的 `locales/catalog_gen.go`。

## 构建与验证

| 用途 | 命令 |
|---|---|
| 本地运行 | `go tool mygo dev` |
| 单元与契约测试 | `go test ./internal/... ./plugins/... ./bridge/... .`，或 `task test` |
| 数据库集成测试（需 Docker） | `task test:integration` |
| Go 与 UI 静态检查 | `go vet ./...` 和 `go tool mygo vet .` |
| 文案生成与校验 | `go tool mygo generate .` 和 `go tool mygo i18n check .` |
| 打包 | `task build`，Windows x64 安装包可用 `task build:windows` |

Run `go test` using the Go installation on `PATH` and its default build cache. Leave `GOCACHE` unset. If the sandbox blocks access to the default cache, request elevated permissions for the test command. Do not create a project-local Go build cache.

- Go 代码用 `gofmt`。优先验证行为、契约和具体回归，避免无关重构。
- 打包保留 `mygo_nowebview,production` 标签和 `catdb` 数据身份。开发使用 `catdb-dev`。Windows 打包走 [构建脚本](scripts/build-windows.sh) 以保留安装范围页。
- 发布说明写入 [CHANGELOG.md](CHANGELOG.md) 对应版本的中英文小节，发布和签名流程见 [release.yml](.github/workflows/release.yml)。
