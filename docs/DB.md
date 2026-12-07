---
title: 数据库变更与迁移
description: 数据库框架、版本化迁移的生成与应用，以及数据迁移与测试库。
---

# 数据库变更与迁移

本文说明项目的数据库访问框架、schema 的管理方式，以及修改实体后如何生成和应用迁移。

## 基本框架

| 组件 | 职责 |
|---|---|
| GORM（`internal/common/store/models/`、`internal/modules/*/store/models/`） | 定义实体与 schema 的唯一事实来源；运行时读写数据库 |
| Atlas CLI + `atlas-provider-gorm` | 读取 GORM 实体，与已有迁移做差量，自动生成 SQL |
| golang-migrate | 运行时按版本顺序执行 SQL，并在 `schema_migrations` 表记录已应用版本 |

系统只支持 **MySQL**。生产环境的 schema 变更走版本化迁移；DEV 模式在启动时由
`store.AutoMigrate()` 调用 GORM AutoMigrate 直接补表，不要求每次改模型都生成迁移。
测试通过 `internal/common/testutil.OpenMySQLTestDB()` 在 MySQL 上创建临时数据库，并调用
`store.MigrateDSN()` 应用同一套版本化迁移，因此测试使用的 schema 与生产一致。

生产实际运行的是 **MariaDB**（Debian 12 自带 10.11），因此 Atlas 的 dev 数据库也必须是 MariaDB：
`atlas.hcl` 使用 `docker+maria://_/mariadb:10.11/dev`。如果用 MySQL 8 作为 dev 库，生成的 DDL 会带
`utf8mb4_0900_ai_ci`，而 MariaDB 不支持该 collation，迁移会在生产执行时直接失败。

相关文件：

```
atlas.hcl                     # Atlas 配置（MariaDB dev 库）
internal/common/migrations/atlasloader/   # 独立 Go module，把 GORM 模型输出为 MySQL DDL
internal/common/migrations/
  embed.go                    # //go:embed mysql/*.sql
  README.md                   # 迁移目录的详细说明
  mysql/
    <version>_<name>.up.sql
    <version>_<name>.down.sql
    atlas.sum                 # Atlas 完整性校验
internal/common/store/migrate.go     # store.Migrate()：运行时应用迁移 + 旧库基线
internal/common/store/models/entities.go             # 共享实体 Entities()（User）
internal/modules/lab/models/entities.go        # lab 实体 Entities()
internal/modules/entities.go                         # 合并全部模块的 Entities()
```

## 为什么生产不使用 AutoMigrate

`AutoMigrate` 直接对比模型与数据库并修改 schema，问题在于：

- 变更没有历史，无法在部署前 review 或回滚；
- 多实例/多环境之间的实际 schema 容易漂移；
- 对已有大表做隐式变更风险不可控。

生产因此使用版本化迁移：模型仍然决定“目标 schema”，但落到数据库的每一步都先变成可提交、可审计的 SQL。
DEV 模式不追求可审计性，`store.AutoMigrate()` 会在启动时直接按模型补表，方便本地迭代。

## 修改数据库的流程

### 1. 修改 GORM 模型

共享实体（目前只有 `User`）放在 `internal/common/store/models/`，lab 专属实体放在
`internal/modules/lab/models/`，论坛实体放在 `internal/modules/forum/models/`（已包含 `forum_*` 全部表）。

新增实体时，必须把它加入对应包 `entities.go` 的 `Entities()`：

```go
func Entities() []any {
    return []any{
        &YourNewModel{},
    }
}
```

`internal/modules/entities.go` 的 `modules.Entities()` 负责合并共享层与各业务模块的实体列表，
DEV 启动时的 `store.AutoMigrate(modules.Entities()...)` 与 Atlas 的 atlasloader 都使用这一份列表。
遗漏会导致 DEV 缺表，或让 Atlas 看不到新表并生成删表差量。

### 2. 生成差量迁移

```bash
make migrate-diff MIGRATION_NAME=add_your_change
```

等价于：

```bash
atlas migrate diff --env mysql add_your_change
```

Atlas 会：

1. 启动临时 MariaDB 10.11 dev 数据库（Docker）；
2. 在该库中回放 `internal/common/migrations/mysql/` 的已有迁移；
3. 通过 `internal/common/migrations/atlasloader` 读取当前 GORM 模型；
4. 对比两者，把差量写入新的 `<version>_<name>.up.sql` / `.down.sql`。

生成前需要本机有 `atlas` CLI，并确保 Docker 正在运行。

### 3. Review 并提交

检查 `.up.sql` / `.down.sql`：

- 是否有意外的 `DROP`/`ALTER`；
- 索引、默认值、字符集是否符合预期；
- down 迁移是否能安全回滚。

确认无误后提交迁移文件。如果手工改过 SQL，需要重新计算校验和：

```bash
atlas migrate hash --env mysql
```

### 4. 应用迁移

```bash
./aliyunmc migrate
```

迁移 SQL 已通过 `//go:embed` 编译进二进制，部署时不需要额外文件。
`migrate` 只读取 `config/store.toml`，不会加载云凭证、SSH 私钥等配置。

