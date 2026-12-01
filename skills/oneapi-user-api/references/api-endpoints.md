# one-api-pro 账号接口（/api/*）端点参考

所有 `/api/*` 接口返回统一信封：

```json
{ "success": true, "message": "", "data": <实际数据> }
```

失败也是 HTTP 200 + `"success": false`，**必须检查 `success` 字段**，只看 HTTP 状态码会漏掉错误。

## 凭据

| 凭据 | 形态 | 用途 | 请求头 |
| --- | --- | --- | --- |
| 账号 Access Token | UUID 字符串 | 全部 `/api/*` | `Authorization: <uuid>`（也接受 `Bearer <uuid>`） |
| 管理员 Access Token | UUID 字符串 | 管理员专属接口 | 同上 |
| 模型 Token | `sk-...` | 仅 `/v1/*` 推理端点 | `Authorization: Bearer sk-xxx` |

- Access Token 在个人中心生成，**每次重新生成都会立即作废旧的**（`GET /api/user/token` 是轮转的，拿到后要存好）。
- 管理员接口读不到用户的 access token，这是刻意设计：管理员只能通过 `POST /api/token/user` 拿到 sk 密钥。

## 额度单位

`/api/*` 的 `quota` / `remain_quota` / `used_quota` 一律以**元**为单位的浮点数（1 元 = 1,000,000 内部额度）。入参出参都是元，**不要自己乘 1e6**。

例外：`GET /dashboard/billing/usage`（sk 鉴权）的 `total_usage` 是「分」（OpenAI 兼容约定），与 `/api/*` 的「元」不是同一个单位。

## 管理员接口

### POST /api/user/ — 建号

```json
{ "username": "appuser01", "password": "appuser123", "display_name": "App User" }
```

约束：用户名 ≤12 字符、密码 8–20 位（`validate` 标签）。响应 `data` 为 `{ id, username }`。

### POST /api/token/user — 代发令牌

```json
{
  "user_id": 12,
  "name": "app_u_12",
  "remain_quota": 10,
  "expired_time": -1,
  "unlimited_quota": false,
  "models": null,
  "subnet": null
}
```

响应 `data` 为令牌对象，**`key` 字段是 48 位裸串，不含 `sk-` 前缀**，调用时自行拼接 `sk-` + `key`。

权限边界：
- 不能为角色等级 ≥ 自己的用户发令牌（admin 不能给 admin/root 发，root 可以给 admin 发）；
- 目标用户必须存在且处于启用状态；
- `status` / `used_quota` 不接受调用方传入，令牌一律建成「启用 + 已用 0」。

### PUT /api/token/user — 更新他人令牌

```json
{
  "id": 15,
  "name": "app_u_12",
  "remain_quota": 20,
  "expired_time": -1,
  "unlimited_quota": false,
  "models": null,
  "subnet": null,
  "status": 1
}
```

- `status` 可选：不传则保持原状态；`1` 启用 `2` 停用 `3` 过期 `4` 额度耗尽。
- 启用校验基于**提交后**的额度，因此「加额度 + 恢复启用」一次调用即可完成。
- 额度为 0 且非无限额度时不允许启用。

### DELETE /api/token/user/:id — 删除他人令牌

删除的是令牌行，**历史消费日志仍保留**（可按用户名 / 令牌名在 `GET /api/log/` 查到）。

### POST /api/topup — 管理员充值（账户余额）

```json
{ "user_id": 12, "quota": 20, "remark": "首充" }
```

`quota` 单位元，是**增加**而非设置。

### PUT /api/user/ — 设置用户额度

```json
{ "id": 12, "quota": 20 }
```

`quota` 单位元，是**设置**（覆盖）。显式传 `quota: 0` 也能把额度清零。

### GET /api/user/search?keyword= — 搜索用户

返回用户数组，含 `id` / `username` / `quota` / `used_quota`（元），**不含 access_token**。

### GET /api/log/ — 全站日志（可按用户名过滤）

| 参数 | 说明 |
| --- | --- |
| `username` | 用户名精确匹配 |
| `token_name` | 令牌名精确匹配 |
| `model_name` | 模型名 |
| `type` | 0 全部 1 充值 2 消费 3 管理 4 系统 |
| `start_timestamp` / `end_timestamp` | 秒级时间戳 |
| `p` | 页码，从 0 开始，每页 10 条 |

## 自助接口（普通用户）

| 接口 | 说明 |
| --- | --- |
| `GET /api/user/self` | 自己的信息与余额（`quota` / `used_quota`，元） |
| `GET /api/user/token` | **生成并返回** access token（轮转，旧值立即失效） |
| `GET /api/user/dashboard?start=&end=` | 按天 × 模型统计 |
| `GET /api/token/?p=N` | 自己名下的令牌列表（含各自剩余/已用，单位元） |
| `POST /api/token/` | 建令牌，响应 `data.key` 即 sk 本体 |
| `PUT /api/token/` | 改自己的令牌，body 同建令牌 + `id` |
| `DELETE /api/token/:id` | 删自己的令牌 |
| `GET /api/log/self` | 自己的日志，支持 `token_name` / `model_name` / `type` / 时间范围 / `p` |
| `GET /api/log/self/stat` | 自己的日志用量统计 |

### 自助改额度的两步走（重要）

`PUT /api/token/` 的启用校验读的是**改动前**的 `remain_quota`，所以额度耗尽（status=4）的令牌想恢复必须两步：

```sh
# 第一步：只加额度（status 不动，仍是 exhausted）
curl -X PUT "$BASE/api/token/" -H "Authorization: $ACCESS_TOKEN" -H "Content-Type: application/json" \
  -d '{"id":15,"name":"my-token","remain_quota":8,"expired_time":-1}'

# 第二步：只改状态
curl -X PUT "$BASE/api/token/?status_only=1" -H "Authorization: $ACCESS_TOKEN" -H "Content-Type: application/json" \
  -d '{"id":15,"status":1}'
```

管理员接口 `PUT /api/token/user` 没有这个限制（校验基于提交后的额度）。
