# Sophteam Agent 桥接方案（Team 桥）

> 目标：把「仅 SophTeam 可用」的额度（`SOPHTEAM` / `SOPHTEAM_CODE` 信控 + `sophteamOnlyBalance`）
> 通过 Sophteam 官方的 digital-employee Agent 接口，包装成标准 OpenAI / Anthropic 兼容 API，
> 挂在现有 `sophnet2api-panel` 网关上，默认关闭、可单独开启、可只跑 Team 通道做隔离测试。

## 1. 背景与实测结论

- 上游 `creditLimitScope = SOPHTEAM` 的信控额度（新用户额度）官方文档口径「仅适用于 SophTeam Agent」；
  `sophteamOnlyBalance`（2026-12-29 邀请赠金重分类）也不在 `currentBalance` 里，普通 API 不可用。
- 实测：普通 API（`api.sophnet.com/v1`、`www.sophnet.com/api/open-apis/v1`）都不认这部分额度（402）；
  只有 Sophteam 产品（`sophteam.sophnet.com` 的 digital-employee Agent）会扣它。
- 实测扣费优先级：普通余额（充值/赠送）先用；普通余额为 0 时才扣 `SOPHTEAM` 信控（111263：欠费 19.42 → 19.44）。
- 实测 Agent 调用方式（与 Sophteam 客户端 1.1.12 的 team 模式一致）：
  1. `GET /api/digital-employee/servers/{org}/agents` 取 Agent 列表（每个账号 5 个内置：DeepSeek / Qwen / GLM / Kimi / 指挥官）
  2. `POST /api/digital-employee/servers/{org}/agents` 创建桥专用 Agent（`{name, description, persona:{directive}, model, payer_confirmed:true}`；`GET /api/digital-employee/agents/{id}` 轮询就绪）
  3. `PATCH /api/digital-employee/servers/{org}/agents/{id}/profile` `{model, version}` 切换模型（409 `conflict_version` 重读重试）
  4. `GET/PATCH /api/digital-employee/agents/{id}/dm-reasoning` `{effort, version}` 设置思考强度（levels: `default/low/medium/high/max`）
  5. `POST /api/digital-employee/servers/{org}/channels` 建一个**长期复用**的群聊（只拉目标 Agent，`agent_reply_modes.agent = mention_only`、`agent_introduce.agent = false`）；每账号一个，进程内缓存（实测复用比每次新建快约 2.5×）
  6. `POST /api/digital-employee/messages/send` 发消息（`ch_id`、`server_id`、`text`、`muid`、`kind: "text"`、顶层 `mentions: [{uid, name, kind:"agent"}]`）
     - **实测单条消息上限 8000 字符**（超限返回 422 `Messages are limited to 8000 characters`）；长 prompt 自动分片发送
  7. 轮询 `GET /api/sophteam/v1/runs/{run_id}` 直到 `status` 终态（`done` / `failed` / `cancelled`），取 `output.message_id`；
     `steps_detail[].kind == "thinking"` 的文本作为思考内容透出
  8. `GET /api/digital-employee/channels/{ch_id}/messages?limit=50` 按 `message_id` 取回复文本
  9. `DELETE /api/sophteam/v1/channels/{ch_id}/messages/{id}` 每轮结束清理群聊消息（复用群聊的上下文隔离）；`PUT /api/digital-employee/channels/{ch_id}/rules` `{base_version, markdown}` 写群规则（系统提示载体）
  10. `DELETE /api/sophteam/v1/agents/{id}` 删除 Agent 必须带 JSON body `{"confirm": true, "confirm_name": "<Agent 名>"}`（否则 422）；删除可能异步（503 `runtime_unavailable` pending 时重试 DELETE 即可）
  11. `POST /api/digital-employee/agents/{id}/stop` 停止卡在 `waiting_user`（如 `tool_result_unknown`）的 run（`{mode:"graceful", reason}`）
- 鉴权：直接用账号的 SophNet 会话 JWT（`accounts/<uid>.json` 的 `token`，与面板共用续期逻辑）。

## 2. 总体架构

