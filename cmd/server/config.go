// config.go SophNet 版配置：JSON 配置 + Q2A_* 环境变量覆盖。
package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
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
	APIKey       string `json:"api_key"`       // 空 = 不鉴权（仅本机用）
	AuthDir      string `json:"auth_dir"`      // "./accounts"
	StateFile    string `json:"state_file"`    // "./data/state.json"
	DefaultModel string `json:"default_model"` // 默认模型（目录里的实际模型名）

	Cooldown struct {
		PlanCredit  string `json:"plan_credit"`   // 额度不足硬冷却
		SoftRate    string `json:"soft_rate"`     // 软限流冷却基数
		SoftRateMax string `json:"soft_rate_max"` // 软冷却封顶
	} `json:"cooldown"`

	Schedule struct {
		// BalanceRefreshEnabled/Minutes 周期刷新组织余额（面板展示与阈值告警）。
		BalanceRefreshEnabled bool `json:"balance_refresh_enabled"`
		BalanceRefreshMinutes int  `json:"balance_refresh_minutes"`
		// UsagePullEnabled/Minutes 周期拉取消耗记录/账单（落本地快照）。
		UsagePullEnabled bool `json:"usage_pull_enabled"`
		UsagePullMinutes int  `json:"usage_pull_minutes"`
		BalanceRefresh   struct {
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
		MaxInFlight        int     `json:"max_in_flight"`
		BreakerThreshold   int     `json:"breaker_threshold"`
		BreakerCooldown    string  `json:"breaker_cooldown"`
		BreakerCooldownMax string  `json:"breaker_cooldown_max"`
		DegradeThreshold   int     `json:"degrade_threshold"`
		DegradeCooldown    string  `json:"degrade_cooldown"`
		DegradeCooldownMax string  `json:"degrade_cooldown_max"`
		IdleWeightPerHour  float64 `json:"idle_weight_per_hour"`
		IdleWeightMax      float64 `json:"idle_weight_max"`
	} `json:"pool"`

	SessionSticky struct {
		Enabled    bool   `json:"enabled"`
		TTL        string `json:"ttl"`
		GCInterval string `json:"gc_interval"`
	} `json:"session_sticky"`

	Prompt struct {
		Mode string `json:"mode"`
		File string `json:"file"`
	} `json:"prompt"`

	Logging struct {
		RequestClientInfo           bool   `json:"request_client_info"`
		RequestArchiveEnabled       bool   `json:"request_archive_enabled"`
		RequestArchiveDir           string `json:"request_archive_dir"`
		RequestArchiveRetentionDays int    `json:"request_archive_retention_days"`
		RequestArchiveMaxMB         int    `json:"request_archive_max_mb"`
	} `json:"logging"`

	// 解析后
	PromptText          string        `json:"-"`
	PlanCreditDur       time.Duration `json:"-"`
	SoftRateDur         time.Duration `json:"-"`
	SoftRateMaxDur      time.Duration `json:"-"`
	BreakerCooldownDur  time.Duration `json:"-"`
	BreakerCooldownMaxD time.Duration `json:"-"`
	DegradeCooldownDur  time.Duration `json:"-"`
	DegradeCooldownMaxD time.Duration `json:"-"`
	SessionTTL          time.Duration `json:"-"`
	SessionGCInterval   time.Duration `json:"-"`
	BalanceRefreshInt   time.Duration `json:"-"`
	UsagePullInt        time.Duration `json:"-"`
}

