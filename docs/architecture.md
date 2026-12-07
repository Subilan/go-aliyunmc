---
title: 模块划分与 API 前缀
description: lab 与 forum 同进程运行的目录边界、共享与独立的部分，以及新增模块的方式。
---

# 模块划分与 API 前缀

lab（控制台）与 forum（论坛）在同一个 Go 进程中运行，代码按模块组织：

```
internal/
  common/          # 共用：配置、DB、共享 User、session 工厂、Casbin 模型、日志、HTTP 包装
  modules/
    lab/           # lab 业务：路由、任务、监控、阿里云、lab RBAC 策略
    forum/         # 论坛业务：forum_* 表、权限节点、内容管线、上传与后台 API
    bot/           # 机器人接入：/bot-v1 的本机回环访问控制与路由
    plugin/        # 游戏插件接入：/plugin-v1 的 Bearer Token 认证、白名单查询与玩家事件上报
    entities.go    # 合并各模块的 GORM 实体，供 DEV AutoMigrate 与 Atlas 使用
```

依赖方向固定为 `modules/* → common`；`common` 不得 import 任何业务模块。`bot` 与 `plugin` 是接入适配层，
后续业务 handler 可以 import `lab` / `forum` 的服务包；反向依赖（`lab` / `forum` import 这些接入层）不允许。
后端主动调用机器人 HTTP 接口的客户端位于 `internal/common/botapi`，业务模块可直接使用。

## 共享与独立

| 项目 | 共享方式 |
|---|---|
| 用户与凭据 | 同一张 `users` 表；注册只在 lab 提供 |
| 登录态 | 独立。lab 使用 `lab_session`（Path `/lab-v1`）；forum 前台使用 `forum_session`（Path `/forum-v1`），后台使用 `forum_admin_session`（Path `/forum-v1/admin`） |
| RBAC | lab 使用共享 `perm_util` 的角色模型；forum 自持 `sub,dom,perm` 模型，权限节点直接授予用户并支持板块级范围，`users.role == superuser` 作为破窗兜底 |
| 数据库 | 同一个库、同一份迁移版本序列（`internal/common/migrations`） |
| 配置 | 同一个 `config.toml` / `store.toml`，由 `internal/common/config` 加载 |

## API 前缀

- lab：`/lab-v1/...`，由 `internal/modules/lab.Bind` 注册。
- forum：`/forum-v1/...`，由 `internal/modules/forum.Bind` 注册。
- bot：`/bot-v1/...`，由 `internal/modules/bot.Bind` 注册；仅接受本机回环地址的直连请求，未启用机器人时不注册。
- plugin：`/plugin-v1/...`，由 `internal/modules/plugin.Bind` 注册；供游戏服务器插件读取白名单与上报玩家事件，使用 Bearer Token 认证，未启用插件接口时不注册。
- 根路径 `GET /` 保留为进程级健康检查。

不提供旧路径兼容；前端与后端需要同批上线。

## 新增一个模块

1. 在 `internal/modules/<name>` 下创建入口：`Prefix`、`MustInitialize()`、`Bind(*gin.Engine)`。
2. 需要独立登录态时，用 `internal/common/session_util.New(cookieName, cookiePath)` 创建自己的 manager，
   并在 `cmd/aliyunmc/main.go` 的 `session_util.InitStore` 中注册。
3. 需要独立 RBAC 时，在模块内维护自己的 Casbin 模型、权限点目录与 enforcer。
   forum 的做法（`internal/modules/forum/perms`）可直接参考：权限节点存数据库，启动时同步。
4. 有自己的表时，创建 `modules/<name>/models` 并实现 `Entities()`，
   再由 `internal/modules/entities.go` 合并。
5. 在 `cmd/aliyunmc/main.go` 中调用模块的 `MustInitialize()` 与 `Bind()`。