```
客户端 OpenAI/Anthropic 请求
   │  model = sophteam/<slug>
   ▼
server.Handler.chatCompletions ──► sophteamRoute（enabled / only_mode 判定）
   │
   ├─ 普通模型 ──► 原有 SophNet 转发路径（完全不变）
   │
   └─ sophteam/* 模型 ──► Sophteam 桥
        1. 解析请求（messages / tools / tool_choice / response_format / reasoning_effort / stream）
        2. 序列化成单条 prompt（含工具协议说明）；超 8000 字符自动分片
        3. 选号：仅从「有受限额度」的账号里选（普通余额 ≤ 0 优先）；全忙则等账号释放
        4. 取/建专用 Agent → 按请求切模型 + 思考强度 → 临时 channel
        5. 分片发消息（最后一片 @Agent）→ 轮询 run → 取回复/思考 → 删 channel
        6. 解析工具调用 JSON → 生成标准 OpenAI 响应（JSON 或 SSE）
        7. 写入用量台账 + 请求记录（channel = sophteam）
```

`/v1/messages`（Anthropic）与 `/v1/responses`（Codex）已经由 `messages.go` / `responses.go`
转成 OpenAI chat JSON 后统一进 `chatCompletions`，因此**三种协议自动同时支持**，无需单独实现。

## 3. 模型、思考强度与上下文

### 3.1 模型（13 个，与 Sophteam 控制台 `/api/models_config` 对齐）

| 对外模型 id | Sophteam model id | 显示名 | 倍率 | 支持思考强度 | 默认回退内置 Agent |
|---|---|---|---|---|---|
| `sophteam/peak` | `model-cmodel` | 巅峰 | ×8 | low/medium/high/max | 指挥官 |
| `sophteam/tier-peak` | `tier-peak` | 卓越 | ×4 | low/medium/high/max | 指挥官 |
| `sophteam/tier-professional` | `tier-professional` | 专业 | ×2.2 | （不支持） | 指挥官 |
| `sophteam/tier-efficient` | `tier-efficient` | 高效 | ×0.6 | low/medium/high/max | 指挥官 |
| `sophteam/glm-5.3` | `model-glm-5-3` | GLM-5.3 | ×1.6 | low/high/max | GLM |
| `sophteam/qwen3.8-max` | `model-qwen-3-8-max` | Qwen3.8-Max | ×1 | low/medium | Qwen |
| `sophteam/deepseek-v4-pro` | `model-deepseek-v4-pro` | DeepSeek-V4-Pro | ×1 | high/max | DeepSeek |
| `sophteam/qwen4-max-preview` | `model-qmodel-latest-63c08e9a` | Qwen4-Max-Preview | ×1 | low/high | Qwen |
| `sophteam/qwen3.8-flash` | `model-qfmodel` | Qwen3.8-Flash | ×0.2 | low/medium | Qwen |
| `sophteam/kimi-k3.1-pro` | `model-kmodel-latest-1bf1c1b6` | Kimi-K3.1-Pro | ×2 | low/high/max | Kimi |
| `sophteam/glm-5.3-flash` | `model-gfmodel` | GLM-5.3-Flash | ×0.2 | high/max | GLM |
| `sophteam/deepseek-v4.1-flash-1017` | `model-dfmodel` | DeepSeek-V4.1-Flash-1017 | ×0.2 | low/high/max | DeepSeek |
| `sophteam/minimax-m3.1-flash` | `model-mmodel` | MiniMax-M3.1-Flash | ×0.2 | low/medium/high/max | 指挥官 |

