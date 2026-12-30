# CatDB Backup Format V1 — 文件协议

状态：设计规范草案。ZIP64、JSON、有类型二进制已确认；以下字节级细节为新增工程建议，须通过黄金样本测试后冻结，不代表已有实现。

## 1. 容器

扩展名 .catdbbackup；ZIP/ZIP64，Go archive/zip；默认 Deflate level 3，可不压缩。元数据 UTF-8 JSON。独立 formatVersion=1、rowCodecVersion=1；应用版本与数据库版本独立。未知必需版本拒绝读取，不能静默猜测。

```text
manifest.json
database.json
objects.json
schema/tables/000001.sql
schema/tables/000001.json
schema/views/000002.sql
schema/functions/...
schema/procedures/...
schema/triggers/...
schema/events/...
data/000001/chunk-000001.bin
```

对象 ID 在归档内唯一且稳定，路径不使用原始对象名。每个对象保存原始 DDL 和结构化元数据。数据块按表独立编号，目标 32 MiB 未压缩，单行超过目标时单独成块，不拆行。

## 2. Manifest

```json
{
  "format":"catdbbackup", "formatVersion":1, "rowCodecVersion":1,
  "backupId":"uuid", "name":"shop-full", "createdAt":"2026-12-30T00:00:00Z",
  "engine":"native", "backupType":"logical", "scope":"database", "content":"full",
  "source":{"driver":"mysql","flavor":"mysql","serverVersion":"8.4.3","database":"shop"},
  "consistency":{"mode":"snapshot","dataConsistency":"transactional_snapshot","schemaConsistency":"conditional","nonTransactionalTables":[],"warnings":[]},
  "compression":{"algorithm":"deflate","level":3}, "encryption":{"algorithm":"none"},
  "statistics":{"tables":1,"rows":100},
  "entries":[{"path":"database.json","size":123,"sha256":"<64 lowercase hex characters>"}]
}
```

示例数值仅示意。entries 必须覆盖除 manifest 自身之外的所有条目，size 与 SHA-256 针对解压后的原始字节；整文件 SHA-256 存 SQLite。拒绝重复路径、未声明条目、缺失条目和哈希不符。Manifest 最后写入，读取时通过 ZIP 中央目录定位。校验不提供真实性。禁止凭据、连接密码及密钥进入归档。

## 3. 元数据

database.json 保存原始库名、字符集、排序规则、SQL mode、时区、版本能力及数据库属性。objects.json 保存对象 ID、类型、名称、DDL 路径、元数据路径、依赖（含跨库及未知依赖标记）、行数、数据块路径及各块行数。

表元数据保存列顺序、名称、原生类型、逻辑类型、长度、精度、scale、unsigned、nullable、charset、collation、默认值、生成表达式、不可见属性、索引、约束、引擎、分区及 AUTO_INCREMENT 信息。明确可写列序列，生成列不进入普通写入序列；不可见列显式读取。其他对象保存 DEFINER、SQL SECURITY、创建时 SQL mode、字符集、排序规则、事件状态等适用属性。无法读取完整定义则失败，不宣称完整备份。

## 4. RowCodec V1（拟冻结规范）

所有固定宽度整数采用 little-endian。块头建议：4 字节 ASCII CDBR；uint16 codecVersion=1；uint16 flags=0；uint64 objectID（与对象索引十进制 ID 对应）；uint32 writableColumnCount。随后重复行记录直到条目 EOF；不允许截断或尾部垃圾。

每行：uint64 payloadLength（不含自身）；ceil(columnCount/8) 字节 NULL bitmap（第 i 列为第 i/8 字节的低位 i%8，1 表示 NULL）；非 NULL 列按元数据顺序编码。NULL 不写值，空字符串/空 BLOB 长度为零但 NULL 位为零。未使用 bitmap 位为零。变长值以 uint64 字节长度加原始字节编码。解码器必须校验长度、溢出、列数、对象 ID、块行数及剩余字节，不能按不可信长度直接分配内存。

| 类型 | 编码 |
|---|---|
| signed / unsigned integer | int64 / uint64 |
| DECIMAL | 变长精确十进制 ASCII，禁止 float 中转 |
| FLOAT / DOUBLE | IEEE754 32/64 位 |
| CHAR/VARCHAR/TEXT | 变长字节，记录编码及源字符集；必须验证无损读取与写回 |
| BINARY/BLOB | 变长原始字节 |
| DATE/DATETIME/TIME/TIMESTAMP | 变长 ASCII，保留零日期、负 TIME、超过 24h、微秒；TIMESTAMP 使用固定 UTC 会话 |
| JSON | 变长 JSON 字节，保证数据库语义而非内部物理表示 |
| BIT | 变长原始字节，位宽由元数据定义 |
| ENUM/SET | 建议保存数值序号/位掩码及原始类型定义，避免空值歧义 |
| GEOMETRY | uint32 SRID + 变长 WKB |

逻辑类型由表元数据定义，未知类型拒绝。生成列仅保存定义，必要时验收计算结果。文本字符集、浮点、空间类型及 ENUM/SET 必须通过真实服务器往返测试后冻结编码细节。

## 5. 读写与校验

流式读取、编码、压缩和哈希，内存有界；大 BLOB 允许独立块但须受配置及驱动能力限制，无法安全处理则失败。写入 .partial，完成归档、校验、同步并同目录原子发布。恢复前完整校验所有条目，执行时防止文件被替换（保持已验证文件句柄并复核读取内容）。

拒绝绝对路径、..、反斜杠歧义、重复条目、符号链接及异常条目；不需要解压到磁盘。设置可配置的条目数、单条目/总解压大小、元数据及行大小限制，防止 ZIP bomb，同时允许合法大型数据库。检查 CRC 与 SHA-256。

V1 encryption.algorithm=none；未知算法拒绝。未来加密协议另行设计，不使用传统 ZIP 密码。旧读者拒绝未知版本，新读者保留旧格式解码器。冻结后禁止改变已有字段语义；通过黄金文件、损坏样本和跨平台测试保证兼容。

## 6. SQL 导出

离线读取归档，不连接源库。支持 .sql/.sql.gz、全部或指定对象、结构/数据/完整。按依赖排序，触发器最后创建；事件默认不激活。正确生成 NULL、二进制 HEX、精确数值、字符转义、时间、SQL mode、DELIMITER。默认不生成 DROP DATABASE；破坏性语句需明确选择。标注源版本和一致性风险，不承诺跨版本 SQL 兼容。仅数据脚本需提示目标结构、触发器和外键前提。
