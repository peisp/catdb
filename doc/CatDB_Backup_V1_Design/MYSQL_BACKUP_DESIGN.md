# CatDB MySQL Backup V1 — 引擎详细设计

状态：设计，未实现或实测。配套总体设计、文件协议和测试计划。

## 1. 版本适配

支持目标 MySQL 5.7、8.0、8.4；同发行版且 Major.Minor 相同才允许恢复，Patch 差异须预检。5.7→8.0、8.0→8.4、MariaDB 均拒绝。SELECT VERSION(), @@version_comment 识别版本及发行版；结合实际能力探测，未知能力默认拒绝。不得静默转换约束、字符集、排序规则或类型。

VersionAdapter 负责元数据查询、DDL、字段及索引能力、会话参数、兼容性报告；共用逻辑集中于 common，差异分别由 mysql57/mysql80/mysql84 实现。检查生成列、不可见列/索引、函数索引、CHECK 实际执行、JSON、表达式默认值、空间 SRID、认证和 SQL mode。预检等级 Compatible/Warning/Incompatible/Unknown，后两者阻止执行。V1 不做跨版本转换。

## 2. 备份预检与元数据

通过现有 Session Manager OpenDedicated 获取专用连接池，固定 *sql.Conn，复用 SSH/TLS/Keyring。检查版本、权限、磁盘空间、引擎、对象完整可见性及类型支持。不能读取视图、例程、触发器或事件完整定义时失败。整库指用户数据库的表、数据、视图、例程、触发器、事件，不含全局用户、授权、系统库、物理日志或实例配置。

SHOW CREATE DATABASE/TABLE/VIEW/PROCEDURE/FUNCTION/TRIGGER/EVENT 与 information_schema 结合采集。保存原始 DDL、结构化列/索引/外键、对象依赖、创建环境、DEFINER、事件状态。禁止简单正则替换 DDL。使用正确标识符引用。

## 3. 一致性快照

```sql
SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ;
START TRANSACTION WITH CONSISTENT SNAPSHOT, READ ONLY;
```

所有 InnoDB 行数据通过同一物理连接、同一事务普通非锁定 SELECT 读取，不使用连接池随机分配、FOR UPDATE 或多连接并行。事务结束 COMMIT，异常 ROLLBACK 并关闭专用连接。网络中断不得重连续传。

例如 A 库存=100、B 订单=10，快照建立后业务新增订单并通过触发器扣库存，真实数据变为 99/11；备份仍为 100/10。外键级联和触发器的事务内修改同样遵循快照。无需监听 binlog 或重扫变化表。

严格模式默认拒绝非事务表。用户允许混合模式时，InnoDB 仍使用快照，MyISAM/MEMORY 等按实际读取时刻备份，整库不具有统一时间点保证；记录表名、引擎和风险。非事务表可能存在自身锁竞争。

MVCC 不保证 DDL 一致性。备份前后比较对象列表及规范化结构指纹（区分 AUTO_INCREMENT 等动态属性），利用自然 MDL、设置 lock_wait_timeout，发现可观察变化或查询异常则失败。要求备份期间避免 DDL；不能声称指纹证明无 DDL。结构一致性标为 conditional，与行数据一致性分开。V1 不主动全局锁表。

## 4. 流式备份

预检 → 采集元数据 → 建立快照 → 读取对象定义 → 顺序读取所有表 → 结束前检查结构 → 释放快照 → 完成归档校验 → 发布文件及索引。

使用显式列清单、rows.Next/Scan、检查 rows.Err；生成列不作为可写数据，包含不可见列。避免 OFFSET 分页和默认 COUNT(*)。精确 DECIMAL、unsigned、BLOB、零日期、TIME、TIMESTAMP、JSON、BIT、ENUM/SET、空间数据按协议无损编码。固定时区 UTC，保留 SQL mode 与字符集，禁止驱动默认转换导致精度丢失。单行超限明确失败。压缩、编码、哈希在客户端完成。任何对象失败导致整库任务失败。

## 5. 恢复预检

