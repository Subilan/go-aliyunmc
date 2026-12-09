---
title: 问卷模块
description: 问卷数据模型、可见性与计次、公开 token/slug 及管理接口。
---

# 问卷模块

问卷运行在 lab 模块内，前缀为 `/lab-v1/survey`。管理接口要求 `operator` 角色，填写接口只要求
可选登录，具体能否填写由问卷的可见性决定。代码位于 `internal/modules/lab/survey/`。

## 数据模型

| 表 | 作用 |
|---|---|
| `surveys` | 问卷当前状态：标题、简介、当前版本发布时间戳、可见性、`max_submissions`、启用状态、填写页皮肤、公开 token、可选 slug |
| `survey_versions` | 每次实质内容变更产生的永久快照，题目以 JSON 存在 `questions` 列 |
| `survey_submissions` | 一次提交指向一个版本快照；登录用户额外记 `user_id`，IP 与登录账号共同参与计次，`deleted_at` 标记软删除 |

`surveys.title/description/version` 是当前版本的缓存，读取详情与填写页时都以
`survey_versions` 的快照为准。`version` 是版本发布时的 Unix 毫秒时间戳，同时用于定位快照和
展示发布时间。版本快照不可修改、不随问卷删除而删除，历史答案始终能对应当时的题目结构。

## 可见性与计次

| `visibility` | 谁能填写 | 计次身份 |
|---|---|---|
| `site` | 已登录的 lab 用户 | `ip` + `user_id` |
| `public` | 任何人，无需登录 | `ip` + `user_id`（登录时） |

`max_submissions` 是**每个 IP** 与**每个账号**各自的提交上限，不是整份问卷的总量：
同一 IP 无论匿名还是登录，最多提交 `max_submissions` 次；同一账号无论换多少个 IP，
也最多提交 `max_submissions` 次。登录提交同时占用两个配额，任一维度耗尽都会被拒。
计数覆盖该问卷的所有版本，升版不会重置。

管理员软删除一条提交后，该记录不再出现在提交列表与提交总数中，同时立即从对应 IP 与账号的
已用次数中移除；原始答案仍保留在 `survey_submissions`，`deleted_at` 不为空。

问卷 `enabled = false` 时，填写页与提交都返回 403，管理接口不受影响。

## 填写页皮肤

`skin` 决定公开填写页使用哪套外观，取值：

| `skin` | 外观 |
|---|---|
| `heroui` | 玩家中心默认的 HeroUI 页面（创建时的默认值） |
| `glass` | 官网风格的深色玻璃拟态整页皮肤，使用像素标题与大字号 |

皮肤属于设置字段，`PATCH` 切换时不产生新版本，也不会作废正在进行的填写；下一次打开填写页立即生效。
填写接口会在 `GET /lab-v1/survey/fill/:identifier` 的响应里带上 `skin` 与 `visibility`，客户端据此选择页面皮肤，并区分公开问卷（`public`，无需登录）与站内问卷（`site`）。

## 版本与提交

- 创建问卷时以当前 Unix 毫秒时间戳写入首个版本快照。
- `PATCH` 修改标题、简介或题目时，内容确实变化才以新的 Unix 毫秒时间戳产生版本；只改可见性、配额、
  启用状态或皮肤不升版。同一毫秒内不会复用版本号，时间戳会顺延到下一个毫秒。
- 填写页加载成功后即固定响应中的 `version`；之后问卷即使升版，页面仍按这个版本提交。
- 提交必须携带 `version`，服务端按该版本快照校验答案并写入对应的 `version_id`；不存在的版本返回 404。
- 配额耗尽同样返回 409「已达到最大提交次数」，客户端需按 `details` 文案区分，或直接提示用户。
- 提交按 IP 与登录账号计数在事务内完成，并通过锁定 `surveys` 行串行化，不会超配额写入。
- 管理员可按问卷与提交 ID 软删除提交，删除后的记录不参与 quota 计数，也不会再出现在提交列表。
- 版本历史永久保留，`GET /lab-v1/survey/:id?version=<timestamp>` 可读取任意历史版本；详情响应中的
  `versions` 按发布时间倒序列出全部版本，提交记录也保留版本时间戳。

## 公开访问标识

`public_token` 是 32 位十六进制字符串，随创建生成，始终可以访问填写页。问卷还可以设置可选的
`slug` 别名，让同一份问卷同时拥有便于分享的语义化地址：

```
GET  /lab-v1/survey/fill/:identifier
POST /lab-v1/survey/fill/:identifier/submissions
```

`:identifier` 可以是该问卷的 `public_token` 或 `slug`。slug 只允许 ASCII 英文字母、数字、横线
和下划线，长度 1～64；大小写可输入，但唯一性由数据库按不区分大小写判断。slug 全局不可重复，
也不能与任何问卷的 token 相同。两个命名空间保持不相交，避免同一路径对应两份问卷。

slug 是设置字段，修改或删除不会产生新版本，也不会改变 token、历史提交或配额。通过
`PATCH /lab-v1/survey/:id` 设置新值；传 `null` 或空字符串删除别名。删除后旧 slug 立即返回 404，
该别名可被其它问卷使用，原 token 继续可访问。

