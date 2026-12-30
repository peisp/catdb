# CatDB Backup V1 — 总体技术设计

状态：13 项产品决策已确认；工程参数待验证。仅设计，不修改项目代码。

## 1. 产品决策

| 项目 | V1 决策 |
|---|---|
| 引擎 | 内置纯 Go 逻辑备份，无 mysqldump、无 CGO |
| 版本匹配 | 同发行版、Major.Minor 相同，Patch 差异需预检 |
| MySQL | 5.7、8.0、8.4 |
| 备份范围 | 仅整库 |
| 内容 | 始终完整结构和数据；恢复可选择结构、数据或两者 |
| 非事务表 | 用户确认后允许非一致性备份 |
| 覆盖恢复 | 支持，默认拒绝冲突 |
| 选择性恢复 | 支持指定对象，检查依赖 |
| 格式 | ZIP64 + JSON + 有类型二进制 |
| 加密 | 预留，V1 不实现 |
| SQL 导出 | V1 支持 |
| 存储 | 默认应用目录，可自定义 |
| 管理 | 对象树节点与全局备份管理 |
| 资源 | 限速、超时、取消、基础监控 |

不包含物理、增量、差异备份、PITR、跨版本系列或跨数据库恢复、定时任务、云存储、并行快照及断点续传。统一格式不意味着跨数据库可直接恢复。

## 2. 架构

MyGo UI → BackupService → Backup Core → 可选 BackupProvider → MySQL 插件 → 现有 Session Manager / SSH / TLS / Keyring。

Core 管理任务、归档、资源、校验、恢复计划、崩溃对账；插件负责 SQL、快照、类型、版本、依赖和监控。归档模块不依赖具体数据库。现有驱动不必全部实现备份接口。

```go
type BackupProvider interface { BackupEngine() BackupEngine }
type BackupEngine interface {
    Info() BackupEngineInfo
    Capabilities(context.Context, BackupEnvironment) (BackupCapabilities, error)
    PreflightBackup(context.Context, BackupEnvironment, BackupRequest) (*BackupPlan, error)
    Backup(context.Context, BackupEnvironment, *BackupPlan, BackupSink, ProgressReporter) error
    PreflightRestore(context.Context, BackupEnvironment, RestoreRequest, BackupSource) (*RestorePlan, error)
    Restore(context.Context, BackupEnvironment, *RestorePlan, BackupSource, ProgressReporter) error
}
type BackupSQLExporter interface {
    ExportSQL(context.Context, BackupSource, SQLExportOptions, io.Writer, ProgressReporter) error
}
```

接口为示意。BackupRequest 包含连接、数据库、名称、一致性、压缩、资源限制；RestoreRequest 包含备份 ID、目标连接/库、对象 ID、内容模式、冲突策略、安全备份、资源限制。空对象选择与全部对象须明确区分。计划应绑定目标身份、文件哈希、对象范围和预检结果，执行前复核，避免预检后状态变化。

## 3. 存储和任务

默认 `AppConfigDir/backups/mysql/<connection-id>/<backup-id>.catdbbackup`；导入文件归入 imported；任务临时信息位于 backup-jobs/<job-id>。开发与生产目录隔离。自定义目录不可用则失败，不静默回退；切换目录不迁移旧文件。删除连接不级联删除备份。

SQLite 复用现有迁移机制：

- backup_records：id、name、driver、engine、connection_id/name、database_name、server_version、format_version、row_codec_version、storage_root_id、artifact_path、file_size、sha256、consistency_level、object_count、row_count、status、metadata_json、created_at、completed_at。
- backup_jobs：id、backup_id、job_type、status、phase、target_connection_id、target_database、safety_backup_id、processed_objects/rows/bytes、plan_json、result_json、error_code/message、started_at、finished_at。
- backup_storage_roots：id、name、path、is_default、created_at。

