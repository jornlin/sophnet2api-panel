// config.go SophNet 版配置：JSON 配置 + Q2A_* 环境变量覆盖。
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/prompt"
	"github.com/jornlin/sophnet2api-panel/internal/safefile"
)

// Config 顶层配置。
type Config struct {
	Listen       string `json:"listen"`        // "127.0.0.1:7867"
	APIKey       string `json:"api_key"`       // 空 = 不鉴权（面板仅允许回环；/v1 请勿在非回环地址下留空）
	AuthDir      string `json:"auth_dir"`      // "./accounts"
	StateFile    string `json:"state_file"`    // "./data/state.json"
	DefaultModel string `json:"default_model"` // 默认模型（目录里的实际模型名）

	// Cooldown 冷却策略：额度不足（402）/ 软限流（429）按递增阶梯退避（见 pool.cooldownLadder），
	// 这里只保留软冷却单次封顶；plan_credit / soft_rate 仅为兼容旧配置保留字段，不再参与计算。
	Cooldown struct {
		PlanCredit  string `json:"plan_credit,omitempty"` // 兼容旧配置，已废弃（阶梯自动递增）
		SoftRate    string `json:"soft_rate,omitempty"`   // 兼容旧配置，已废弃（阶梯自动递增）
		SoftRateMax string `json:"soft_rate_max"`         // 软冷却单次封顶
	} `json:"cooldown"`

	Schedule struct {
		// BalanceRefreshEnabled/Minutes 周期刷新组织余额（面板展示与阈值告警）。
		BalanceRefreshEnabled bool `json:"balance_refresh_enabled"`
		BalanceRefreshMinutes int  `json:"balance_refresh_minutes"`
		BalanceRefresh        struct {
			Concurrency   int     `json:"concurrency"`
			GapMinSeconds float64 `json:"gap_min_seconds"`
			GapMaxSeconds float64 `json:"gap_max_seconds"`
		} `json:"balance_refresh"`
	} `json:"schedule"`

	Upstream struct {
		TimeoutSeconds       int    `json:"timeout_seconds"`
		HeaderTimeoutSeconds int    `json:"header_timeout_seconds"`
		IdleTimeoutSeconds   int    `json:"idle_timeout_seconds"`
		UserAgent            string `json:"user_agent"`
		// LLMBase 推理网关（默认 https://api.sophnet.com）
		LLMBase string `json:"llm_base"`
		// ManageBase 管理面（open-apis：余额/定价/用量/账单）
		ManageBase string `json:"manage_base"`
		// AccountBase 账户侧（登录/组织/项目/建Key/账单）
		AccountBase string `json:"account_base"`
	} `json:"upstream"`

	Pool struct {
		MaxInFlight      int `json:"max_in_flight"`
		BreakerThreshold int `json:"breaker_threshold"`
		// BreakerCooldownMax 兼容旧配置，已废弃（熔断按冷却阶梯递增，封顶 12h）。
		BreakerCooldownMax string `json:"breaker_cooldown_max,omitempty"`
		BreakerCooldown    string `json:"breaker_cooldown"`
		DegradeThreshold   int    `json:"degrade_threshold"`
		DegradeCooldown    string `json:"degrade_cooldown"`
		// SelectionStrategy 选号策略：lru（最久未使用，默认）/ balance_high（余额最多优先）/
		// balance_low（余额最少优先，清尾款）。
		SelectionStrategy string `json:"selection_strategy"`
		// SkipEmptyBalance 余额保护：跳过已知（未过期）API 可用余额 <= 0 的账号。
		SkipEmptyBalance bool `json:"skip_empty_balance"`
		// BalanceTTL 余额快照有效期（超过视为未知，不参与保护与余额排序）。
		BalanceTTL string `json:"balance_ttl"`
	} `json:"pool"`

	// Retry 上游失败后的本地换号重试策略：
	//   - MaxRotate 普通错误（400/422/业务错误）最多尝试账号次数（含首次，默认 8）；
	//   - BusyRotate 上游繁忙/限流/5xx/额度/凭证失效时额外允许的换号次数；
	//   - DelayMs 换号前退避基数（毫秒，指数增长 + ±50% 抖动），MaxDelayMs 单次上限。
	Retry struct {
		MaxRotate  int `json:"max_rotate"`
		BusyRotate int `json:"busy_rotate"`
		DelayMs    int `json:"delay_ms"`
		MaxDelayMs int `json:"max_delay_ms"`
	} `json:"retry"`

	// ModelRouting 模型路由：
	//   - PreferHighspeed 请求基础模型时，若账号支持 `<base>-highspeed` 变体则优先用变体（失败回落基础模型）；
	//   - HighspeedModels 启用变体优先的模型白名单（基础模型 id，大小写不敏感；"*" = 全部有变体的模型；
	//     空 = 不启用）；
	//   - AccountModelsTTLMinutes 账号模型能力（GET /v1/models）的周期探测间隔（分钟，默认 60）。
	ModelRouting struct {
		PreferHighspeed         bool     `json:"prefer_highspeed"`
		HighspeedModels         []string `json:"highspeed_models"`
		AccountModelsTTLMinutes int      `json:"account_models_ttl_minutes"`
	} `json:"model_routing"`

	SessionSticky struct {
		Enabled    bool   `json:"enabled"`
		TTL        string `json:"ttl"`
		GCInterval string `json:"gc_interval"`
	} `json:"session_sticky"`

	Prompt struct {
		Mode string `json:"mode"`
		File string `json:"file"`
	} `json:"prompt"`

	// Sophteam 是「Sophteam Team 桥」配置：把仅 SophTeam 可用额度（SOPHTEAM/SOPHTEAM_CODE
	// 信控剩余 + sophteamOnlyBalance）通过 Sophteam Agent 接口包装成标准 API。
	// 默认关闭（enabled=false）：只影响 sophteam/* 模型请求，普通模型路径完全不变。
	Sophteam struct {
		Enabled        bool     `json:"enabled"`
		OnlyMode       bool     `json:"only_mode"` // 仅 Team 模式：只接受 sophteam/* 模型（隔离测试用）
		BaseURL        string   `json:"base_url"`
		OrgID          string   `json:"org_id"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		PollIntervalMs int      `json:"poll_interval_ms"`
		MaxConcurrency int      `json:"max_concurrency"`
		MaxAttempts    int      `json:"max_attempts"`
		AccountUIDs    []string `json:"account_uids"`
		// DedicatedAgent 每个账号创建一个 Team 桥专用 Agent（与内置 Agent 隔离，模型/思考强度
		// 只改专用 Agent，不影响用户自己的 Sophteam 对话）；创建失败时回退内置 Agent。
		DedicatedAgent bool   `json:"dedicated_agent"`
		AgentName      string `json:"agent_name"`
	} `json:"sophteam"`

	Logging struct {
		RequestClientInfo           bool   `json:"request_client_info"`
		RequestArchiveEnabled       bool   `json:"request_archive_enabled"`
		RequestArchiveDir           string `json:"request_archive_dir"`
		RequestArchiveRetentionDays int    `json:"request_archive_retention_days"`
		RequestArchiveMaxMB         int    `json:"request_archive_max_mb"`
	} `json:"logging"`

	// 解析后
	PromptText         string        `json:"-"`
	SoftRateMaxDur     time.Duration `json:"-"`
	BreakerCooldownDur time.Duration `json:"-"`
	DegradeCooldownDur time.Duration `json:"-"`
	SessionTTL         time.Duration `json:"-"`
	SessionGCInterval  time.Duration `json:"-"`
	BalanceRefreshInt  time.Duration `json:"-"`
	BalanceTTLDur      time.Duration `json:"-"`
}

// Default 返回默认配置。
func Default() *Config {
	c := &Config{
		Listen:       "127.0.0.1:7867",
		AuthDir:      "./accounts",
		StateFile:    "./data/state.json",
		DefaultModel: "DeepSeek-Flash",
	}
	c.Cooldown.SoftRateMax = "60s"
	c.Schedule.BalanceRefreshEnabled = true
	c.Schedule.BalanceRefreshMinutes = 5
	c.Schedule.BalanceRefresh.Concurrency = 1
	c.Schedule.BalanceRefresh.GapMinSeconds = 1
	c.Schedule.BalanceRefresh.GapMaxSeconds = 2
	c.Upstream.TimeoutSeconds = 120
	c.Upstream.UserAgent = "sophnet2api-panel"
	c.Pool.MaxInFlight = 3
	c.Pool.BreakerThreshold = 3
	c.Pool.BreakerCooldown = "10m"
	c.Pool.DegradeThreshold = 5
	c.Pool.DegradeCooldown = "10m"
	c.Pool.SelectionStrategy = "lru"
	c.Pool.SkipEmptyBalance = true
	c.Pool.BalanceTTL = "30m"
	c.Retry.MaxRotate = 8
	c.Retry.BusyRotate = 6
	c.Retry.DelayMs = 250
	c.Retry.MaxDelayMs = 2000
	// 默认只给 DeepSeek-V4.1-Flash-1214 开启 highspeed 优先（控制台同价 ¥1/¥4 每 Mt）；
	// kimi/MiniMax 的 highspeed 是 2 倍价，不默认开启，要启用请显式加进白名单。
	c.ModelRouting.PreferHighspeed = true
	c.ModelRouting.HighspeedModels = []string{"DeepSeek-V4.1-Flash-1214"}
	c.ModelRouting.AccountModelsTTLMinutes = 60
	c.SessionSticky.Enabled = true
	c.SessionSticky.TTL = "30m"
	c.SessionSticky.GCInterval = "5m"
	c.Prompt.Mode = "passthrough"
	c.Logging.RequestArchiveEnabled = true
	c.Logging.RequestArchiveRetentionDays = 7
	c.Logging.RequestArchiveMaxMB = 64
	c.Logging.RequestClientInfo = true
	c.Sophteam.BaseURL = "https://sophteam.sophnet.com"
	c.Sophteam.OrgID = "srv_sophteam"
	c.Sophteam.TimeoutSeconds = 120
	c.Sophteam.PollIntervalMs = 1000
	c.Sophteam.MaxConcurrency = 2
	c.Sophteam.MaxAttempts = 3
	c.Sophteam.AccountUIDs = []string{}
	c.Sophteam.DedicatedAgent = true
	c.Sophteam.AgentName = "sophnet2api Bridge"
	return c
}

// Load 从 path 读配置，再用 Q2A_* env 覆盖。
func Load(path string) (*Config, error) {
	c := Default()
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, fmt.Errorf("read config: %w", err)
			}
		} else if err := json.Unmarshal(raw, c); err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
	}
	applyEnv(c)
	if err := c.normalize(); err != nil {
		return nil, err
	}
	return c, nil
}

// WriteDefault 落一份推荐配置（api_key 随机生成）。
func WriteDefault(path string) (string, error) {
	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("gen api_key: %w", err)
	}
	key := "sk-" + base64.RawURLEncoding.EncodeToString(raw)
	c := Default()
	c.APIKey = key
	if err := c.normalize(); err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal config: %w", err)
	}
	out = append(out, '\n')
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("mkdir config dir: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", fmt.Errorf("write config: %w", err)
	}
	if _, err := f.Write(out); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write config: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close config: %w", err)
	}
	return key, nil
}

func applyEnv(c *Config) {
	str := func(name string, dst *string) {
		if v := os.Getenv(name); v != "" {
			*dst = v
		}
	}
	integer := func(name string, dst *int) {
		if v := os.Getenv(name); v != "" {
			envInt(name, v, dst)
		}
	}
	str("Q2A_LISTEN", &c.Listen)
	str("Q2A_API_KEY", &c.APIKey)
	str("Q2A_AUTH_DIR", &c.AuthDir)
	str("Q2A_STATE_FILE", &c.StateFile)
	str("Q2A_DEFAULT_MODEL", &c.DefaultModel)
	integer("Q2A_TIMEOUT_SECONDS", &c.Upstream.TimeoutSeconds)
	integer("Q2A_HEADER_TIMEOUT_SECONDS", &c.Upstream.HeaderTimeoutSeconds)
	integer("Q2A_IDLE_TIMEOUT_SECONDS", &c.Upstream.IdleTimeoutSeconds)
	str("Q2A_USER_AGENT", &c.Upstream.UserAgent)
	str("Q2A_LLM_BASE", &c.Upstream.LLMBase)
	str("Q2A_MANAGE_BASE", &c.Upstream.ManageBase)
	str("Q2A_ACCOUNT_BASE", &c.Upstream.AccountBase)
	integer("Q2A_MAX_IN_FLIGHT", &c.Pool.MaxInFlight)
	integer("Q2A_MAX_ROTATE", &c.Retry.MaxRotate)
	integer("Q2A_BUSY_ROTATE", &c.Retry.BusyRotate)
	integer("Q2A_RETRY_DELAY_MS", &c.Retry.DelayMs)
	integer("Q2A_RETRY_MAX_DELAY_MS", &c.Retry.MaxDelayMs)
	integer("Q2A_BALANCE_REFRESH_MINUTES", &c.Schedule.BalanceRefreshMinutes)
	str("Q2A_PROMPT_MODE", &c.Prompt.Mode)
	str("Q2A_PROMPT_FILE", &c.Prompt.File)
	str("Q2A_SOPHTEAM_BASE_URL", &c.Sophteam.BaseURL)
	str("Q2A_SOPHTEAM_ORG_ID", &c.Sophteam.OrgID)
	str("Q2A_SOPHTEAM_AGENT_NAME", &c.Sophteam.AgentName)
	envBool("Q2A_SOPHTEAM_ENABLED", &c.Sophteam.Enabled)
	envBool("Q2A_SOPHTEAM_ONLY_MODE", &c.Sophteam.OnlyMode)
}

func envBool(name string, dst *bool) {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return
	}
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		*dst = true
	case "0", "false", "no", "off":
		*dst = false
	default:
		log.Printf("[config] %s=%q 不是布尔值，已忽略（用默认值 %v）", name, v, *dst)
	}
}

func envInt(name, v string, dst *int) {
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Printf("[config] %s=%q 不是整数，已忽略（用默认值 %d）", name, v, *dst)
		return
	}
	*dst = n
}

func (c *Config) normalize() error {
	var err error
	// 冷却阶梯由 pool 内置（15s→12h），这里只解析软冷却封顶与熔断/降权基数。
	if c.Cooldown.SoftRateMax == "" {
		c.Cooldown.SoftRateMax = "60s"
	}
	if c.SoftRateMaxDur, err = time.ParseDuration(c.Cooldown.SoftRateMax); err != nil {
		return fmt.Errorf("cooldown.soft_rate_max: %w", err)
	}
	if c.BreakerCooldownDur, err = time.ParseDuration(c.Pool.BreakerCooldown); err != nil {
		return fmt.Errorf("pool.breaker_cooldown: %w", err)
	}
	if c.DegradeCooldownDur, err = time.ParseDuration(c.Pool.DegradeCooldown); err != nil {
		return fmt.Errorf("pool.degrade_cooldown: %w", err)
	}
	switch st := strings.ToLower(strings.TrimSpace(c.Pool.SelectionStrategy)); st {
	case "", "lru":
		c.Pool.SelectionStrategy = "lru"
	case "balance_high", "balance_low":
		c.Pool.SelectionStrategy = st
	default:
		return fmt.Errorf("pool.selection_strategy: %q 不是合法值（lru / balance_high / balance_low）", c.Pool.SelectionStrategy)
	}
	if c.Pool.BalanceTTL == "" {
		c.Pool.BalanceTTL = "30m"
	}
	if c.BalanceTTLDur, err = time.ParseDuration(c.Pool.BalanceTTL); err != nil {
		return fmt.Errorf("pool.balance_ttl: %w", err)
	}
	if c.BalanceTTLDur < time.Minute || c.BalanceTTLDur > 24*time.Hour {
		return fmt.Errorf("pool.balance_ttl: %s 超出范围（1m ~ 24h）", c.Pool.BalanceTTL)
	}
	if c.SessionTTL, err = time.ParseDuration(c.SessionSticky.TTL); err != nil {
		return fmt.Errorf("session_sticky.ttl: %w", err)
	}
	if c.SessionGCInterval, err = time.ParseDuration(c.SessionSticky.GCInterval); err != nil {
		return fmt.Errorf("session_sticky.gc_interval: %w", err)
	}
	if c.Pool.BreakerThreshold <= 0 {
		c.Pool.BreakerThreshold = 3
	}
	// DegradeThreshold：面板可设；0/负数回落 5
	if c.Pool.DegradeThreshold <= 0 {
		c.Pool.DegradeThreshold = 5
	}
	if c.Pool.MaxInFlight < 0 {
		c.Pool.MaxInFlight = 3
	}
	if c.Retry.MaxRotate <= 0 {
		c.Retry.MaxRotate = 8
	}
	if c.Retry.MaxRotate > 20 {
		c.Retry.MaxRotate = 20
	}
	if c.Retry.BusyRotate < 0 {
		c.Retry.BusyRotate = 0
	}
	if c.Retry.BusyRotate > 20 {
		c.Retry.BusyRotate = 20
	}
	if c.Retry.DelayMs <= 0 {
		c.Retry.DelayMs = 250
	}
	if c.Retry.DelayMs > 10000 {
		c.Retry.DelayMs = 10000
	}
	if c.Retry.MaxDelayMs <= 0 {
		c.Retry.MaxDelayMs = 2000
	}
	if c.Retry.MaxDelayMs < c.Retry.DelayMs {
		c.Retry.MaxDelayMs = c.Retry.DelayMs
	}
	if c.Retry.MaxDelayMs > 30000 {
		c.Retry.MaxDelayMs = 30000
	}
	if c.Upstream.TimeoutSeconds <= 0 {
		return fmt.Errorf("upstream.timeout_seconds must be > 0")
	}
	if c.Upstream.HeaderTimeoutSeconds <= 0 {
		c.Upstream.HeaderTimeoutSeconds = c.Upstream.TimeoutSeconds
	}
	if c.Upstream.IdleTimeoutSeconds <= 0 {
		c.Upstream.IdleTimeoutSeconds = 300
	}
	if c.Upstream.LLMBase == "" {
		c.Upstream.LLMBase = "https://api.sophnet.com"
	}
	if c.Upstream.ManageBase == "" {
		c.Upstream.ManageBase = "https://www.sophnet.com/api/open-apis"
	}
	if c.Upstream.AccountBase == "" {
		c.Upstream.AccountBase = "https://sophnet.com"
	}
	if c.DefaultModel == "" {
		c.DefaultModel = "DeepSeek-Flash"
	}
	if c.Logging.RequestArchiveRetentionDays <= 0 {
		c.Logging.RequestArchiveRetentionDays = 7
	}
	if c.ModelRouting.AccountModelsTTLMinutes <= 0 {
		c.ModelRouting.AccountModelsTTLMinutes = 60
	}
	if c.ModelRouting.AccountModelsTTLMinutes > 1440 {
		c.ModelRouting.AccountModelsTTLMinutes = 1440
	}
	if c.ModelRouting.HighspeedModels == nil {
		c.ModelRouting.HighspeedModels = []string{}
	}
	if c.Logging.RequestArchiveMaxMB <= 0 {
		c.Logging.RequestArchiveMaxMB = 64
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:7867"
	}
	if !strings.HasPrefix(c.Listen, ":") && !strings.Contains(c.Listen, ":") {
		log.Printf("config: listen=%q 是裸端口 → 按所有网卡监听（:%s）；要仅本机请显式写 127.0.0.1:%s",
			c.Listen, c.Listen, c.Listen)
		c.Listen = ":" + c.Listen
	}
	br := &c.Schedule.BalanceRefresh
	if c.Schedule.BalanceRefreshEnabled {
		if c.Schedule.BalanceRefreshMinutes <= 0 {
			c.Schedule.BalanceRefreshMinutes = 5
		}
		c.BalanceRefreshInt = time.Duration(c.Schedule.BalanceRefreshMinutes) * time.Minute
	} else {
		c.BalanceRefreshInt = 0
	}
	if br.Concurrency <= 0 {
		br.Concurrency = 1
	}
	if br.Concurrency > 8 {
		return fmt.Errorf("schedule.balance_refresh.concurrency: %d 过大（上限 8）", br.Concurrency)
	}
	if br.GapMinSeconds <= 0 {
		br.GapMinSeconds = 1
	}
	if br.GapMaxSeconds <= 0 {
		br.GapMaxSeconds = 2
	}
	if br.GapMaxSeconds < br.GapMinSeconds {
		return fmt.Errorf("schedule.balance_refresh: 间隔上限 %.2fs 小于下限 %.2fs", br.GapMaxSeconds, br.GapMinSeconds)
	}
	if br.GapMaxSeconds > 300 {
		return fmt.Errorf("schedule.balance_refresh.gap_max_seconds: %.2fs 过大（上限 300s）", br.GapMaxSeconds)
	}
	switch m := strings.ToLower(strings.TrimSpace(c.Prompt.Mode)); m {
	case "", "passthrough":
		c.Prompt.Mode = "passthrough"
	case "custom":
		c.Prompt.Mode = "custom"
	case "append":
		c.Prompt.Mode = "append"
	default:
		return fmt.Errorf("prompt.mode: %q 不是合法值（passthrough / custom / append）", c.Prompt.Mode)
	}
	c.PromptText = ""
	if c.Prompt.Mode == "custom" || c.Prompt.Mode == "append" {
		text, err := prompt.Load(c.Prompt.Mode, c.Prompt.File)
		if err != nil {
			return err
		}
		c.PromptText = text
	}
	// Sophteam Team 桥：缺省值 + 范围收敛（配置缺字段/手改越界都不影响启动）。
	if strings.TrimSpace(c.Sophteam.BaseURL) == "" {
		c.Sophteam.BaseURL = "https://sophteam.sophnet.com"
	}
	if strings.TrimSpace(c.Sophteam.OrgID) == "" {
		c.Sophteam.OrgID = "srv_sophteam"
	}
	if c.Sophteam.TimeoutSeconds <= 0 {
		c.Sophteam.TimeoutSeconds = 120
	}
	if c.Sophteam.TimeoutSeconds < 5 {
		c.Sophteam.TimeoutSeconds = 5
	}
	if c.Sophteam.TimeoutSeconds > 600 {
		c.Sophteam.TimeoutSeconds = 600
	}
	if c.Sophteam.PollIntervalMs <= 0 {
		c.Sophteam.PollIntervalMs = 1000
	}
	if c.Sophteam.PollIntervalMs < 200 {
		c.Sophteam.PollIntervalMs = 200
	}
	if c.Sophteam.PollIntervalMs > 10000 {
		c.Sophteam.PollIntervalMs = 10000
	}
	if c.Sophteam.MaxConcurrency <= 0 {
		c.Sophteam.MaxConcurrency = 2
	}
	if c.Sophteam.MaxConcurrency > 16 {
		c.Sophteam.MaxConcurrency = 16
	}
	if c.Sophteam.MaxAttempts <= 0 {
		c.Sophteam.MaxAttempts = 3
	}
	if c.Sophteam.MaxAttempts > 8 {
		c.Sophteam.MaxAttempts = 8
	}
	cleaned := make([]string, 0, len(c.Sophteam.AccountUIDs))
	for _, u := range c.Sophteam.AccountUIDs {
		if u = strings.TrimSpace(u); u != "" {
			cleaned = append(cleaned, u)
		}
	}
	c.Sophteam.AccountUIDs = cleaned
	if strings.TrimSpace(c.Sophteam.AgentName) == "" {
		c.Sophteam.AgentName = "sophnet2api Bridge"
	}
	return nil
}

// Clone 复制配置。
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

// ParseBody 面板提交的 JSON 合并进当前配置。
func ParseBody(base *Config, raw []byte) (*Config, error) {
	if base == nil {
		base = Default()
	}
	c := base.Clone()
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := c.normalize(); err != nil {
		return nil, err
	}
	return c, nil
}

// RestartFields 列出改了也不会热生效的字段。
func RestartFields(bound, next *Config) []string {
	out := []string{}
	if bound == nil || next == nil {
		return out
	}
	if next.Listen != bound.Listen {
		out = append(out, "listen")
	}
	if next.AuthDir != bound.AuthDir {
		out = append(out, "auth_dir")
	}
	if next.StateFile != bound.StateFile {
		out = append(out, "state_file")
	}
	if next.SessionSticky.GCInterval != bound.SessionSticky.GCInterval {
		out = append(out, "session_sticky.gc_interval")
	}
	if next.Logging.RequestArchiveEnabled != bound.Logging.RequestArchiveEnabled ||
		next.Logging.RequestArchiveDir != bound.Logging.RequestArchiveDir ||
		next.Logging.RequestArchiveRetentionDays != bound.Logging.RequestArchiveRetentionDays ||
		next.Logging.RequestArchiveMaxMB != bound.Logging.RequestArchiveMaxMB {
		out = append(out, "logging.request_archive")
	}
	return out
}

// SaveFile 原子写入配置。
func SaveFile(path string, c *Config) error {
	out := *c
	raw, err := json.MarshalIndent(&out, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return safefile.Write(path, raw, 0o600)
}