token 出现在 URL 路径中，会进入访问日志与浏览器 Referer，应视为可分享的链接凭证，不要放进
受保护页面之外的敏感上下文。链接外泄时用轮换接口立即失效：

```http
POST /lab-v1/survey/:id/rotate-token
```

轮换只更换 token，不改变 slug、历史版本或提交；旧 token 链接从下一次请求起返回 404。该接口仅
`operator` 可用。

## 管理接口

| 方法与路径 | 说明 |
|---|---|
| `GET /lab-v1/survey` | 分页列表，支持 `keyword`、`enabled`、`limit`、`offset`，附每份问卷的提交总数 |
| `POST /lab-v1/survey` | 创建问卷并写入首个时间戳版本，请求体含 `title`、`description`、`visibility`、`max_submissions`、`enabled`、`skin`、可选 `slug`、`questions` |
| `GET /lab-v1/survey/:id` | 详情；`?version=<timestamp>` 读取指定版本快照，省略时返回当前版本，并附全部版本时间戳 |
| `PATCH /lab-v1/survey/:id` | 更新；字段全部可选，内容变化产生新版本，`slug: null` 删除别名 |
| `DELETE /lab-v1/survey/:id` | 软删除，版本与提交保留 |
| `GET /lab-v1/survey/:id/submissions` | 提交分页列表，支持版本发布时间戳 `version`、`limit`、`offset` |
| `DELETE /lab-v1/survey/:id/submissions/:submission_id` | 软删除一条提交，并从提交列表、统计与 quota 计数中排除 |
| `POST /lab-v1/survey/:id/rotate-token` | 轮换公开填写 token |

所有管理接口都要求 `operator`，策略见 `internal/modules/lab/perms/policy.csv`。

## 填写接口

| 方法与路径 | 说明 |
|---|---|
| `GET /lab-v1/survey/fill/:identifier` | 按 token 或 slug 获取当前版本题目、可见性、皮肤、已用次数与剩余次数；`site` 问卷未登录返回 401 |
| `POST /lab-v1/survey/fill/:identifier/submissions` | 按 token 或 slug 提交答案，请求体为 `{"version": <timestamp>, "answers": [...]}` |

填写页不会把已填内容写入本地存储，也不做草稿恢复。页面提交前重载或关闭时由浏览器弹出确认；
确认后重新加载会取得问卷当时的最新版本，并从未填写状态开始。

`answers` 按题目逐条提交：

```json
{
  "version": 1765000000000,
  "answers": [
    {"question_id": "q1", "option_ids": ["o1"]},
    {"question_id": "q2", "option_ids": ["o2"], "text": "补充内容"},
    {"question_id": "q3", "text": "文本回答"}
  ]
}
```

题目 ID 为 `q1..qN`、选项 ID 为 `o1..oM`，由服务端按顺序生成，客户端传入的 ID 会被忽略。
选填题可以不带该项，也可以带一个空对象，两种写法都不会报错。必答题留空返回 400。

## 填空题约束

文本题在题目 JSON 中支持三个约束字段：

| 字段 | 默认值 | 作用 |
|---|---|---|
| `regex` | 空字符串 | 回答必须匹配的正则表达式；空字符串表示不启用 |
| `min_length` / `max_length` | `0` / `999` | 回答的 Unicode 字符数范围 |
| `multiline` | `true` | 填写页使用大文本框；`false` 时使用单行输入框 |

```json
{
  "type": "text",
  "title": "联系邮箱",
  "required": true,
  "regex": "^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\\.[A-Za-z]{2,}$",
  "min_length": 0,
  "max_length": 999,
  "multiline": false
}
```

长度范围必须满足 `0 <= min_length < max_length`。正则存在时优先执行正则校验，长度范围不参与校验；
没有正则时才检查长度。两种情况下文本回答都
不能超过 5000 字符的系统硬上限。`multiline` 只影响填写页控件，不改变提交格式或校验规则。
正则使用 Go RE2 语法，创建或更新问卷时会拒绝无法编译的表达式。

## 限制

| 项目 | 上限 |
|---|---|
| 标题 / 题目标题 / 选项文本 | 200 字符 |
| 简介 | 2000 字符 |
| 题目数 | 100 |
| 每题选项数 | 100 |
| 文本答案 | 5000 字符 |
| 文本题正则 | 500 字符 |
| 文本题长度上限配置 | 5000 字符 |
| 「其它」补充文本 | 500 字符 |
| slug | 64 字符 |
| 管理列表页大小 | 100 |
| 提交列表页大小 | 20（每条带完整答案） |

请求体由全局中间件限制为 4 MiB。

## 已知取舍

- 计次同时按 IP 与登录账号：NAT 后的多个用户共享一个 IP 配额；同一账号换 IP 也仍受账号配额
  限制，登录不会额外获得次数。匿名提交无法归属账号，因此登录后换到全新 IP 时不会计入匿名阶段
  的旧提交；这是公开问卷在不要求登录时的取舍。
- `ClientIP()` 依赖 `base.trusted_proxies` 配置，直连部署时使用对端地址，反向代理后需要显式配置，
  参见 [配置结构与参数](config.md)。
- 提交列表响应会随页大小线性增长，因此上限低于其它列表接口。
