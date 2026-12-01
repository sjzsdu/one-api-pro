# 集成模式与坑位清单

## 模式 A：第三方应用自动开户（管理员凭据驱动）

适用于：你的应用有自己的注册流程，每个终端用户注册后要自动在 oneapi 拿到账号 + 令牌。

```text
终端用户注册
   ↓
POST /api/user/            {username, password}          → data.id
   ↓
POST /api/token/user       {user_id, name, remain_quota} → data.key（sk 本体）
   ↓
POST /api/topup            {user_id, quota}              → 账户余额充值
   ↓
应用侧保存 {oneapi_user_id, oneapi_token_id, "sk-"+key}
   ↓
用户消费 → 应用用 sk- 调 /v1/* → oneapi 自动扣费 + 写消费日志
   ↓
查账：GET /api/user/search?keyword=<用户名>
      GET /api/log/?username=<用户名>&token_name=<令牌名>
```

**应用侧要持久化的三样东西**：`oneapi_user_id`、`oneapi_token_id`、`sk-` 密钥。别只存用户名——用户名可能被改，id 不会。

**令牌命名建议**：`app_u_<你的用户id>`。日志接口按 `token_name` 精确过滤，命名规范才能把某个终端用户的账单独筛出来。

**额度补发时机**：终端用户充值/续费时，先 `POST /api/topup` 补账户余额，再 `PUT /api/token/user` 补令牌额度。两者都要动，见下面的「双闸门」。

**额度耗尽后恢复**：`PUT /api/token/user {id, remain_quota: 8, status: 1}` 一次调用即可（管理员接口校验提交后的额度）。

**风控**：停用 `PUT /api/token/user {id, ..., status: 2}`；彻底删除 `DELETE /api/token/user/:id`（日志保留）。

## 模式 B：普通用户自助管理（用户自己的 access token）

适用于：终端用户自己在 oneapi 后台管令牌，或你的应用只服务一个账号。

```text
用户拿个人中心的 access token（UUID）
   ↓
POST /api/token/           {name, remain_quota}          → data.key
   ↓
PUT  /api/token/           {id, name, remain_quota, ...}  → 改额度（耗尽后恢复需两步）
DELETE /api/token/:id
   ↓
查账：GET /api/user/self（余额）、GET /api/log/self?token_name=...（明细）
```

## 模式 C：服务账号 + 多令牌（余额共享）

一个普通用户账号挂 N 个令牌，每个终端用户一个令牌。**令牌额度是每人上限，账户余额是共享总池**——一个人用超会把池子吃光，所有人一起 403。只有在终端用户之间不需要隔离时才选这个模式。

## 坑位清单

| 坑 | 表现 | 处理 |
| --- | --- | --- |
| **双闸门** | 令牌有额度但调用仍报「用户额度不足」 | 账户余额与令牌额度**都要**充足（`model/token.go` 的预扣校验同时查两者） |
| **单位错位** | 充了 10 元却显示 10 万元 | `/api/*` 的 quota 一律「元」，别乘 1e6 |
| **sk 前缀** | 带上 `sk-` 报「无效的令牌」 | 接口返回的 `key` 不含前缀，调用时补 `sk-` |
| **凭据混用** | `/api/*` 报「access token 无效」 | 管理端点用 UUID access token，不用 `sk-` |
| **自助两步走** | 加额度后令牌仍不可用 | 自助 `PUT` 要分两步；管理员 `PUT` 一次搞定 |
| **access token 轮转** | 昨天还能用的 token 今天 401 | `GET /api/user/token` 每次生成新值，旧值立即失效，别反复调 |
| **角色边界** | admin 给 admin/root 建号被拒 | 管理员接口只能操作角色等级低于自己的用户 |
| **分页** | 只看到 10 条记录 | `?p=N` 翻页，每页 10 条 |
| **日志类型** | 查不到消费记录 | `type=2` 才是消费；`type=0` 是全部 |
| **额度耗尽状态** | 令牌状态变 4（额度耗尽） | 补额度后按上面的两步走恢复启用 |

## 鉴权失败速查

| 报错 | 原因 |
| --- | --- |
| `无权进行此操作，access token 无效` | 给 `/api/*` 发了 `sk-` 令牌或过期的 access token |
| `无权进行此操作，未登录且未提供 access token` | 没带 `Authorization` 头 |
| `用户额度不足` | 账户余额不够（令牌额度可能够，账户不够） |
| `令牌额度不足` | 令牌 `remain_quota` 不够 |
| `该令牌状态不可用` | 令牌被停用（status=2） |
| `该令牌额度已用尽` | 令牌 `remain_quota` 为 0 |
| `无法为权限大于等于自己的用户创建令牌` | 角色边界，admin 不能动 admin/root |