- 接受 `sophteam/<slug>`、`sophteam-<slug>`、`sophteam:<slug>`；也支持 raw model id、中文显示名与常用别名（如 `sophteam/deepseek`→`deepseek-v4.1-flash-1017`、`sophteam/glm`→`glm-5.3`、`sophteam/kimi`→`kimi-k3.1-pro`、`sophteam/qwen`→`qwen4-max-preview`）。
- **必须带 `sophteam` 前缀**（或整串恰为 `sophteam`）；不带前缀的名字不会进 Team 桥，避免和普通 SophNet 模型名冲突。
- `sophteam` / `sophteam/auto` / `sophteam/commander` 视为默认模型 `sophteam/deepseek-v4.1-flash-1017`（最便宜 ×0.2，有 ≈ 单价）。4 个 tier 模型无 ≈ 单价，面板显示「未定价」。
- `GET /v1/models` 在桥启用时追加 13 个模型（`context_length: 1000000`、`max_output_tokens: 48000`、`efforts`、`price_factor`、`model_id`、`display_name`）；`only_mode=true` 时只返回这些模型。

### 3.2 思考强度（reasoning effort）

- OpenAI：`reasoning_effort`（`minimal|low|medium|high|xhigh|max`）
- Anthropic：`thinking: {type: "enabled", budget_tokens}` → 转成 `reasoning_effort`（budget 越大 effort 越高：≤2048 low、≤8192 medium、≤32768 high、更大 max）
- Responses：`reasoning.effort`
- 空 / `auto` → `default`（每次请求未指定都会重置回 `default`，避免上一个请求的强度残留）；
- 请求的强度不在该模型 `reasoning_efforts` 里时**就近收敛**到最近档（如模型只支持 high/max 时 low→high）；模型不支持思考强度（`tier-professional`）固定 `default`。
- 实现：`ensureSophteamAgentSettings` 缓存 `agent -> (model, effort, version)`（10 分钟快路径）；需要变更时 `PATCH profile`（用 `config_version`）→ `PATCH dm-reasoning`（用新 version）；遇到 409 `conflict_version` 重读后重试（最多 3 次）。
- 思考内容：run 的 `steps_detail[].kind=="thinking"` 汇总为 `reasoning_content`（OpenAI 非流式/流式）、`thinking` 块（Anthropic）、`reasoning` summary（Responses）；`content` 保持纯正文不变。
- 平台噪音清理：部分模型回复里会带 `<!-- sophteam-attention: ... -->` 注释（平台注入），桥在解析前去掉所有 HTML 注释再做工具调用解析。

### 3.3 上下文

- 底层模型（`cn:DeepSeek-V4.1-Flash-1017` 等）在 SophNet `/v1/models` 声明的窗口是 **1,000,000 tokens**、最大输出 48,000，桥在 `/v1/models` 与面板模型列表按此上报。
- **Agent 每轮只看得到最近约 9 条消息**（8 条历史 + 1 条触发消息），**没有摘要/压缩**，超过部分直接丢弃（2026-12-31 实测）：
  - 9 条全见；12 条见 4–12；20 条见 12–20；51 条见 43–51（第 1 片放了随机 secret，Agent 明确回「看不到」）；
  - 不是 token 限制：3 条 6.5k 字符消息全见；400k 字符（51 片）只见最后 9 片。
  - 单条 `messages/send` 上限 8000 字符，桥自动把长 prompt 切成 `[部分 i/N]` 多片顺序发送（前面的片不带 mention，最后一片 @Agent）。
  - 结论：**有效上下文 ≈ 8 片 × 7968 字符 ≈ 6.4 万字符**；超过 8 片时最早的片（系统提示、工具定义、对话开头）会被丢弃。
- **优化（2026-12-31）**：
  - **系统约束走群规则**（`PUT /api/digital-employee/channels/{ch_id}/rules`，≤8KB）：`[角色]` + `[SYSTEM]` + `[OUTPUT FORMAT]` 写进群规则，**每轮必然可见**，不受消息窗口影响；实测规则能压制 Agent 内置人设提示（写「禁止自我介绍」后不再自报家门）、并承载 JSON 输出约束（10 片丢了前 2 片仍遵守）。
  - **工具定义与协议挪到最后一片**（`[TOOL PROTOCOL]` 位于 `[CONVERSATION]` 之后）：实测 10 片时也能正确触发 `tool_calls`；放第一片则在超过 8 片时被丢弃。
  - **复用群聊**：每账号一个长期群聊，每轮结束清理消息（`DELETE .../channels/{ch}/messages/{id}`），实测约 2.5× 提速（27s → 10~13s）。