// Default 返回默认配置。
func Default() *Config {
	c := &Config{
		Listen:       "127.0.0.1:7867",
		AuthDir:      "./accounts",
		StateFile:    "./data/state.json",
		DefaultModel: "DeepSeek-Flash",
	}
	c.Cooldown.PlanCredit = "12h"
	c.Cooldown.SoftRate = "10s"
	c.Cooldown.SoftRateMax = "60s"
	c.Schedule.BalanceRefreshEnabled = true
	c.Schedule.BalanceRefreshMinutes = 5
	c.Schedule.UsagePullEnabled = true
	c.Schedule.UsagePullMinutes = 10
	c.Schedule.BalanceRefresh.Concurrency = 1
	c.Schedule.BalanceRefresh.GapMinSeconds = 1
	c.Schedule.BalanceRefresh.GapMaxSeconds = 2
	c.Upstream.TimeoutSeconds = 120
	c.Upstream.UserAgent = "sophnet2api-panel"
	c.Pool.MaxInFlight = 3
	c.Pool.BreakerThreshold = 3
	c.Pool.BreakerCooldown = "10m"
	c.Pool.BreakerCooldownMax = "2h"
	c.Pool.DegradeThreshold = 5
	c.Pool.DegradeCooldown = "10m"
	c.Pool.DegradeCooldownMax = "2h"
	c.Pool.IdleWeightPerHour = 0.5
	c.Pool.IdleWeightMax = 5
	c.SessionSticky.Enabled = true
	c.SessionSticky.TTL = "30m"
	c.SessionSticky.GCInterval = "5m"
	c.Prompt.Mode = "passthrough"
	c.Logging.RequestArchiveEnabled = true
	c.Logging.RequestArchiveRetentionDays = 7
	c.Logging.RequestArchiveMaxMB = 64
	c.Logging.RequestClientInfo = true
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
	integer("Q2A_BALANCE_REFRESH_MINUTES", &c.Schedule.BalanceRefreshMinutes)
	integer("Q2A_USAGE_PULL_MINUTES", &c.Schedule.UsagePullMinutes)
	str("Q2A_PROMPT_MODE", &c.Prompt.Mode)
	str("Q2A_PROMPT_FILE", &c.Prompt.File)
}

func envInt(name, v string, dst *int) {
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Printf("[config] %s=%q 不是整数，已忽略（用默认值 %d）", name, v, *dst)
		return
	}
	*dst = n
}

func bindsAllInterfaces(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return true
	}
	return host == "" || host == "0.0.0.0" || host == "::"
}

func (c *Config) normalize() error {
	var err error
	// 冷却
	if c.PlanCreditDur, err = time.ParseDuration(c.Cooldown.PlanCredit); err != nil {
		return fmt.Errorf("cooldown.plan_credit: %w", err)
	}
	if c.SoftRateDur, err = time.ParseDuration(c.Cooldown.SoftRate); err != nil {
		return fmt.Errorf("cooldown.soft_rate: %w", err)
	}
	if c.Cooldown.SoftRateMax == "" {
		c.Cooldown.SoftRateMax = "60s"
	}
	if c.SoftRateMaxDur, err = time.ParseDuration(c.Cooldown.SoftRateMax); err != nil {
		return fmt.Errorf("cooldown.soft_rate_max: %w", err)
	}
	if c.BreakerCooldownDur, err = time.ParseDuration(c.Pool.BreakerCooldown); err != nil {
		return fmt.Errorf("pool.breaker_cooldown: %w", err)
	}
	if c.BreakerCooldownMaxD, err = time.ParseDuration(c.Pool.BreakerCooldownMax); err != nil {
		return fmt.Errorf("pool.breaker_cooldown_max: %w", err)
	}
	if c.DegradeCooldownDur, err = time.ParseDuration(c.Pool.DegradeCooldown); err != nil {
		return fmt.Errorf("pool.degrade_cooldown: %w", err)
	}
	if c.DegradeCooldownMaxD, err = time.ParseDuration(c.Pool.DegradeCooldownMax); err != nil {
		return fmt.Errorf("pool.degrade_cooldown_max: %w", err)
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
	if c.Pool.IdleWeightMax <= 0 {
		c.Pool.IdleWeightMax = 5
	}
	if c.Pool.MaxInFlight < 0 {
		c.Pool.MaxInFlight = 3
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
	if c.Schedule.UsagePullEnabled {
		if c.Schedule.UsagePullMinutes <= 0 {
			c.Schedule.UsagePullMinutes = 10
		}
		c.UsagePullInt = time.Duration(c.Schedule.UsagePullMinutes) * time.Minute
	} else {
		c.UsagePullInt = 0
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
