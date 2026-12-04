---
title: 豆包语音渠道接入（seed-tts-2.0）
description: 用火山引擎语音专属 API Key 接入豆包语音合成 2.0，支持 instruction 情感控制。
category: channel
order: 30
---

# 豆包语音渠道接入（seed-tts-2.0）

本文说明如何把**火山引擎豆包语音合成 2.0（seed-tts-2.0）**接成一条渠道，并通过 `/v1/audio/speech` 调用。

> 豆包语音合成走的是**火山语音服务**（`openspeech.bytedance.com`），不是方舟大模型（`ark.cn-beijing.volces.com`）。两者的 API Key **不通用**。

## 1. 准备语音专属 API Key

1. 登录[火山引擎控制台](https://console.volcengine.com/)。
2. 进入「智能语音交互 / 语音合成」控制台，创建或打开一个语音应用（Agent Plan 企业版语音同样适用）。
3. 在应用详情里复制**专属 API Key**。

这个 key 会作为上游请求头 `X-Api-Key` 使用。方舟大模型的 key 填到这里会返回 401。

## 2. 新建渠道（管理员三步）

1. 后台「渠道 → 新建」，Provider 选择**字节火山引擎（渠道类型 40）**。
2. 填写：
   - **密钥**：上一步的语音专属 API Key；
   - **模型**：`seed-tts-2.0`（必须一字不差；声音复刻用 `seed-tts-2.0-standard`）；
   - **分组**：`default` 或你的目标分组；
   - **Base URL**：留空即可（默认使用 `https://openspeech.bytedance.com/api/v3/tts/unidirectional`）。
     需要换域名或走代理时可填主机（如 `https://tts-proxy.example.com`）或完整端点。
3. 保存并启用渠道。

保存后：

- 该分组的 `GET /v1/models` 立刻能看到 `seed-tts-2.0`；
- 渠道列表点「测试」会对 TTS 模型发一句 10 字左右的文本，返回合法音频即视为通过。

> 如果 `GET /v1/models` 看不到模型、调用返回 503「无可用渠道」，说明当前分组下没有启用渠道声明该模型。检查渠道的**模型列表**是否包含 `seed-tts-2.0`，以及渠道是否启用。

## 3. 调用示例

```bash
KEY=你的中转 key
BASE=https://oneapi.wnbgj.com

curl -s -o /tmp/a.wav -w '%{http_code} %{size_download}\n' \
  -X POST $BASE/v1/audio/speech \
  -H "Authorization: Bearer $KEY" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "seed-tts-2.0",
    "input": "这只票的生意本质是卖服务器芯片。",
    "voice": "zh_female_shuangkuaisisi_uranus_bigtts",
    "response_format": "wav"
  }'
```

### instruction 情感控制

`instruction` 会原样写入上游 `additions.context_texts`，用于控制语气。`prompt`、`context_texts` 是等价别名：

```bash
curl -s -o /tmp/happy.wav -X POST $BASE/v1/audio/speech \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{
    "model": "seed-tts-2.0",
    "input": "这只票的生意本质是卖服务器芯片。",
    "voice": "zh_female_shuangkuaisisi_uranus_bigtts",
    "response_format": "wav",
    "instruction": "用热情兴奋的语气"
  }'
```

- 不传或传空字符串时**不会**发送 `additions`，默认音色表现不变；
- 上限 500 个字符，超出返回 400；
- 网关不会改写、截断或过滤文本内容。

### 模型别名 `doubao-tts`

网关默认内置全局别名 `doubao-tts` → `seed-tts-2.0`（后台「模型别名」页可修改或删除）。也可以自行新增别名，或使用渠道的 `model_mapping`：

- 内置：`doubao-tts` → `seed-tts-2.0`
- 自定义渠道 `model_mapping` 时，渠道模型列表需要同时包含别名和真实模型名，否则路由阶段找不到渠道。

别名是配置项，不在代码里硬编码。

## 4. 参数映射

| OpenAI 字段 | 火山字段 | 说明 |
|---|---|---|
| `input` | `req_params.text` | 必填 |
| `voice` | `req_params.speaker` | 音色 ID，必填 |
| `response_format` | `req_params.audio_params.format` | `wav`（默认）/ `mp3` / `pcm` / `ogg_opus` |
| `speed` | `req_params.audio_params.speech_rate` | `round((speed-1)*100)`，钳制到 `[-50,100]` |
| `instruction` / `prompt` / `context_texts` | `req_params.additions.context_texts` | 火山要求 `additions` 是 JSON 字符串 |

响应始终是聚合后的完整音频，`Content-Type` 与 `response_format` 对应（`audio/wav`、`audio/mpeg`、`audio/pcm`、`audio/ogg`），不会把 NDJSON 透传给客户端。

## 5. 错误处理

| 场景 | HTTP | 说明 |
|---|---|---|
| 上游 401/403 | 401 | message 会提示检查「语音专属 API Key」，而不是方舟 key |
| 上游业务码 `3000–3999` | 400 | 参数/音色非法（例如 `3050` 音色不存在），message 为上游原文 |
| 上游业务码其它非 `0`/`20000000` | 502 | 上游故障，message 为上游原文 |
| 上游返回非 JSON 行 | 502 | 错误信息带上游原始行 |
| 连接中断 / 缺少结束码 `20000000` | 502 | 不会把半截音频当成功返回 |
| 超过 120 秒 | 502 | 单次语音合成超时 |

## 6. 计费

- 豆包 TTS 按**字符**计费，复用现有字符型 TTS 计费路径；计费字符数取 `input` 的 Unicode 字符数。
- 默认价目表已登记 `seed-tts-2.0` 与 `seed-tts-2.0-standard`，**单价为占位值（30 元 / 百万字符）**，请按火山官方商务价在后台「定价」页调整。
- 余额不足或分组无权限时，请求会在打上游之前被拦截。

## 7. Token 与权限

不需要为 TTS 单独创建 token、独立鉴权或按能力的 key 白名单：

- **同一个 token** 在同一个分组内，可以调用 `/v1/chat/completions`、`/v1/audio/speech` 和 `/v1/models`；
- 只有「模型不在该分组」时才会拒绝；
- 如果 token 设置了模型白名单，把 `seed-tts-2.0` 加进去即可，不需要额外的能力开关。