本地开发（`make dev`）不需要执行这一步：DEV 启动时会自动 `AutoMigrate`。

生产部署时不需要手工执行：production 仓库的 deploy workflow 会在切换 `current` 之前，
用暂存目录里的新二进制自动执行 `migrate`。迁移失败会中止 workflow，线上 release 和
`current` 均保持不变。因此迁移应当保持 additive，旧二进制要能在新 schema 上继续运行。

## 数据迁移（SQL）

一次性数据回填放在 `internal/common/migrations/data/`，文件名与对应的 schema 迁移同名，只把后缀换成
`.addendum.sql`：

```
internal/common/migrations/
  mysql/20261017062544_task_output_lines.up.sql
  data/20261017062544_task_output_lines.addendum.sql
```

`store.Migrate()` 在 `m.Up()` 之后读取当前 schema 版本，并执行所有版本号不大于它的数据迁移。
因此它们和 schema 迁移在同一次 `./aliyunmc migrate`（也就是 production deploy workflow 的
迁移步骤）中自动完成。

约定：

- 数据迁移**没有独立版本表**：每次 migrate 都会重新执行，SQL 必须幂等
  （`NOT EXISTS`、`INSERT IGNORE`、带条件的 `UPDATE` 等）。
- 只放 DML，不要放 DDL；DDL 会让事务失去原子性。
- 文件必须能对应到 `internal/common/migrations/mysql/` 下的 `<name>.up.sql`，由 `migrations` 包的测试守护。
- 数据迁移不参与 Atlas 的差量和 `atlas.sum`；Atlas 只管理 `internal/common/migrations/mysql/`。

当前的回填 `20261017062544_task_output_lines.addendum.sql` 把旧版 `tasks.output` 作为单行
（`seq=1`）写入 `task_output_lines`，保留原始换行。`GetTaskOutputString` 会在行尾补一个
`\n`，所以重建结果与旧版一致。只处理已经结束的任务；发布期间仍在运行的任务会在后续
`migrate` 时补上。

## 发布窗口手工步骤（移除玩家列表采样器）

采样器移除后 `player_list_samples` 不再读写，但表保留（不 DROP、不新增迁移），`PlayerListSample`
模型标为 `Deprecated`，继续留在 `Entities()` 中以维持 Atlas 一致。历史数据以预生成的导入 SQL
交付，在**新版本启动之前**执行：

1. 备份数据库。
2. 停机（停止写入该表；停机期间的数据不会进入导入文件）。
3. 从 `config.toml` 删除 `[samplers.player_count]`；`DisallowUnknownFields` 会让仍带该段的配置
   启动失败。
4. 用新版本二进制执行一次 `./aliyunmc migrate`，但**不要启动应用**。本次发布包含
   `20261207081049_add_player_events`，会创建导入目标表 `player_events`。导入不能早于这一步：
   生产当前没有该表，而迁移是普通 `CREATE TABLE`，预建表会让 `migrate` 失败。此时仍在新版本
   对外服务之前。production deploy workflow 之后再次执行 `migrate` 会因版本已记录而跳过。
5. 执行
   `internal/common/migrations/manual/player_events_import_20261207.sql`：

   ```bash
   mysql -h <host> -u <user> -p <database> < player_events_import_20261207.sql
   ```

   - 由 2026-12-07 的 `gomc2` dump 在本地生成，已包含 `instances` 生命周期切分与
     `yasnoi → Yasnoiu`（`dd9dc794-cfcd-42d5-98c5-477eaa857e8f`）映射；
   - 438 行：219 login / 219 logout，8 个 UUID；`created_at` 取 `occurred_at`；
   - 只做 `INSERT IGNORE`，不经过 `playerevents.Record`，不会触发群播报；
   - 幂等：唯一键 `(uuid, event_type, occurred_at)`，重复执行不新增行；
   - 若 dump 之后白名单或样本还有本次以外的变化，必须重新生成，不能直接使用该文件。
6. 导入后核对（正常结果为空集，总数应为 438）：

   ```sql
   SELECT COUNT(*) FROM player_events;  -- 438

   SELECT uuid, SUM(event_type = 'login') AS logins, SUM(event_type = 'logout') AS logouts
   FROM player_events GROUP BY uuid HAVING logins <> logouts;

   SELECT uuid, login_at, logout_at
   FROM (
     SELECT uuid, occurred_at AS login_at, event_type,
            LEAD(occurred_at) OVER (PARTITION BY uuid ORDER BY occurred_at, id) AS logout_at,
            LEAD(event_type) OVER (PARTITION BY uuid ORDER BY occurred_at, id) AS next_type
     FROM player_events
   ) seq
   WHERE event_type = 'login' AND next_type = 'logout'
     AND logout_at > login_at + INTERVAL 24 HOUR;
   ```

   每个 UUID 的事件数应为：`ec2727f1…` 192、`8bdfbbd2…` 168、`5c94fc15…` 36、
   `1d3e9233…` 20、`2da21d0b…` 10、`f275f045…` 4、`dd9dc794…` 4、`3dae263f…` 4。