- 超时：`timeout_seconds`（默认 120s）之外，按 prompt 大小动态放宽（每 1000 字符 +200ms，封顶 15 分钟），适配多分片长上下文。

## 4. 请求格式兼容（OpenAI Chat Completions）

- 请求字段：`model`、`messages`（system/user/assistant/tool，content 支持字符串与多段数组）、
  `tools`、`tool_choice`、`parallel_tool_calls`、`response_format`、`stream`、
  `stream_options.include_usage`、`reasoning_effort`、`max_tokens`/`max_completion_tokens`/`temperature` 等。
  Agent 不支持采样参数：`temperature`/`top_p`/`max_tokens`/`stop`/`n` 等被接受但忽略（不报错）。
- **messages 序列化**：拆成两份：
  - **系统提示（写入群规则，`PUT .../channels/{ch}/rules`）**：固定 `[角色]` 指令（纯文本、不用自己工具、不自我介绍、不提群组平台）、`[会话]` 说明、`[SYSTEM]`（system 消息）、`[OUTPUT FORMAT]`（`response_format` 为 `json_object` / `json_schema` 时）；每轮必然可见、不受消息窗口影响。
  - **消息 prompt（发到群聊）**：`[CONVERSATION]` 按角色逐条展开（`assistant` 的 `tool_calls`、`tool` 的 `tool_call_id` 都保留），**工具内容放在对话之后**：
    - `[TOOLS]`：`tools` 的 JSON 定义（`tool_choice: "none"` 时不提供）；
    - `[TOOL PROTOCOL]`：要求需要调工具时**只输出** `{"tool_calls":[{"id","type","function":{"name","arguments"}}]}`；支持 `tool_choice`：`none`（不提供工具）、`required`（要求至少调一个）、`{type:"function", function:{name}}`（要求调用指定工具）、`parallel_tool_calls:false`（最多一个）；
    - 放在末尾是为了落在最近约 8 条消息的可见窗口内（实测放第一片时超 8 片会被丢，放最后一片时 10 片也能触发）。
