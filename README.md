# SophNet2API Panel

把 [SophNet](https://www.sophnet.com) 的账号会话与 API Key 池，包成本地 **OpenAI / Anthropic 兼容反代网关**，附 Web 管理面板。

- **三协议入站**：`/v1/chat/completions`（OpenAI）、`/v1/messages`（Anthropic）、`/v1/responses`（Codex），另有 `/v1/messages/count_tokens` 与 `/v1/images/*`
- **账号生命周期**：短信验证码登录 / 密码登录 / 设备授权 / token 文件导入 / 续期 / 注销恢复
- **API Key 池**：多账号 Key 负载均衡、失效隔离、额度告警
- **额度可观测**：组织余额（充值/赠送/信控/欠费/阈值）、数据看板、模型目录与定价、用量台账、请求记录、月度账单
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
| 推理 | `https://api.sophnet.com/v1` | `Authorization: Bearer <API Key>` | chat / messages / responses / images |
| 管理面 | `https://www.sophnet.com/api/open-apis` | API Key | 余额、定价、用量、账单 |
| 账户侧 | `https://sophnet.com/api/...` | 账号会话 JWT | 登录、组织/项目、建 Key、账单 |

**凭证要点（实测）**：

- **账号会话 token** 只能用于账户侧接口（`sophnet.com/api/...`）；**推理 API 只接受 API Key**（`scak-` 前缀，以 `Bearer` 发送）——会话 token 打 `api.sophnet.com` 会得到 `授权信息不正确`。
- API Key 创建走账户侧 `POST /api/projects/{projectId}/sophcode-apikey`；**首次会返回 SUDO_REQUIRED（HTTP 403 + `status:46001`）**，需要在官方控制台「验证身份」或完成二次验证（`/api/sys/re-auth/*`）后再创建。面板会如实提示。
- 每个账号在 `accounts/<uid>.json` 里存：会话 `token/refreshToken/expires/refreshExpires`、组织/项目上下文 `org_id/project_id`、`userInfo`，以及可选 `api_key`。
- 没有 API Key 的账号不能推理：`/v1/chat/completions` 会返回 `503 no_api_key` 并给出指引。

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

`accounts/`、`data/`、`config.json` 已挂卷，重建容器不丢数据。容器以 `Q2A_LISTEN=:7867` 也可覆盖 `listen`。

---

## 账号导入

1. **短信验证码登录（主推）**：SophNet 发码需阿里云人机验证，请先在**官方网页 / Sophteam 客户端**用手机号获取验证码，再到面板「账号 → 短信验证码登录」填手机号 + 验证码；面板调 `/api/sys/login/code` 完成登录并落盘 `accounts/<uid>.json`。
2. **密码登录**：面板填手机号/邮箱 + 密码，调 `/api/sys/login/password`。
3. **token 文件导入**：粘贴账号 JSON（含 `token`/`refreshToken`/`uid`）或放文件到 `accounts/` 目录（启动自动扫描）。
4. **设备授权**：`POST /panel/api/login/device/start` → 在已登录的官方端批准 → `POST /panel/api/login/device/poll` 换 token。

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

`config.json` 每个键都能用 `Q2A_<大写>` 环境变量覆盖（环境变量优先）。

| 键 | 默认 | 说明 |
|---|---|---|
| `listen` | `127.0.0.1:7867` | 监听地址（容器内用 `:7867`） |
| `api_key` | `""` | `/v1/*` 与面板密钥；空 = 不鉴权（仅本机） |
| `auth_dir` / `state_file` | `./accounts` / `./data/state.json` | 账号目录与池状态 |
| `default_model` | `DeepSeek-Flash` | 请求缺 model（或写 `auto`）时用 |
| `upstream.llm_base` / `manage_base` / `account_base` | 内置常量 | 推理 / 管理面 / 账户侧基址 |
| `upstream.timeout_seconds` / `header_timeout_seconds` / `idle_timeout_seconds` | `120/120/300` | 超时 |
| `cooldown.*` | `12h/10s/60s` | 额度冷却、限流软冷却与退避封顶 |
| `pool.*` | 见示例 | 在途上限、熔断/降权阈值 |
| `schedule.balance_refresh_enabled` / `balance_refresh_minutes` | `true` / `5` | 周期刷新组织余额 |
| `schedule.usage_pull_enabled` / `usage_pull_minutes` | `true` / `10` | 周期拉取用量账单 |
| `schedule.balance_refresh.*` | `concurrency=1`, `gap 1~2s` | 余额刷新节奏（周期与面板刷新共用） |
| `logging.*` | 见示例 | 请求来源记录 + JSONL 归档 |
| `session_sticky.*` | 见示例 | 同一会话粘同一账号 |

---

## 面板

- **概览**：账号数 / 禁用 / 冷却 / 在途 / 健康状态
- **账号**：短信验证码登录 / 密码登录 / 账号 JSON 导入 / 刷新余额 / 续期 / 启停 / 注销恢复 / 删除
- **API Key**：创建/复用 `scak-` 账户 Key（`SUDO_REQUIRED` 时提示走二次验证）、Key 列表、连通性测试
- **余额**：组织余额（充值 / 赠送 / 信控 / 欠费 / 阈值）、数据看板（本月/今日/预测费用、活跃 Key）
- **模型广场**：模型目录（ID / 名称 / 上下文 / 价格）
- **用量**：本地台账（请求 / 错误 / tokens / ≈费用，按模型）
- **请求记录**：逐请求明细（时间/模型/账号/状态/ttfb/耗时/tokens/结果）
- **服务**：项目已启用服务列表
- **账单**：月度账单（日费用/Token 趋势）
- **设置**：`config.json` 热编辑
- **日志**：运行日志（脱敏）

---

## 面板 API

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/panel/api/overview` | 总览（账号/状态/调度） |
| POST | `/panel/api/login/code` | 短信验证码登录（`{phoneNumber,code}`） |
| POST | `/panel/api/login/password` | 密码登录 |
| POST | `/panel/api/login/device/start` / `poll` | 设备授权登录 |
| POST | `/panel/api/accounts/import` | 导入账号 JSON（原始体或 `{json:"..."}`） |
| GET | `/panel/api/accounts/{uid}/json` | 导出账号 JSON |
| GET | `/panel/api/accounts/{uid}/keys` | 列项目 API Key（含最后使用时间） |
| POST | `/panel/api/accounts/{uid}/key/test` | 用 API Key 测连通性 |
| POST | `/panel/api/accounts/{uid}/deactivate` / `restore` | 注销（需 `{confirm:true}`）/ 恢复账号 |
| GET | `/panel/api/accounts/{uid}/billing` | 月度账单（`?begin=&end=`） |
| GET | `/panel/api/services` | 项目已启用服务列表 |
| POST | `/panel/api/accounts/{uid}/refresh` | 续期（refreshToken） |
| POST | `/panel/api/accounts/{uid}/disable` / `enable` / `remove` / `clear-cooldown` | 账号操作 |
| GET/POST | `/panel/api/accounts/{uid}/balance` | 刷新余额 |
| POST | `/panel/api/accounts/{uid}/key` | 创建/复用账户 API Key（SUDO_REQUIRED 时返回 202 + `sudu_required`） |
| GET | `/panel/api/accounts/{uid}/reauth/options` | 二次验证方式 |
| POST | `/panel/api/accounts/{uid}/reauth/verify` | 提交二次验证（OTP/密码） |
| POST | `/panel/api/accounts/{uid}/threshold` | 设置余额提醒阈值 |
| POST | `/panel/api/balance` | 刷新全池余额 |
| GET | `/panel/api/balance` | 余额快照 |
| GET | `/panel/api/dashboard` | 账户侧数据看板 |
| GET | `/panel/api/models` | 模型目录（自动刷新） |
| GET | `/panel/api/usage` | 本地用量台账（显示 ≈费用） |
| GET | `/panel/api/billing` | open-apis 账单快照（需 API Key；`?refresh=1` 触发拉取） |
| GET | `/panel/api/request_logs` | 请求记录（筛选） |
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

---

## 错误口径

- 401 / 管理面 `20012` → 凭证失效，隔离并换 Key 重试（连续达阈值禁用）
- 429 → 软冷却退避
- 5xx → 熔断换 Key
- 其余 4xx → 原样回上游状态码与原文
- 流内 `{"error":…}` 不算成功

---

## 开发

```bash
go build ./...
go test ./...
```

发版（打时间标签，见 `AGENTS.md`）：

```bash
git tag v2026.1.1.930 && git push origin v2026.1.1.930
```

## 致谢

目录结构、协议翻译层与面板形态沿用 [jornlin/xiaohuanxiong2api-panel](https://github.com/jornlin/xiaohuanxiong2api-panel)（其自身派生自 workbuddy2api-panel）。

## License

MIT，见 `LICENSE`。
