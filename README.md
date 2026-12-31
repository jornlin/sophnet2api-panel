# SophNet2API Panel

把 [SophNet](https://www.sophnet.com) 的账号会话与 API Key 池，包成本地 **OpenAI / Anthropic 兼容反代网关**，附 Web 管理面板。

- **三协议入站**：`/v1/chat/completions`（OpenAI）、`/v1/messages`（Anthropic）、`/v1/responses`（Codex），另有 `/v1/messages/count_tokens`、`/v1/images/*`（生图）、`/v1/videos`（视频生成）与 `/v1/audio/*`（语音合成/转写）
- **账号生命周期**：设备授权登录 / token 文件导入 / 续期 / 注销恢复（上游对短信、密码登录强制阿里云智能人机验证，面板只保留设备授权与 JSON 导入）
- **API Key 池**：多账号 Key 负载均衡、失效隔离、额度告警
- **额度可观测**：组织余额（充值/赠送/信控/欠费/阈值；API 可用余额扣除仅限 SophTeam 的信控额度）、数据看板、模型目录与定价、用量台账、请求记录、月度账单
- **Sophteam Team 桥**（默认关闭）：把仅 SophTeam 可用额度（`SOPHTEAM`/`SOPHTEAM_CODE` 信控剩余 + `sophteamOnlyBalance`）通过 Sophteam Agent 接口包装成标准 OpenAI / Anthropic 兼容 API（13 个模型、思考强度、流式与工具调用；专用 Agent 隔离；请求记录可按通道区分）
- 单二进制、内嵌面板（`/panel/`）、零第三方依赖

> **非官方项目**：本项目与 SophNet 官方无任何关系，未获授权，仅用于本人授权账号的协议互操作与额度管理。
> 仓库不含任何账号、token 或密钥。

---

## 目录

- [SophNet 上游说明](#sophnet-上游说明)
- [快速开始](#快速开始)
- [Docker 部署](#docker-部署)
- [账号导入](#账号导入)
- [配置](#配置)
- [面板](#面板)
- [面板 API](#面板-api)
- [接入客户端](#接入客户端)
- [错误口径](#错误口径)
- [开发](#开发)

---

## SophNet 上游说明

| 面 | 基址 | 鉴权 | 用途 |
|---|---|---|---|
| 推理 | `https://api.sophnet.com/v1` | `Authorization: Bearer <API Key>` | chat / messages / responses |
| 管理面 | `https://www.sophnet.com/api/open-apis` | API Key | 模型定价（含折扣）；生图 / 视频 / 语音（`/projects/easyllms/*`） |
| 账户侧 | `https://sophnet.com/api/...` | 账号会话 JWT | 登录、组织/项目、建 Key、账单 |

**凭证要点（实测）**：

- **账号会话 token** 只能用于账户侧接口（`sophnet.com/api/...`）；**推理 API 只接受 API Key**（`scak-` 前缀，以 `Bearer` 发送）——会话 token 打 `api.sophnet.com` 会得到 `授权信息不正确`。
- API Key 创建走账户侧 `POST /api/projects/{projectId}/sophcode-apikey`；**首次会返回 SUDO_REQUIRED（HTTP 403 + `status:46001`）**，需要在官方控制台「验证身份」或完成二次验证（`/api/sys/re-auth/*`）后再创建。面板会弹窗引导：可「打开官网获取验证码」（官网发码需阿里云人机验证）回填，或支持登录密码方式；验证通过后自动创建 Key 并绑定。
- **Key 列表接口只返回打码值**（如 `scak****zRfA`），任何接口都拿不到完整明文；完整 Key 只在创建响应里出现一次。因此面板的闭环是：账号详情里「创建新 Key 并绑定」→ 先删除上游项目下所有旧 Key（删/建之间留有延迟避免风控），再创建一把新 Key 并自动写入 `accounts/<uid>.json` 的 `api_key`；或把官方控制台保存的完整 Key「验证并绑定」进来（先调 `/v1/models` 验证通过再落盘）。已绑定 Key 在概览/详情只显示 `scak****xxxx` 打码值。
- 每个账号在 `accounts/<uid>.json` 里存：会话 `token/refreshToken/expires/refreshExpires`、组织/项目上下文 `org_id/project_id`、`userInfo`，以及可选 `api_key`（当前在用）、`api_keys`（历史全部明文）、`password` + `password_set_at`（本地保存的登录密码与最近一次通过面板设置/修改的时间）、`created_at`（入库时间：首次导入/登录落盘时写入，老文件启动时用文件 mtime 补齐，之后不被重新导入覆盖）。
- 没有 API Key 的账号不能推理：`/v1/chat/completions` 会返回 `503 no_api_key` 并给出指引。
- 账号池中 `disabled` 的账号不再被调度；`reason` 记录禁用原因（面板手动禁用 / 验活失败：HTTP 422：… / 登录态连续失效等），启用时一并清空。

---

## 快速开始

```bash
git clone <repo> && cd sophnet2api-panel
cp config.example.json config.json     # 按需改 listen / api_key
go build -o sophnet2api ./cmd/server
./sophnet2api -config ./config.json
```

```bash
curl -s http://127.0.0.1:7867/healthz
curl -s -H 'Authorization: Bearer <api_key>' http://127.0.0.1:7867/v1/models
curl -s -H 'Authorization: Bearer <api_key>' -H 'Content-Type: application/json' \
  -d '{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"你好"}]}' \
  http://127.0.0.1:7867/v1/chat/completions
```

面板：`http://127.0.0.1:7867/panel/`（与 `/v1` 同一把 `api_key`）。

---

## Docker 部署

```bash
cp config.example.json config.json   # 把 listen 改成 ":7867"（容器内 127.0.0.1 只绑回环）
docker compose up -d --build
```

`accounts/`、`data/`、`config.json` 已挂卷，重建容器不丢数据。容器内用 `Q2A_LISTEN=:7867` 也可覆盖 `listen`（不设时 `config.json` 里的 `127.0.0.1:7867` 只绑回环，宿主访问不到）。

---

## 账号导入

1. **设备授权登录（推荐）**：面板「账号与Key → 添加账号 → 设备授权」点「开始设备授权」→ 打开 `https://sophnet.com/authorize.html` → 输入显示的验证码并确认 → 自动完成登录并落盘 `accounts/<uid>.json`；也可 `POST /panel/api/login/device/start` → 在官方端批准 → `POST /panel/api/login/device/poll` 换 token。
2. **token 文件导入**：粘贴账号 JSON（含 `token`/`refreshToken`/`uid`）或放文件到 `accounts/` 目录（启动自动扫描）。

> 短信验证码登录与密码登录已从面板移除：上游发码/登录接口强制阿里云智能人机验证（`/api/sys/code` 还需发码会话 id），服务端无法通过。

一个账号一个文件，**其他脚本可直接读 `accounts/<uid>.json` 取 `token` / `api_key`**。

**账号文件形态（`accounts/<uid>.json`，0600）**：

```json
{
  "uid": "100001",
  "nickname": "用户",
  "phone": "13800000000",
  "token": "eyJhbGciOiJIUzI1NiJ9…",
  "refreshToken": "…",
  "expires": "2026-01-01T00:00:00+08:00",
  "refreshExpires": "2026-01-15T00:00:00+00:00",
  "org_id": "200001",
  "org_uuid": "…",
  "project_id": "300001",
  "project_uuid": "…",
  "userInfo": { "id": 100001, "name": "用户", "phoneNumber": "13800000000" },
  "api_key": "scak-…",
  "created_at": "2026-01-01T00:00:00+08:00",
  "last_refresh": "2026-01-01T00:00:00+08:00"
}
```

---

## 配置

部分键可用 `Q2A_*` 环境变量覆盖（环境变量优先于 `config.json` / 面板保存的值）。可覆盖的键：
`Q2A_LISTEN`、`Q2A_API_KEY`、`Q2A_AUTH_DIR`、`Q2A_STATE_FILE`、`Q2A_DEFAULT_MODEL`、`Q2A_TIMEOUT_SECONDS`、`Q2A_HEADER_TIMEOUT_SECONDS`、`Q2A_IDLE_TIMEOUT_SECONDS`、`Q2A_USER_AGENT`、`Q2A_LLM_BASE`、`Q2A_MANAGE_BASE`、`Q2A_ACCOUNT_BASE`、`Q2A_MAX_IN_FLIGHT`、`Q2A_MAX_ROTATE`、`Q2A_BUSY_ROTATE`、`Q2A_RETRY_DELAY_MS`、`Q2A_RETRY_MAX_DELAY_MS`、`Q2A_BALANCE_REFRESH_MINUTES`、`Q2A_PROMPT_MODE`、`Q2A_PROMPT_FILE`、`Q2A_SOPHTEAM_ENABLED`、`Q2A_SOPHTEAM_ONLY_MODE`、`Q2A_SOPHTEAM_BASE_URL`、`Q2A_SOPHTEAM_ORG_ID`、`Q2A_SOPHTEAM_AGENT_NAME`。

| 键 | 默认 | 说明 |
|---|---|---|
| `listen` | `127.0.0.1:7867` | 监听地址（容器内用 `:7867`） |
| `api_key` | `""` | `/v1/*` 与面板密钥；空 = 不鉴权（面板仅允许回环访问，`/v1/*` 不做来源限制——监听非回环地址时必须设置 `api_key`） |
| `auth_dir` / `state_file` | `./accounts` / `./data/state.json` | 账号目录与池状态；用量台账固定在 `state_file` 同目录的 `usage.json`；账号模型能力缓存在同目录的 `account_models.json`；余额快照在同目录的 `balances.json`；当天签到/提现进度在同目录的 `checkin_state.json` |
| `default_model` | `DeepSeek-Flash` | 请求缺 model（或写 `auto`）时用 |
| `upstream.llm_base` / `manage_base` / `account_base` | 内置常量 | 推理 / 管理面 / 账户侧基址 |
| `upstream.timeout_seconds` / `header_timeout_seconds` / `idle_timeout_seconds` | `120/120/300` | 超时 |
| `cooldown.*` | `soft_rate_max=60s` | 冷却阶梯内置：连续冷却按递增阶梯退避（软冷却 15s→30s→1m→3m→5m→10m→15m→30m→1h→3h→6h→12h；额度不足 402 从 1m 起 1m→3m→5m→10m→15m→30m→1h→3h→6h→12h），成功请求立即清零档位；`soft_rate_max` 限制软冷却单次上限。冷却中账号距冷却开始满「min(冷却/2, 2 分钟)」后会进入**半开探测**：无健康候选时放出来试一次，成功即恢复、失败继续阶梯递增 |
| `pool.*` | `max_in_flight=3` / `breaker_threshold=3`（冷却基数 `10m`）/ `degrade_threshold=5`（冷却基数 `10m`） | 单账号在途上限、连续错误熔断、连续失败降权（熔断/降权冷却同样按阶梯递增，封顶 12h；`breaker_cooldown`/`degrade_cooldown` 为基数下限） |
| `pool.selection_strategy` / `skip_empty_balance` / `balance_ttl` | `lru` / `true` / `30m` | 选号策略：`lru` 最久未使用（均衡轮转，默认）/ `balance_high` 余额最多优先 / `balance_low` 余额最少优先（清尾款）；`skip_empty_balance` 余额保护：已知且未过期的 API 可用余额 ≤ 0 的账号不参与选号（全部为空时回退不过滤）；`balance_ttl` 余额快照有效期（超过视为未知，不参与保护与余额排序） |
| `retry.max_rotate` / `busy_rotate` | `8` / `6` | 换号重试预算：普通错误（400/422/业务）最多尝试账号数（含首次）；上游繁忙/限流/5xx/网关超时/额度/凭证失效额外换号次数 |
| `retry.delay_ms` / `max_delay_ms` | `250` / `2000` | 换号前短退避基数与单次上限（指数增长 + ±50% 抖动） |
| `schedule.balance_refresh_enabled` / `balance_refresh_minutes` | `true` / `5` | 周期刷新组织余额 |
| `schedule.balance_refresh.*` | `concurrency=1`, `gap 1~2s` | 周期刷新余额节奏（后台定时任务）：`concurrency` 个并发、每 worker 每次请求前停顿 `gap` 随机秒，全局间隔≈gap/concurrency；面板「刷新全部余额」为并发 8 快速刷新，不受该节奏限制 |
| `logging.*` | `request_client_info=true` / `request_archive_enabled=true` / 保留 `7` 天 / 上限 `64` MB | 请求来源记录 + JSONL 归档（目录默认同 `state_file` 同级的 `requests/`） |
| `prompt.*` | `mode=passthrough` | 系统提示词改写（`Q2A_PROMPT_MODE` / `Q2A_PROMPT_FILE`） |
| `session_sticky.*` | `enabled=true` / `ttl=30m` / `gc_interval=5m` | 同一会话粘同一账号 |
| `model_routing.*` | `prefer_highspeed=true` / `highspeed_models=[DeepSeek-V4.1-Flash-1214]` / `account_models_ttl_minutes=60` | 请求基础模型时优先使用 `<model>-highspeed` 变体（账号支持时；连续两次失败回落基础模型）；白名单为模型 id（`*` = 所有存在变体的模型，空 = 不启用）；账号模型能力探测间隔。注意变体是独立计费模型（kimi/MiniMax highspeed 为 2 倍价） |
| `sophteam.*` | `enabled=false` / `only_mode=false` / `base_url=https://sophteam.sophnet.com` / `org_id=srv_sophteam` / `timeout_seconds=120` / `poll_interval_ms=1000` / `max_concurrency=2` / `max_attempts=3` / `account_uids=[]` / `dedicated_agent=true` / `agent_name=sophnet2api Bridge` | **Sophteam Team 桥**（默认关闭）：把仅 SophTeam 可用额度包装成标准 API。`enabled` 总开关；`only_mode` 仅 Team 模式（普通模型与生图/音频/视频接口返回 503，`/v1/models` 只列 Team 模型，隔离测试用）；`account_uids` 白名单（灰度/单账号验证）；`dedicated_agent`/`agent_name` 每账号桥专用 Agent（与内置 Agent 隔离）；详见 [SOPHTEAM-BRIDGE.md](SOPHTEAM-BRIDGE.md) |

---

## 面板

面板为单页控制台（`/panel/`），深浅主题、搜索/排序/分页，全部事件委托、无外部依赖。账号详情与添加账号均为居中弹窗。

批量操作（刷新全部余额、批量账号验活、邀请签到/领取/提现/兑换、批量首次设置密码、单账号设随机密码、一键领取任务、实测账号模型）均为异步任务：POST 返回 `task_id`，前端轮询 `/panel/api/batch/progress`，在**当前列表页表格上方**显示进度区（标签、done/total、成功/失败/跳过、耗时、进度条、逐账号结果），完成后保留，可点「收起」；不弹窗。

- **概览**：账号数 / 可用 Key / 总可用余额（API 可用）/ 禁用冷却与在途 / 近 24h 请求与 Token、请求趋势图、最近请求（异步加载，不阻塞首屏）、调度器状态（下次刷新时间与上次刷新时间）、余额预警折叠条（默认一行：数量与欠费数；展开按可用余额升序列出全部预警账号，点账号名打开详情）、账号状态表（搜索 + 状态筛选（全部/余额预警/冷却中/已禁用/可用中/缺 Key）+ 列排序 + 分页（10/20/50/100 条/页）+ 行点击打开账号详情 + 刷新按钮）
- **账号与Key**：账号池列表（搜索 + 状态/会话/余额/用量/运行态/密码多维筛选、排序、分页；列：账号、入库时间（默认 MM-DD HH:mm，7 天内新入库标绿；≤1360px 只显示 MM-DD，可排序）、状态（主行状态标签只放 优先/可用/冷却/禁用，禁用原因 / 最近错误（如「该账号没有可用组织」）/ 冷却倒计时 / 连续错误副徽章放在下方一行小号灰字）、Key 与会话、余额（按等级着色：负值红 / 低于预警阈值黄 / 正常，下方小行灰字标注不可用信控的可用范围，悬停看构成与阈值）、Team 额度（Team 桥可消耗额度：信控剩余 + SophTeam 专用余额，悬停看构成；无则显示「—」）、累计用量、成功 / 失败、最近成功、密码、操作（续期 / 余额 / 优先·取消优 / 禁用·启用 / 管理；≤1360px 隐藏续期/余额，收进「管理」）；累计用量一行式 `799 次 184.8M tok 3.38s 64.9/s`，取最近一次成功样本，悬停看全历史明细；成功 / 失败为只增累计值，失败 0 弱化，在途请求数仅在 >0 时挂在同列；默认按累计用量倒序；密码列显示 已设置/未设置 文字标签 + 小图标：已设置点👁查看/复制密码、未设置点⚙一键设随机密码），点击进入**账号详情弹窗**（Tab 分组：概览 / 自检 / Key 与项目 / 账单流水 / 资料）：
  - 概览：API 可用余额（充值/赠送/信控/欠费构成）/累计用量（含最近一次成功耗时与速率）/会话剩余/入库时间，账号信息（禁用时显示禁用原因）与操作（续期、刷新余额、刷新模型、验活、优先消耗、启停、清冷却、注销、恢复、删除、邀请奖励），并展示最近成功时间、成功/失败累计与在途数、支持模型数（探测时间）
  - **自检**：选择模型与类型（文本 / 视觉 / 推理·思考 / 生图），用账号的 Key 直接打上游验证，返回耗时与回复
  - **批量验活**（账号页头部按钮）：逐账号发一次最小推理请求；401 / API Key 被禁用 / 组织已停用（如 `HTTP 422：当前组织已被停用`）/ 授权信息不正确 等账号级失效自动禁用并写入原因；限流、5xx、模型不支持、余额不足只报失败不禁用
  - **Key 与项目**：创建新 Key 并绑定（先删除上游项目下所有旧 Key，再新建并绑定，删除/创建之间留有延迟；`SUDO_REQUIRED` 时弹窗二次验证，验证后自动删除旧 Key 并创建绑定）、粘贴已有完整 Key 验证并绑定；项目下的 Key 统一列表（含该 Key 的**额度/配额**列：无限制或周期配额已用/限额 + 百分比），网关在用的行高亮并带行内 查看/复制/测试/解绑，其余 Key 可 查看/复制/测试/设为在用/移除记录，以及**从上游删除**（`DELETE /api/projects/apikey/{id}`，网关正在用的 Key 需先切换/解绑才能删，删除会同步清理本地明文记录）；上游只返回打码值，本地保存的明文不丢
  - **账单流水**：本月费用概览与余额流水
  - **资料**：账号密码（保存/查看/复制/清除/修改密码——调上游 `/api/sys/user/me/password` 并保存新密码）、用户中心资料与导出账号 JSON
  - 添加账号（弹窗 Tab，默认「设备授权」）：设备授权 / 账号 JSON 导入
- **模型广场**：模型目录（搜索、上下文区间、输入模态、能力、可用状态筛选/排序/分页；上下文/最大输出/价格，能力含文本/视觉/生图/语音/视频等，不可用模型显示「不可用」标签）。目录来源 = 管理面定价目录 + 公开能力信息 + 推理域 `GET /v1/models` 补缺（新上线模型/变体如 `deepseek-v4.1-flash-1214-highspeed` 优先出现在 `/v1/models`，定价目录可能滞后）：缺失条目价格显示「未定价」、`variant_of` 标出基础模型并继承其上下文/模态/推理能力；「支持账号」列来自「实测账号模型」按钮逐账号探测 `GET /v1/models` 的能力矩阵（也可由系统设置里的周期探测刷新）
- **邀请奖励**：全账号汇总视图（6 张汇总卡：可提现 Token / 累计获得 / 累计奖励金 / 可兑换奖励金 / 今日已签到 / 可领取任务）+ 账号列表（邀请码、今日签到、可提现 Token、可领任务、可兑换奖励金、推荐/充值、累计奖励金，搜索/排序/分页/行内快捷签到·领取·提现·兑换）+ 顶部批量操作（批量签到 / 批量领取任务 / 批量提现 / 批量兑换奖励金，页面内表格上方进度区显示实时进度与逐账号结果，不弹窗）；批量操作并发 8 执行；当天签到/提现/兑换进度记录在 `checkin_state.json`（`state_file` 同目录，跨天清空）：批量签到跳过今日已签到账号、批量提现跳过今日已提现/无新 Token 账号、批量兑换跳过今日已兑换/无新奖励金账号（均直接跳过不打上游），有新 Token 入账（签到成功/领取任务/welfare 查到 Token>0）时自动解除提现跳过、有新奖励金（邀请汇总 currentReward>0）时自动解除兑换跳过；服务端 5 分钟缓存（过期先返回旧数据并后台刷新；`?refresh=1` 强制同步刷新）；前端进页面优先渲染浏览器本地缓存（localStorage）或内存数据，不自动拉取（全账号聚合 200+ 账号较慢），点「刷新数据」强制刷新全量；签到/领取/提现/兑换等操作后自动刷新；点击行或「详情」打开单账号弹窗（签到统计与日历、每日任务、邀请码/SOPHTEAM 邀请链接、邀请记录、充值卡、Token 流水、快捷操作）
- **用量统计**：时间窗切换（24h/3d/7d/30d/全部）、KPI、请求趋势图、模型 Token Top、按账号/按模型明细（搜索/排序/分页）。目前仅按账号/模型聚合，不提供逐请求明细（逐请求见请求记录）
- **请求记录**：服务端筛选（关键词 / 账号 uid 模糊 / 模型模糊 / 结果 / 是否换号重试 / **通道（全部 / 标准 API / Team 桥）** / 时间预设或自定义区间）+ 排序 + 分页（局部刷新，输入不丢焦点），指标卡，单条详情；列表「通道」列用 `API` / `Team` 标签区分标准 SophNet 请求与 Sophteam Team 桥请求，「尝试」列与详情展示换号重试次数及逐次尝试轨迹（账号 / 上游状态 / 错误分类 / 耗时）
- **月度账单**：4 张汇总卡（区间费用 / 预测月末 / 区间 Tokens / 项目数）+ 日期区间筛选 + 全账号账单表（账号/费用/预测/Token/项目数，排序/搜索/分页）；全账号聚合较慢（200+ 账号 × 上游约 4s），所以**进页面立即渲染骨架并优先用浏览器本地缓存（localStorage，按日期区间保存，最多 8 个区间）秒开**，没有缓存才等待接口；要最新数据点右上「刷新」按钮（跳过服务端 10 分钟缓存强制重拉，按钮显示「刷新中…」不阻塞旧数据）；标题旁显示「本地缓存 · 保存于…」/「缓存 HH:mm」/「更新于 HH:mm」；点击行或「详情」打开单账号账单弹窗（每日费用、每日 Tokens 柱状图、近 12 个月趋势、按项目汇总、按日明细）
- **余额看板**：顶部 7 张全局汇总卡（总可用余额/Team 额度合计/充值/赠送/本月费用/欠费/预警）、账号余额表（列：账号 / API 可用余额 / Team 额度 / 充值 / 赠送 / 信控 / 信控剩余 / 欠费 / 提醒；支持搜索与「余额状态」「信控范围」筛选，统计卡跟随筛选结果；未刷新余额沉底、负数标红，点击行打开单账号详情弹窗：额度构成（API 可用余额/充值/赠送/信控额度·锁定·范围/信控剩余/欠费/SophTeam 专用余额/Team 可用额度/保证金）、数据看板 KPI、阈值设置、余额流水）、一键刷新全部余额（并发 8）。进页面立即渲染骨架并优先浏览器本地缓存（localStorage）秒开（不自动请求），点「刷新」才重新拉取余额+数据看板（按钮显示「刷新中…」，保留旧数据不阻塞）；「同步全部账号余额」后刷新余额表不会强制清掉数据看板缓存。**Team 额度口径**：普通 API 不可用信控剩余（`creditLimit − currentDebt`，且 scope 非 ALL 且未锁定）+ `sophteamOnlyBalance`，只能走 Sophteam Team 桥消耗（与后端 `SophteamQuota` 同口径）；账号管理/概览页同样有「Team 额度」列与「Team 额度合计」卡，便于选择走标准 API 还是 Team 桥。**口径**：API 可用余额 = 上游 `currentBalance`（= 充值 + 赠送 + 信控额度 − 欠费）**扣除不可用于 API 的信控额度**；只有 `creditLimitScope=ALL` 且未锁定的信控可用于普通 API Key（**已计入** API 可用余额），`SOPHTEAM` / `SOPHTEAM_CODE` 的信控（新用户额度）仅限 SophTeam Agent/Code，普通 Key 调用会返回 402，**不计入** API 可用余额；列表余额数字下方小行灰字标注不可用信控的可用范围：`仅 SophTeam Agent 可用` / `仅 SophTeam Code 可用`（不计入 API 余额）/ `信控已锁定`（ALL 信控已计入余额，悬停构成可见 `+ 信控 ¥X`）；另有上游 `sophteamOnlyBalance`（2026-12-29 起「邀请赠金转为 SophTeam 专用」重分类转入，仅 SophTeam 渠道可用、上游 `currentBalance` 本就未含它，**不计入** API 余额，也不扣减），余额下方/构成里标注 `另有 SophTeam 专用 ¥X 不计入`，流水里重分类行（changeAmount=0）显示 `转入 SophTeam 专用 ¥X`；API 可用余额 **低于** 阈值时触发预警（默认阈值 1）；带 5 分钟缓存（过期先返回旧数据并后台刷新；`?refresh=1` 强制同步刷新）
- **系统设置**：分组可视化表单（服务器/上游/池与熔断（含选号策略、余额保护）/冷却/换号重试/模型路由/**Sophteam Team 桥**/定时任务/会话粘性/Prompt/日志），开关、数字单位、时长预设、列表字段、密钥显隐与复制、环境变量与「需重启」标记、前端+后端校验、脏状态提示、恢复默认/恢复已保存、高级 JSON 折叠编辑；Sophteam Team 桥分组顶部显示实时状态条（启用/仅 Team 模式/受限账号数/受限额度合计/模型列表）；含专用 Agent 开关与名称
- **运行日志**：频道筛选、关键词搜索、分页、脱敏显示

---

## 面板 API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/panel/api/overview` | 总览（账号含 `in_flight` / `success_count` / `fail_total` / `last_success_at` / `models_count` / `models_at`；`usage` 为全历史累计，`usage_last_*` 为最近一次成功样本，`usage_last_ok` 为台账最后一次成功时间；状态/调度器） |
| POST | `/panel/api/login/device/start` | 设备授权登录：启动（返回验证链接与 code） |
| POST | `/panel/api/login/device/poll` | 设备授权登录：轮询换 token 并落盘账号 |
| POST | `/panel/api/accounts/import` | 导入账号 JSON（原始体或 `{json:"..."}`） |
| GET | `/panel/api/accounts/{uid}/json` | 导出账号 JSON |
| GET | `/panel/api/accounts/{uid}/key?hint=` | 查看本地保存的完整 Key（缺省为网关当前在用；按打码值 hint 指定某把） |
| GET | `/panel/api/accounts/{uid}/me` | 用户中心资料（邮箱/微信/支付宝/实名/密码状态） |
| GET | `/panel/api/accounts/{uid}/balance/details` | 组织余额流水（`?page=&size=` 分页） |
| GET | `/panel/api/accounts/{uid}/billing_month` | 月度费用趋势（近 12 个月） |
| GET | `/panel/api/accounts/{uid}/keys` | 列项目 API Key（含最后使用时间、配额/额度、权限） |
| POST | `/panel/api/accounts/{uid}/key/test?hint=` | 测指定/在用 API Key 连通性 |
| POST | `/panel/api/accounts/{uid}/selftest` | 账号自检（`{kind:text|vision|reasoning|image, model, prompt?}`，直打上游验证） |
| POST | `/panel/api/accounts/{uid}/verify` | 单账号验活（最小推理请求）：账号级失效自动禁用并写原因；`?disable=0` 关闭自动禁用 |
| POST | `/panel/api/accounts/verify-all` | 批量账号验活（异步任务，`kind=verify`，并发 4，进度查 `/panel/api/batch/progress`）；无 API Key 的账号直接跳过；沿用同一判定口径 |
| POST | `/panel/api/accounts/{uid}/key/with-reauth` | 二次验证 + 重建 Key 一步完成（验证后同样先删除旧 Key 再创建，`{method, channel, code, password}`） |
| GET | `/panel/api/accounts/{uid}/invite` | 邀请与奖励（邀请码/统计/记录/充值卡） |
| GET | `/panel/api/accounts/{uid}/checkin` | 签到福利（签到状态/日历/任务/Token 汇总） |
| POST | `/panel/api/accounts/{uid}/checkin/do` | 今日签到 |
| POST | `/panel/api/accounts/{uid}/checkin/task/claim?taskKey=` | 领取每日任务奖励 |
| POST | `/panel/api/accounts/{uid}/checkin/withdraw` | Token 提现到余额 |
| GET | `/panel/api/accounts/{uid}/checkin/transactions?page=&size=` | Token 流水 |
| POST | `/panel/api/accounts/{uid}/reward/exchange` | 奖励金兑换（`{amount, type:balance|prepaid-card}`） |
| GET | `/panel/api/invite` | 全账号邀请 + 签到汇总（每账号行的邀请统计/签到状态/可提现 Token/可领取任务/可兑换奖励金 + 顶层合计）；带 5 分钟缓存（过期先返回旧数据并后台刷新，`?refresh=1` 强制同步刷新） |
| POST | `/panel/api/checkin/do-all` | 批量签到（今日已签到账号直接跳过不打上游；异步：返回 `{ok,task_id,total,kind}`） |
| POST | `/panel/api/checkin/task/claim-all` | 批量领取可领取的每日任务奖励（异步：返回 `{ok,task_id,total,kind}`） |
| POST | `/panel/api/checkin/withdraw-all` | 批量 Token 提现到余额（今日已提现/无新 Token 账号直接跳过不打上游；异步同上） |
| POST | `/panel/api/reward/exchange-all` | 批量奖励金兑换（`{type:balance|prepaid-card}`；今日已兑换/无新奖励金账号直接跳过不打上游；异步同上） |
| GET | `/panel/api/batch/progress?id=` | 批量任务进度（`done/total/ok/failed/skipped/elapsed_ms/finished/results`）；同 kind 并发返回 `{busy:true}` |
| POST | `/panel/api/accounts/{uid}/deactivate` | 注销账号（需 `{confirm:true}`） |
| POST | `/panel/api/accounts/{uid}/restore` | 恢复已注销账号 |
| GET | `/panel/api/accounts/{uid}/billing` | 月度账单（`?begin=&end=`；同时返回 `projects` 项目维度日序列） |
| GET | `/panel/api/billing` | 全账号区间账单汇总（`?begin=&end=`；每账号 cost/estimate/tokens/projects + 顶层合计；不含日序列，日序列在单账号 `/accounts/{uid}/billing`；账号间并发 16、带 10 分钟内存缓存（过期先返回旧数据并后台刷新），`?refresh=1` 强制同步刷新；响应附带 `cached` / `cached_at`） |
| POST | `/panel/api/accounts/{uid}/refresh` | 续期（refreshToken） |
| POST | `/panel/api/accounts/{uid}/disable` | 禁用账号（写原因「面板手动禁用」，网关不再调度） |
| POST | `/panel/api/accounts/{uid}/enable` | 启用账号（清禁用/原因/冷却） |
| POST | `/panel/api/accounts/{uid}/remove` | 删除账号（同时删除 `accounts/<uid>.json`） |
| POST | `/panel/api/accounts/{uid}/clear-cooldown` | 清除冷却 |
| POST | `/panel/api/accounts/{uid}/priority` | 设置/取消「优先消耗」（`{on:true|false}`）。优先级账号可用时只在它们之间轮转（会话粘性也不拉回普通号），直至全部冷却/禁用/满在途后回落普通账号；变更会清空会话粘性 |
| GET/POST | `/panel/api/accounts/{uid}/balance` | 刷新余额 |
| POST | `/panel/api/accounts/{uid}/key` | 重建账户 API Key：先删除上游项目下全部旧 Key（留延迟防风控），再新建一把并绑定；SUDO_REQUIRED 时返回 202 + `sudu_required` |
| PUT | `/panel/api/accounts/{uid}/key` | 粘贴绑定已有完整 Key（`{api_key}`，先验证再落盘） |
| DELETE | `/panel/api/accounts/{uid}/key` | 解除网关绑定（不删上游 Key） |
| POST | `/panel/api/accounts/{uid}/key/use?hint=` | 切换网关使用的本地保存 Key（按打码值 hint） |
| DELETE | `/panel/api/accounts/{uid}/key/record?hint=` | 移除本地保存的 Key 记录（不删上游 Key） |
| DELETE | `/panel/api/accounts/{uid}/keys/{id}` | 从上游删除项目 API Key（`DELETE /api/projects/apikey/{id}`）并清理本地记录；网关在用 Key 拒绝删除；上游要求二次验证时返回 202 + `sudu_required` |
| POST | `/panel/api/accounts/{uid}/keys/{id}/with-reauth` | 二次验证后一步删除 API Key（`{method,channel,code,password}`） |
| GET/PUT/DELETE | `/panel/api/accounts/{uid}/password` | 读取 / 保存 / 清除本地保存的账号登录密码（仅本地记录，不调上游） |
| POST | `/panel/api/accounts/{uid}/password/change` | 调上游改密码 / 首次设置登录密码（`POST /api/sys/user/me/password`；`{old_password?, new_password}`，新密码 8–20 位字母+数字；成功后写入账号文件 `password` + `password_set_at`） |
| POST | `/panel/api/password/first-set-all` | 批量首次设置密码（异步）：为本地无密码且上游 `hasPassword=false` 的账号自动生成随机密码、调上游首次设置并保存；`{uids?:[]}` 可限定账号；进度查 `/panel/api/batch/progress?id=` |
| GET | `/panel/api/accounts/{uid}/reauth/options` | 二次验证方式 |
| POST | `/panel/api/accounts/{uid}/threshold` | 设置余额提醒阈值 |
| POST | `/panel/api/balance` | 刷新全池余额（异步任务，返回 `{ok,task_id,total,kind}`；进度查 `/panel/api/batch/progress?id=`） |
| GET | `/panel/api/balance` | 余额快照 |
| GET | `/panel/api/dashboard` | 账户侧数据看板（各账号 `billing_board`，带 5 分钟缓存：过期先返回旧数据并后台刷新，`?refresh=1` 强制同步刷新；全账号聚合并发 16） |
| GET | `/panel/api/models` | 模型目录（自动刷新；带 `variant_of` / `price_known` / `account_support`；Team 桥启用时追加 `sophteam/*` 模型） |
| GET | `/panel/api/sophteam` | Sophteam Team 桥状态（enabled / only_mode / 受限账号数 / 低余额账号数 / 受限额度合计 / 13 个模型 / 白名单 / 并发 / 专用 Agent 配置） |
| POST | `/panel/api/models/probe` | 逐账号探测可用模型（`GET /v1/models`，异步批量任务，并发 8，无 API Key 的账号直接跳过，进度查 `/panel/api/batch/progress`；更新能力矩阵并把并集并入目录） |
| POST | `/panel/api/accounts/{uid}/models/refresh` | 单账号刷新可用模型能力缓存 |
| GET | `/panel/api/usage` | 本地用量台账（显示 ≈费用） |
| GET | `/panel/api/request_logs` | 请求记录（`q/outcome/account/model/client_ip/user_agent/retried/channel/from/to` 筛选，`sort/order/page/limit` 排序分页；`retried=yes|no` 按是否发生换号重试筛选；`channel=sophnet|sophteam` 按通道筛选；归档读取带 3 秒短期缓存，翻页/筛选/切回秒开） |
| GET | `/panel/api/logs` | 运行日志 |
| GET/POST | `/panel/api/config` | 配置读写（热生效） |

---

## 接入客户端

```bash
# Claude Code
export ANTHROPIC_BASE_URL=http://127.0.0.1:7867
export ANTHROPIC_AUTH_TOKEN=<api_key>

# Codex（responses）
base_url = "http://127.0.0.1:7867/v1"

# 任意 OpenAI SDK
base_url = "http://127.0.0.1:7867/v1"
```

### 生图（OpenAI 兼容）

`POST /v1/images/generations`（文生图）与 `POST /v1/images/edits`（图生图，multipart `image`+`prompt`）。
入站 `{model, prompt, size, response_format, n}`、出站 `{created, model, data:[{url|b64_json}]}`。
`model` 支持（直连 SophNet easyllms 端点，上游返回临时 URL，`b64_json` 由网关下载转码）：

| 模型 | 端点 | 说明 |
|---|---|---|
| `cn:Doubao-Seedream-5.5`（缺省） | 同步 `imagegenerator` | 文生图；`size` 支持 `1K/2K/4K` 或 `WxH` |
| `cn:Qwen-Image` | 异步任务 `imagegenerator/task` + 轮询 | 文生图；上游只接受 `1328*1328`（网关自动归一） |
| `cn:Qwen-Image-Edit-2509` | 异步任务；`input.images` 传参考图 | 图生图；`/v1/images/edits` 缺省走它；不传 `parameters` |

未部署的模型（`Z-Image-Turbo`、`Qwen-Image-3.0-Pro`）**保留在 `/v1/models` 与面板模型目录里**，但标 `available: false` / `status: "unavailable"` / `status_note`（面板模型广场显示「不可用」红色标签，并可按状态筛选），调用会回 400 `model_not_found`。上游恢复后无需改代码，状态随模型目录刷新自动变回可用。

### 视频（OpenAI 风格异步任务）

```
POST /v1/videos               提交任务 {model, prompt, image?, size?, seconds?, watermark?}
GET  /v1/videos/{id}          查询状态（queued / in_progress / completed / failed）
GET  /v1/videos/{id}/content  302 跳到视频文件（completed 后可用）
```

- `model`：`cn:Wan2.2-T2V-Plus`（文生视频）、`cn:Wan2.2-I2V-Plus`（图生视频，`image` 传首帧 URL）；缺省 T2V
- 也可以传上游原始 `content` 数组（`[{type:"text",text}, {type:"image_url",image_url:{url}}]`）
- `size`：如 `480*832`（竖屏）/ `1280*720`（横屏）；`seconds`/`duration` 缺省 5
- 返回 `{id, object:"video", model, status, created_at, url?, video_url?, content_url?, seconds?, size?, resolution?, usage?}`；`completed` 时带临时视频 URL（约 24h 有效）
- `MiniMax-H3` 上游未部署：在目录里保留但标 `available:false`，调用回 400 `model_not_found` 并列出可用模型

### 音频（OpenAI 兼容）

**语音合成 TTS**：`POST /v1/audio/speech`，`{model, input, voice, response_format, speed}` →
直接返回音频字节（`audio/mpeg` / `audio/wav`）。

- 上游走 `easyllms/voice/synthesize-audio`（模型 `cosyvoice-v2`）；`response_format` 支持 `mp3`（缺省）/ `wav` / `pcm`
- **音色只有 `longjiqi` 可用**：其它 cosyvoice 音色名上游会 200 但返回 0 字节，网关回 400 `upstream_rejected` 并提示可用音色
- `speed` → 上游 `speechRate`（0.25–4.0）

**语音转写 ASR**：`POST /v1/audio/transcriptions`（multipart：`file` + `model` + 可选 `language`/`prompt`/`response_format`）→ `{text}`（`response_format=text` 返回纯文本）。

- 出站走多模态对话模型（`cn:doubao-seed-2-0-mini-260428` 缺省 / `cn:qwen3-omni-flash`），`input_audio` 块带 **raw base64**（不能带 `data:` 前缀）
- 上游独立的 `/easyllms/speechtotext/non-stream` 当前 500、WebSocket 流式 1008，不可用，未接入
- 支持音频格式：mp3 / wav / m4a / webm / ogg / flac / aac / pcm（按上传文件名扩展名推断）

---

## Sophteam Team 桥（仅 SophTeam 可用额度 → 标准 API）

Sophteam 的 `SOPHTEAM` / `SOPHTEAM_CODE` 信控额度和 `sophteamOnlyBalance`（邀请赠金重分类）普通 SophNet API 都不能用（402），只能通过 Sophteam 的 digital-employee Agent 消耗。Team 桥把它们包装成标准接口：

- 模型（13 个，与 Sophteam 控制台对齐）：`sophteam/peak`、`sophteam/tier-peak`、`sophteam/tier-professional`、`sophteam/tier-efficient`、`sophteam/glm-5.3`、`sophteam/qwen3.8-max`、`sophteam/deepseek-v4-pro`、`sophteam/qwen4-max-preview`、`sophteam/qwen3.8-flash`、`sophteam/kimi-k3.1-pro`、`sophteam/glm-5.3-flash`、`sophteam/deepseek-v4.1-flash-1017`（默认）、`sophteam/minimax-m3.1-flash`；支持别名（`sophteam/deepseek`/`glm`/`kimi`/`qwen`…）；必须带 `sophteam` 前缀
- 思考强度：OpenAI `reasoning_effort` / Anthropic `thinking.budget_tokens` / Responses `reasoning.effort` → 映射到 Agent 的 `dm-reasoning`（default/low/medium/high/max，按模型支持的档位就近收敛）；思考文本透出为 `reasoning_content` / Anthropic `thinking` 块
- 上下文：模型窗口 1,000,000（`/v1/models` 按此上报，max_output 48k）；**真实上限是 Agent 每轮只看最近约 9 条消息**（8 历史 + 1 触发，超过直接丢弃、无摘要）：单条 8000 字符上限 + 分片 → 有效约 6.4 万字符。系统提示写入**群规则**（每轮必然可见、可压制 Agent 内置人设），工具协议放在**最后一片**（落在可见窗口内）
- 协议：`/v1/chat/completions`（JSON + SSE 流式 + tools/tool_choice/parallel）、`/v1/messages`（Anthropic，含 thinking/tools）、`/v1/responses`（Codex，含 reasoning.effort）；`/v1/models` 列出这些模型
- 开关：`sophteam.enabled`（默认 `false`，面板「系统设置 → Sophteam Team 桥」可热改）；`sophteam.only_mode` 只接受 Team 模型（普通模型/生图/音频/视频返回 503，`/v1/models` 只列 Team 模型），用于隔离测试
- 灰度：`sophteam.account_uids` 指定账号白名单（先单账号验证再放开）
- 专用 Agent：`sophteam.dedicated_agent`（默认 `true`）为每个账号建桥专用 Agent（`agent_name` 默认 `sophnet2api Bridge`），只改它的模型/思考强度，不动账号内置 Agent
- 选号：只用有受限额度的账号（`SOPHTEAM`/`SOPHTEAM_CODE` 信控剩余 + `sophteamOnlyBalance`，余额快照 `balances.json` 的 `restricted` 字段），普通 API 可用余额 ≤ 0 的账号优先（确保扣的是受限额度）；账号全忙时在并发信号量内短暂等待释放（等待上限按 `max_concurrency` 放大，默认约 144s；仍无空号才返回 `sophteam_account_busy`）
- 可观测：请求记录 `channel=sophteam`（面板「通道」列 `Team` 标签 / 通道筛选），用量台账按 `sophteam/*` 模型单独分桶，运行日志行追加 `via=team`
- 实现：每账号**复用**一个长期群聊（首次约 15s 进群初始化，之后约 10s/轮）→ 写群规则（系统提示）→ 分片发消息（工具协议在最后一片，最后一片 @Agent）→ 轮询 run 终态 → 取回复/思考 → 清理群消息；工具调用用 prompt 协议让 Agent 输出标准 `tool_calls` JSON，再解析回 OpenAI 格式；账号额度耗尽（`model_budget_exhausted`）返回 503 `sophteam_quota_exhausted`
- 完整设计与限制见 [SOPHTEAM-BRIDGE.md](SOPHTEAM-BRIDGE.md)

> 注意：这是对 Sophteam 客户端内部接口的封装（非官方公开 API），建议只自用、小流量；Agent 是完整 Agent（带系统提示/记忆/工具），延迟约 10 秒（首次进群约 15 秒、长 prompt 更久），不支持 token 级真实流式；上下文硬上限约 6.4 万字符（最近 9 条消息窗口）。

---

## 错误口径

本地换号重试（`retry` 配置段，面板「系统设置 → 换号重试」可热改）：

- 除客户端主动取消/断开（499/canceled）外，**所有上游错误都换号重试**，不再遇到错误立即原样返回：
  `400 / 413 / 422 / 404 / 408 / 业务错误` 用基础预算（`retry.max_rotate`，默认 8 次尝试），
  上游繁忙类（429 / 5xx / 网关超时 / 额度 / 凭证失效）用宽预算（`max_rotate + busy_rotate`，默认 8+6 次尝试）
- 每次换号前做短退避：`retry.delay_ms`（默认 250ms）指数增长 + ±50% 随机抖动，封顶 `retry.max_delay_ms`（默认 2s）
- 预算耗尽后把**最后一次上游错误**如实回给调用方（保留状态码与原文），不再一律伪装成 503
- 账号处置：401 / 管理面 `20012` → 凭证失效隔离（连续达阈值禁用）；**422 `API Key 已被禁用` / `当前组织已被停用` 等账号级失效 → 立即禁用该账号（原因「上游 422：API Key/组织已被停用」）并按宽预算换号**；402 / 额度不足 → 计划冷却（阶梯递增 1m→3m→5m→10m→15m→30m→1h→3h→6h→12h，成功清零）；
  429 → 软冷却（阶梯递增 15s→30s→1m→3m→5m→10m→15m→30m→1h→3h→6h→12h，成功清零）；5xx / 网关超时 → 不罚号；其余 4xx / 业务错误 → 不罚号；冷却中账号满探测窗口后无健康账号时自动**半开探测**（成功即恢复，失败继续退避）
- 流内 `{"error":…}` 不算成功
- **模型不支持**（`model X is not supported` / `MODEL_NOT_SUPPORT` / `no deployment node exists` / `10011 ENTITY_NOT_FOUND`）：模型级/账号授权问题，不罚号，按宽预算换号；同时记入该账号的模型能力负反馈（下次选号跳过）。开启 `model_routing.prefer_highspeed` 时，若 highspeed 变体连续两次 not supported 则回落基础模型
- **按模型能力选号**：每账号的可用模型清单来自 `GET /v1/models`（API Key 鉴权，周期探测 + 面板「实测账号模型」），能力未知的账号排在已知支持之后、用基础模型兜底；已知不支持所请求模型的账号直接跳过（全部跳过则回退为不看模型，交给上游裁决）
- **选号顺序（完整）**：会话粘性命中 → 候选过滤（未试过/healthy/在途未满/余额保护）→ 模型能力分层 → 优先消耗 → 有 API Key → **选号策略**（在途最少为第一键；`lru` 比最久未用、`balance_high` 比可用余额最多、`balance_low` 比可用余额最少（>0），余额未知排最后）→ 随机平局。余额快照来自周期/手动刷新余额（`balances.json` 持久化，TTL 内有效）。会话粘性仍优先于策略；粘住的账号余额已知 ≤0 时会解绑重选
- 请求记录/运行日志里可看到尝试次数与逐次尝试轨迹（`attempts` / `trail`），并可按 `retried=yes|no` 筛选
- 优先消耗：账号级灾难（额度不足 → 硬冷却 / 凭证失效）后，只要池里还有可用的未试账号就继续轮转，不受固定预算截断
- **验活口径**（`POST /panel/api/accounts/{uid}/verify`、`verify-all`）：直连上游发最小 `chat/completions`，不经网关换号路径、不计入用量；401 / `APIKEY_DISABLED` / `APIKEY_ERROR` / `API Key 已被禁用` / `当前组织已被停用` / `授权信息不正确` / `status:20012` / `status:20014` 等 → 自动禁用并写 `验活失败：HTTP <code>：<原因>`；402 / 余额不足、429、5xx、模型不支持、网络错误 → 只报失败不禁用

---

## 开发

```bash
go build ./...
go test ./...
```

发版（打时间标签，见 `AGENTS.md`）：

```bash
VERSION=$(TZ=Asia/Shanghai date +%Y.%-m.%-d.%-H%M); git tag "v$VERSION" && git push origin "v$VERSION"
```

（Windows / git-bash 无 tzdata 时见 `AGENTS.md` 的显式 +8 小时写法。）

部署到远端宿主机（rsync 只同步 git 跟踪文件 + 远端 `docker compose up -d --build`，不动远端本机覆盖文件）：

```bash
scripts/deploy-remote.sh            # 默认 ssh 别名 wb（~/.ssh/config 里免密配置）
scripts/deploy-remote.sh --dry-run  # 只看差异不写
```

## License

MIT，见 `LICENSE`。