任务状态 queued → preflight → running → finalizing → succeeded；异常终态 failed/canceled/interrupted。文件状态 creating/ready/missing/corrupt/unsupported/failed，与任务状态及一致性等级分离。非一致性文件可以 ready，但风险永久保留。

同目录 .partial 写入，关闭 ZIP、校验、同步文件后原子发布；SQLite 与文件系统不能共同原子提交，启动时对账修复孤立文件和中断任务。失败不得发布成功归档。禁止正在恢复/导出的文件被删除。删除索引与删除文件区分。移动文件后允许重新定位并验证。

同一目标库冲突任务互斥；连接别名可能指向同一实例，尽可能识别并提示，不能保证外部客户端互斥。安全备份是恢复的子任务，避免父子锁死。关闭窗口不停止任务；退出应用提示运行任务；异常退出后不自动续传。取消恢复仅回滚尚未提交的可回滚批次，记录已执行 DDL。

## 4. UI

数据库对象树新增备份节点：新建、导入、全局管理；记录操作：恢复、SQL 导出、文件导出、校验、重命名、详情、删除。全局管理按连接、数据库、类型、时间、文件状态、一致性筛选，保留失去源连接的记录。

新建窗口：名称、整库完整内容（固定）、一致性策略、压缩、限速、超时、存储目录。恢复向导：目标 → 内容及对象 → 冲突策略 → 预检与确认。覆盖显示删除范围、依赖、目标身份、安全备份和不可事务回滚风险。任务中心显示真实对象数、行数、字节、速率、耗时和阶段；对象比例不冒充数据比例，不默认 COUNT(*)。

## 5. 安全与资源

凭据仅通过现有 Keyring，SSH/TLS 不降级；文件权限限制当前用户，Windows 按 ACL 实现。外部归档视为不可信，哈希不证明真实性。DDL 需解析和审核，禁止意外跨库写入、危险语句和路径穿越；不记录密码和业务数据。V1 文件未加密，UI 明示。

初始参数：单任务单读取/写入连接；备份、恢复各最多一个并发任务；32 MiB 数据块；Deflate 3；批量 INSERT 1000 行或 4 MiB 目标上限；MDL 等待 10 秒；监控 5 秒；限速默认不限，超时可配置。参数为建议，需实测。监控权限不足降级并提示。限速可能延长快照和 Undo 保留。

## 6. 建议代码布局

- internal/dbdriver/backup.go、backup_types.go
- internal/core/backup/：manager、coordinator、restore、job、progress、consistency、resource_control、monitor、reconcile；archive/：manifest、writer、reader、codec、checksum、version
- internal/services/backup_service.go；internal/storage/：backup、backup_job、backup_storage
- internal/nativeapp/backup/：create、restore、manager、detail、progress、settings；接入现有 tree/model/main/settings/locales
- plugins/mysqldrv/backup/：provider、engine、metadata、snapshot、engine_check、ddl_guard、export、restore、datatype、dependency、health_monitor、sql_export；compatibility/、adapter/

实施前阅读 AGENT.md、AGENTS.md、ARCHITECTURE.md、Taskfile.yml，检查实际包结构和循环依赖，复用现有连接、传输、存储及国际化机制。

## 7. 实施顺序

1. 通用接口、版本适配、迁移与任务框架。
2. 归档协议及独立测试。
3. MySQL 完整备份。
4. 同版本空库恢复及真实数据库演练。
5. 选择性、结构/数据及覆盖恢复。
6. 文件管理、SQL 导出及对账。
7. MyGo UI。
8. 全版本、平台、安全及性能验收。

配套文档：BACKUP_FORMAT_V1.md、MYSQL_BACKUP_DESIGN.md、BACKUP_TEST_PLAN.md。覆盖前默认安全备份、允许显式跳过；事件默认不激活、无法安全处理触发器则拒绝数据恢复等属于补充工程策略。尚未核验最新工作树或运行测试。