- **工具调用解析**：仅当请求带 `tools` 且 `tool_choice != "none"` 时解析回复；支持直接 JSON、```json 代码块、
  前后带说明文字；`arguments` 是对象时自动序列化成字符串；输出标准 `tool_calls` + `finish_reason: "tool_calls"`。
  后续请求把 `role: "tool"` 的结果带回对话，Agent 会基于结果继续。
- **响应**：
  - 非流式：`{id, object:"chat.completion", created, model, choices:[{index, message:{role, content, reasoning_content?, tool_calls?}, finish_reason}], usage}`
  - 流式（`stream:true`）：标准 SSE 帧 `chat.completion.chunk`（role delta → `reasoning_content` delta 分片 → content delta 或 tool_calls delta → finish_reason → 可选 usage chunk → `data: [DONE]`）。
  - `usage`：按 prompt/回复文本估算 token（面板与上游 SophNet 同一套字符估算法），`total_tokens = prompt + completion`（completion 含思考文本）。
  - 错误：`{"error":{"message","type","code"}}`，标准 HTTP 状态码。

## 5. 开关、隔离与可观测性

### 5.1 配置（`config.json` → `sophteam`）

```json
"sophteam": {
  "enabled": false,
  "only_mode": false,
  "base_url": "https://sophteam.sophnet.com",
  "org_id": "srv_sophteam",
  "timeout_seconds": 120,
  "poll_interval_ms": 1000,
  "max_concurrency": 2,
  "max_attempts": 3,
  "account_uids": [],
  "dedicated_agent": true,
  "agent_name": "sophnet2api Bridge"
}
```

- `enabled`：总开关，**默认 false**。关闭时 `sophteam/*` 模型不可用（返回 400 明确提示），普通 API 完全不受影响。
- `only_mode`：仅 Team 模式（测试用）。开启后：
  - 非 `sophteam/*` 模型请求返回 503 `sophteam_only_mode`；
  - 图片 / 音频 / 视频接口同样返回该错误；
  - `GET /v1/models` 只返回 sophteam 模型；
  - `model` 为空或 `auto` 时默认 `sophteam/deepseek-v4.1-flash-1017`。
  - 面板、`/healthz`、`/v1/models` 不受影响。
- `account_uids`：可选白名单（小范围灰度/单账号验证）。非空时桥只使用这些账号。
- `dedicated_agent`（默认 `true`）：每个账号创建一个**桥专用 Agent**（名称 `agent_name`，默认 `sophnet2api Bridge`），
  模型和思考强度只在这个专用 Agent 上切换，**不会动账号自己的内置 Agent（DeepSeek/Qwen/GLM/Kimi/指挥官）的模型与设置**；
  专用 Agent 创建失败时回退到内置 Agent（按模型的 `FallbackAgent`）。
- 热生效：面板保存配置后 `ApplyRuntime` 立即生效（无需重启）。

### 5.2 面板开关与状态

- 「系统设置 → Sophteam Team 桥」分组：
  - 启用 Team 桥（switch）、仅 Team 模式（switch）
  - 基址 / 组织 ID / 超时 / 轮询间隔 / 最大并发 / 最大尝试次数 / 账号白名单（list）
  - 专用 Agent（switch）/ 专用 Agent 名称（默认 `sophnet2api Bridge`）
- 分组顶部显示实时状态条（来自 `GET /panel/api/sophteam`）：
  启用状态、仅 Team 模式、可用受限账号数、低余额账号数、受限额度合计、模型列表（13 个）、专用 Agent 配置。

### 5.3 请求记录可区分

- `reqlog.Event` 新增 `channel` 字段：普通请求 `sophnet`，Team 桥 `sophteam`。
- 面板「请求记录」页：
  - 新增「通道」列：`API` / `Team` 标签；
  - 新增筛选下拉「全部通道 / 标准 API / Team 桥」；
  - 详情里显示通道；
  - 运行日志的对话流水行在 Team 请求后追加 `| via=team`。
- 用量台账按模型分桶：`sophteam/*` 单独一行，与普通模型自然分开。

### 5.4 账号选择与并发（只用受限额度）

- 面板刷新余额时（`noteBalance`）计算每个账号的受限额度：
  `SophteamQuota = (scope 非 ALL 且未锁定时的 creditLimit − currentDebt，>0 部分) + sophteamOnlyBalance`
  并写入池的余额快照（`balances.json` 新增 `restricted` 字段，向后兼容）。
- 桥选号条件：未禁用、未冷却、受限额度 > 0、不在已尝试集合、不在 `account_uids` 白名单外；
  排序：**普通 API 可用余额 ≤ 0 的账号优先**（保证扣的是受限额度），其次受限额度高者优先，再按最久未使用。
- 桥层并发：全局 `max_concurrency` 信号量 + 每账号同时只跑一个 Agent run（`sophClaim`）。
  账号全忙时请求在信号量内**短等待**（300ms 轮询）直到有账号释放，而不是直接 503；
  等待上限按 `max_concurrency` 放大（每个并发槽 240 次 ≈ 72s，默认 2 槽 ≈ 144s）仍无空号才返回 503 `sophteam_account_busy`。
- 失败换号：最多 `max_attempts` 个账号；401 记会话失效（`NoteSessionDead`），其他错误只换号不罚号。
  **保留第一次真实错误**（后续「没有其他账号可换」不会把它覆盖成 `no_sophteam_account`）。
- 错误码：`sophteam_disabled`(400)、`sophteam_only_mode`(503)、`no_sophteam_account`(503，白名单/无受限额度)、
  `sophteam_account_busy`(503，全忙超时)、`sophteam_timeout`(504)、`sophteam_auth`(502)、
  `agent_waiting_user`(502，上游 run 停在 waiting_user 如 tool_result_unknown：连续 5 次轮询后自动 stopAgent 清理并快速失败)、`sophteam_error`(502，上游错误原文)。

## 6. 稳定性与回滚

- 默认 `enabled=false`：代码部署本身不会改变任何现有行为。
- 开启后也只影响 `sophteam/*` 模型请求；普通模型路径（选号/转发/重试/计费）零改动。
- 灰度：先 `account_uids: ["111263"]` 单账号验证，再清空白名单放开全部受限账号。
- 出问题：面板把 `enabled` 关掉即可立即回滚（热生效）。
- 每账号复用同一个群聊，每轮结束清理该群消息（专用 Agent / 群聊与账号内置 Agent 私聊完全隔离）；群聊不可用（被删）时自动重建。
- 复用群聊的说明：机器人首次进群有初始化成本（约 15s），复用后每轮约 10s。
- 请求超时由 `timeout_seconds` 控制（长 prompt 自动放宽）；客户端断开（ctx cancel）时停止轮询并清理。

## 7. 测试与验收

### 7.1 单元测试（离线）

- `internal/sophteam`：httptest 模拟 Agents / CreateChannel / SendMessage / Run / Messages / DeleteChannel /
  GetGroupRules / SetGroupRules / DeleteChannelMessage / Agent 详情 / CreateAgent / 切模型 / 思考强度 / 删除 Agent / 错误响应；`SplitMessage`、`SendChunkedMessages`；`Run.Thinking()`。
- `internal/server`：
  - prompt 序列化（system 进群规则、`[CONVERSATION]` + 工具协议在末尾、`[OUTPUT FORMAT]` 进群规则）
  - 复用群聊：3 次请求只建 1 次群聊、不删群、每轮清理消息；群规则写入 system；工具定义在最后一片
  - 额度耗尽（`model_budget_exhausted`）→ 503 `sophteam_quota_exhausted` + `StopAgent`
  - tool_calls JSON 解析（直接 JSON / 代码块 / 带说明文字 / 非法）
  - 端到端（fake Sophteam 服务）：非流式、流式、tools、tools 流式、两轮 tool、tool_choice 各模式、parallel、
    `/v1/messages`、`/v1/messages` tools/stream/thinking、`/v1/responses`、`/v1/models`
  - `only_mode` 拒绝普通模型；`enabled=false` 拒绝 sophteam 模型；账号白名单/受限额度选号
  - 模型目录 13 个、别名规则、effort 映射与就近收敛；专用 Agent 创建/复用/切模型/重置 effort
  - `reasoning_content`（OpenAI 非流式/流式、Anthropic thinking）
  - 长 prompt 分片（每片 ≤8000、仅最后一片带 mention、尾部不丢）
  - 首次错误不被覆盖；并发等待账号释放（3 路并发单账号全 200）；平台 HTML 注释清理
  - run 停在 `waiting_user`：连续 5 次轮询后快速失败（`agent_waiting_user`）并调用 `StopAgent`
  - 请求记录 `channel=sophteam` / `sophnet`
- `internal/pool` / `internal/sophnet`：受限额度快照与 `SophteamQuota` 计算。
- `internal/reqlog`：channel 过滤与归档读缓存 key。

### 7.2 线上实测（部署后）

1. 部署后先保持 `enabled=false`：验证普通 `cn:DeepSeek-Flash` 正常（无回归）。
2. 开启 `enabled=true` + `account_uids=["111263"]`，刷新余额，验证：
   - `/v1/models` 出现 13 个 `sophteam/*` 模型（1M context、48k output、efforts）；
   - 非流式 / 流式对话（含 `reasoning_content`）；`/v1/messages`（含 thinking）、`/v1/responses`（含 reasoning.effort）；
   - 13 个模型逐个可用 + 切模型/思考强度生效（Agent 专用，不动内置 Agent）；
   - tools：第一轮返回 `tool_calls`，带 `tool` 结果第二轮返回正文；流式 tools、tool_choice none/required/specific；
   - 请求记录出现 Team 标签/通道筛选；111263 的 SOPHTEAM 信控余额下降（`currentDebt` 增加）。
3. 清空 `account_uids`，确认自动选到受限账号（普通余额 ≤ 0 优先）。
4. 普通模型再次验证无回归。

## 8. 已知限制

- Sophteam Agent 是完整 Agent（带系统提示/记忆/工具），不是裸模型；桥复用每账号一个长期群聊（每轮清理消息），
  首次约 15 秒（进群初始化），之后约 10 秒/轮（长 prompt 更久）。
- **上下文硬上限：每轮只看得到最近约 9 条消息**（8 条历史 + 1 条触发消息），**超过部分直接丢弃**（无摘要/压缩）。
  单条消息 8000 字符上限 → 有效上下文约 6.4 万字符。超过 8 片时最早的片会丢（系统提示与工具协议已分别搬到
  群规则和最后一片来规避，但对话本身开头超过 6.4 万字符仍会被截掉）。
- 不支持 token 级真实流式（等 Agent 完整回复后一次性下发 SSE）；不支持图片输入（文本占位提示）。
- 采样参数（temperature/top_p 等）被忽略；Agent 自身的工具仍可能被平台侧触发（群规则/提示中已要求不要使用）。
- 思考强度是**账号级串行**改动 Agent 配置：同一账号的并发请求会互相排队（桥层每账号单在途），不会串设置。
- 这是对 Sophteam 客户端内部接口的封装，非官方公开 API，存在变更/限流风险；只建议自用、小流量。
- 上游平台偶发把 run 挂到 `waiting_user`（如 `tool_result_unknown`，实测一次平台级故障期间所有账号/模型都卡住）：
  桥连续 5 次轮询仍为 `waiting_user` 时自动 `stopAgent` 清理并返回 502 `agent_waiting_user`，不空等超时。
- 账号额度耗尽时上游返回 `display_state=waiting_user` + `reason_code=model_budget_exhausted`；
  桥识别后返回 503 `sophteam_quota_exhausted`（会 `StopAgent`），提示换账号或充值。
- 计费估算：面板的「≈费用」按底层 SophNet 模型价目估算；Sophteam 实际扣费（观测到极短一轮约 ¥0.12~0.24）可能不同。

## 9. 验收要点（2026-12-30~31 实测，10.0.1.36:7868）

- 开关：默认关闭时 `sophteam/*` 返回 400 `sophteam_disabled`、`/v1/models` 不含 Team 模型；开启后 13 个模型（`context_length=1000000`、`max_output_tokens=48000`、`efforts`、`price_factor`）。
- 协议：`/v1/chat/completions`（非流式/流式）、`/v1/messages`（含 thinking/tools）、`/v1/responses`（含 reasoning.effort）全部通过。
- 工具：tools 非流式/流式、两轮 tool 结果、`tool_choice` none/required/specific、parallel 均通过。
- 推理：`reasoning_effort` 映射（low/medium/high/max、就近收敛、无参数重置 default）与 `reasoning_content`/thinking 块透出通过。
- 隔离：复用群聊每轮清理消息（3 次请求只建 1 次群聊、不删群、每轮清消息），暗号测试跨请求不串；专用 Agent 只改自身模型/强度，不动内置 Agent。
- 并发：6 路并发、8 请求压测（混合模型/思考强度/流式/tools）全部 200、内容不串；账号全忙时等待释放后成功。
- 长上下文：**实测窗口 = 最近约 9 条消息**（分片发送时 9 片全见、12 片见 4–12、20 片见 12–20、51 片见 43–51；放第 1 片的随机 secret Agent 明确回「看不到」）；旧结论「600k/800k 答对 needle」已被复测推翻（当时 needle 在末尾或可猜）。系统提示走群规则 + 工具协议放最后一片后，10 片也能正确触发 tool_calls。
- 计费：实测单次极短调用约 ¥0.12~0.24（SOPHTEAM 信控 `currentDebt` 增加）；面板 ≈费用为估算值。
- 上游故障：曾遇平台级 `waiting_user/tool_result_unknown` 卡死（直连上游、多账号/模型/新建 Agent 均复现）；桥快速失败并 `stopAgent` 清理（单测覆盖）。
- 回归：普通模型（`cn:DeepSeek-V4.1-Flash-1214`）正常；请求记录 `channel=sophteam`/`sophnet` 可区分；`go test ./...` 全绿。
