---
name: oneapi-user-api
description: "Trigger: oneapi 账号接口, 建号, 代发令牌, 查余额, 查消费日志, 第三方应用对接 oneapi. 用 /api/* 管理接口管理账号、令牌、额度与账单。"
license: Apache-2.0
metadata:
  author: "sjzsdu"
  version: "1.0"
agent_created: true
---

# OneAPI 账号接口对接（/api/*）

## Activation Contract

需要用 `/api/*` 管理接口管理账号、令牌、额度或账单时加载：普通用户自助管理、第三方应用注册后自动建号发令牌、查余额与消费明细。推理调用（`/v1/*`）用 `oneapi-wnbgj`。

## Hard Rules

- **凭据不混用**：UUID access token → `/api/*`；`sk-` → `/v1/*`。给 `/api/*` 发 `sk-` 会被拒。
- **额度单位是「元」**（1 元 = 1e6 内部额度），不要自己乘 1e6。
- **双闸门**：调用要求令牌额度与账户余额同时充足，只补一个会被拒。
- **凭据从环境变量读**，不硬编码、不回显。
- **角色边界**：管理员接口只能操作角色等级低于自己的用户（root 除外）。

## Decision Gates

| 场景 | 走哪条路 |
| --- | --- |
| 用户管自己的令牌 | 自助 `POST/PUT/DELETE /api/token/` |
| 第三方应用给终端用户开户 | 管理员 `POST /api/token/user`（先 `POST /api/user/` 建号） |
| 令牌额度耗尽后恢复 | 管理员 `PUT /api/token/user` 一次带 `remain_quota`+`status:1`；自助要两步 |
| 查某用户花费 | `GET /api/log/?username=&token_name=` |

## Execution Steps

1. 取凭据：用户用个人中心的 access token（UUID）；管理员另备 admin/root 的。
2. 建号：`POST /api/user/` → `data.id`。
3. 发令牌：`POST /api/token/user` → `data.key`，调用时用 `sk-`+`key`（key 本体无前缀）。
4. 加额度：账户 `POST /api/topup`；令牌 `PUT /api/token/user`。
5. 调用：`Authorization: Bearer sk-<key>` 调 `/v1/*`。
6. 查账：`GET /api/user/search?keyword=` 查余额，`GET /api/log/?username=&token_name=` 查明细。

## Output Contract

返回：调用过的接口与请求体、user id / token id、sk 密钥（仅当用户明确要）、余额与用量核对结果。凭据只报「已设置 / 未设置」。

## References

- `scripts/oneapi_account.py` — CLI：建号 / 发令牌 / 改令牌 / 充值 / 查余额 / 查日志。
- `references/api-endpoints.md` — 端点、请求体、响应、curl 示例。
- `references/integration-patterns.md` — 三种集成模式时序与坑位清单。