先校验完整归档，再检查目标身份、版本、权限、容量、对象冲突、列类型、字符集、排序规则、DEFINER、依赖及危险 DDL。支持同名或不同名数据库、同实例或其他实例；改名须通过可靠 SQL 解析处理限定名，无法安全识别动态 SQL 或跨库副作用时拒绝。不能全局字符串替换。计划绑定归档哈希、目标身份及对象范围，执行前复核。

选择性恢复构建依赖图：外键、视图、函数、例程、触发器、事件及跨库引用。缺失依赖提示加入或验证目标已有兼容对象。检查反向依赖，禁止无确认删除未选中对象。循环外键通过延迟创建并验证处理。

## 6. 恢复模式

| 模式 | 规则 |
|---|---|
| 完整 | 创建结构及导入数据，再恢复约束与其他对象 |
| 仅结构 | 不导入数据；覆盖结构可能删除原表数据，须确认 |
| 仅数据 | 目标表必须存在且兼容，空表导入或明确替换数据 |

不支持智能合并、INSERT IGNORE、REPLACE INTO。仅数据模式检查列、精度、NULL、主键、生成列、字符集、外键和触发器。MySQL 无通用会话级关闭触发器开关，存在无法安全处理的触发器时拒绝。清理数据前检查外键级联，禁止误删未选中表。对非事务目标，不能承诺批次回滚。

完整恢复默认阶段：创建基础表（延迟外键/触发器）→ 参数化批量 INSERT → 添加并验证外键 → 按依赖创建函数、过程、视图 → 触发器 → 事件（默认禁用）→ 校验。实际顺序由依赖决定。使用可靠 DDL 解析分离外键，不能用正则；FOREIGN_KEY_CHECKS 重新开启不自动验证已有数据，必须实际添加约束或独立验证。触发器最后创建，防止重复执行历史业务逻辑。DEFINER 不得静默替换或提升权限。

批次默认 1000 行、4 MiB 目标，按 max_allowed_packet、参数数量和单行大小动态调整；数据使用参数化语句，错误停止，不跳过。保存并恢复会话设置，专用连接关闭。验证实际数据、行数、对象和约束；必要时明确校验范围及成本。

## 7. 覆盖恢复

默认拒绝冲突；用户可选择覆盖指定对象或完整覆盖数据库（后者仅完整整库恢复）。展示精确删除、重建、依赖、目标身份与影响范围，二次确认。建议默认安全备份目标整库，失败阻止覆盖；显式跳过需额外确认。生产覆盖要求维护窗口、停止相关业务写入，安全备份前即开始停写；CatDB 无法仅凭 UI 保证外部写入已停止。

DDL 隐式提交，不能保证全库原子回滚。失败/取消时记录已删除、已创建、已提交数据、失败及未执行对象、安全备份 ID。停止后续操作，回滚当前可回滚批次；不自动再次删除或执行破坏性回滚。由用户根据安全备份发起恢复。

## 8. 运行影响及资源控制

在线 InnoDB 快照允许普通 DML，但消耗 CPU、磁盘、网络、Buffer Pool，长事务延迟 Undo purge，MDL 可能阻塞 DDL，排队 DDL 也可能影响后续业务。非事务表可能产生表锁。恢复消耗写入、索引、Redo/Undo/Binlog，可能造成复制延迟。同实例新库也共享资源，独立资源实例影响较小。

单物理连接读取/写入，限速、超时、取消、MDL 等待控制；限速不能保证服务器 I/O 硬上限，过慢会延长快照。独立监控连接每 5 秒（建议）读取 Threads_running、Innodb_buffer_pool_reads、Innodb_data_reads/writes、Innodb_row_lock_waits、trx_rseg_history_len、innodb_trx、metadata_locks 等可用指标。计数器按差值解释；权限不足降级。V1 不修改全局配置，不自动负载调度。

## 9. 实施边界

复用现有连接和传输机制；版本适配、快照、DDL guard、类型、依赖、SQL exporter 独立测试。参考 MySQL 官方文档：https://dev.mysql.com/doc/refman/8.4/en/innodb-consistent-read.html 与 https://dev.mysql.com/doc/refman/8.4/en/innodb-multi-versioning.html 。本设计未实时核验各版本文档或实际服务器，具体 SQL、权限及类型行为以测试结果为准。