7. 部署并启动新版本。无需为了导入再重启：数据按请求读取，唯一缓存是排行榜的 30 秒结果缓存；
   导入只写数据库，幂等，重启也不会重复写入。

## 版本与基线

已应用的版本记录在 `schema_migrations` 表。正常升级时，golang-migrate 会按版本号从小到大执行尚未应用的迁移。

项目从 `AutoMigrate` 切换到版本化迁移时，已有数据库没有版本记录。`store.Migrate()` 的处理方式：

| 数据库状态 | 行为 |
|---|---|
| 全新数据库（没有 `users` 表） | 从第一个迁移开始执行 |
| 旧库（有 `users`，没有 `schema_migrations`，没有 `task_output_lines`） | 基线记为 `baseline`，只执行其后的迁移 |
| 已被旧 `AutoMigrate` 建过 `task_output_lines` | 基线记为 `task_output_lines`，不重复建表 |

基线检测只会在首次接入时生效；一旦 `schema_migrations` 存在，后续升级都走正常的版本比较。

### 当前迁移

| 版本 | 内容 |
|---|---|
| `..._baseline` | 引入版本化迁移前的完整 schema |
| `..._task_output_lines` | 任务输出按行分表 |
| `..._task_error_longtext` | 任务错误信息改为 longtext |
| `..._add_login_records` | 登录记录表（最近登录时间由此派生） |
| `..._add_player_events` | 玩家登录/登出事件表（插件上报，按 `(uuid, event_type, occurred_at)` 幂等） |
| `..._player_events_occurred_at_index` | 玩家事件按发生时间范围查询的索引（人数历史聚合） |

## 常见操作

```bash
# 查看迁移目录是否与模型一致（输出 "no changes" 表示一致）
atlas migrate diff --env mysql check

# 手工修改 SQL 后重新计算校验和
atlas migrate hash --env mysql

# 查看当前数据库版本
mysql -e "SELECT * FROM schema_migrations"
```

## 本地开发数据库

本地 MySQL 的业务库为 `gomc`，开发账号：

| 用户名 | 密码 | 数据库 |
|---|---|---|
| `gomcdev` | `123` | `gomc` |

`.dev/config/store.toml` 已按此配置，`make dev` 会直接连接该库。对应的连接配置为：

```toml
host = '127.0.0.1'
port = 3306
user = 'gomcdev'
password = '123'
dbname = 'gomc'
charset = 'utf8mb4'
```

`store.toml` 的默认值已经是 `gomcdev` / `123` / `gomc`，测试默认值同样是 `gomcdev` / `123`，
需要覆盖时使用 `GO_ALIYUNMC_TEST_MYSQL_*` 环境变量。测试不会使用业务库 `gomc`：
`OpenMySQLTestDB()` 会为每个测试包临时创建 `aliyunmc_test_<随机后缀>` 库并在结束后删除，
因此该账号还需要临时库的建库/删库与读写权限。新机器可用管理员账号初始化：

```sql
CREATE DATABASE IF NOT EXISTS `gomc` CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS 'gomcdev'@'localhost' IDENTIFIED BY '123';
GRANT ALL PRIVILEGES ON `gomc`.* TO 'gomcdev'@'localhost';
GRANT CREATE, DROP ON *.* TO 'gomcdev'@'localhost';
GRANT ALL PRIVILEGES ON `aliyunmc\_test\_%`.* TO 'gomcdev'@'localhost';
```

## 测试数据库

`internal/common/testutil.OpenMySQLTestDB()` 在测试 MySQL 上创建临时库，应用版本化迁移后安装到 `store.DB`。连接信息来自环境变量，未设置时使用默认值。

| 变量 | 默认值 |
|---|---|
| `GO_ALIYUNMC_TEST_MYSQL_HOST` | `127.0.0.1` |
| `GO_ALIYUNMC_TEST_MYSQL_PORT` | `3306` |
| `GO_ALIYUNMC_TEST_MYSQL_USER` | `gomcdev` |
| `GO_ALIYUNMC_TEST_MYSQL_PASSWORD` | `123` |

账号需要创建/删除临时库，以及在这些库内建表、读写和执行迁移的权限。本地默认使用 `gomcdev`；返回的 cleanup 会关闭连接并删除临时库。

## 注意事项

- **不要**在生产路径调用 GORM `AutoMigrate`。
- **不要**修改已经应用到任何环境的迁移文件；新增一个版本即可，否则已部署环境无法按序升级。
- 迁移应保持 additive / expand-contract：发布健康检查失败时会回滚二进制，但不会回滚数据库 schema。
- 每个迁移文件可能包含多条 SQL，运行时连接会自动附加 `multiStatements=true`。
- 迁移失败时 golang-migrate 会把 `schema_migrations` 标记为 dirty。此时需要先手工确认并修复数据库状态，再按需执行 `migrate force <version>`（CLI），不要直接删除版本表。
- 运行迁移前建议先备份数据库。
- 更详细的迁移目录说明见 `internal/common/migrations/README.md`。
