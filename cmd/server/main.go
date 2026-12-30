// main.go sophnet2api-panel 入口：加载配置 → 构建 pool → 起 HTTP 服务。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/panel"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/reqlog"
	"github.com/jornlin/sophnet2api-panel/internal/scheduler"
	"github.com/jornlin/sophnet2api-panel/internal/server"
	"github.com/jornlin/sophnet2api-panel/internal/session"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
	"github.com/jornlin/sophnet2api-panel/internal/sophteam"
	"github.com/jornlin/sophnet2api-panel/internal/usage"
)

// appVersion 面板版本。
var appVersion = "dev"

// limitsOf 把配置翻成池参数。
func limitsOf(c *Config) pool.Limits {
	return pool.Limits{
		MaxInFlight:       c.Pool.MaxInFlight,
		BreakerThreshold:  c.Pool.BreakerThreshold,
		BreakerCooldown:   c.BreakerCooldownDur,
		DegradeThreshold:  c.Pool.DegradeThreshold,
		DegradeCooldown:   c.DegradeCooldownDur,
		SoftCooldownMax:   c.SoftRateMaxDur,
		SelectionStrategy: c.Pool.SelectionStrategy,
		SkipEmptyBalance:  c.Pool.SkipEmptyBalance,
		BalanceTTL:        c.BalanceTTLDur,
	}
}

// applyUpstream 出站身份与超时。
func applyUpstream(up *sophnet.Client, c *Config) {
	up.SetTimeouts(
		time.Duration(c.Upstream.TimeoutSeconds)*time.Second,
		time.Duration(c.Upstream.HeaderTimeoutSeconds)*time.Second,
		time.Duration(c.Upstream.IdleTimeoutSeconds)*time.Second,
	)
	up.SetIdentity(c.Upstream.UserAgent)
	up.SetHosts(c.Upstream.LLMBase, c.Upstream.ManageBase, c.Upstream.AccountBase)
}

func usagePathFor(stateFile string) string { return stateSibling(stateFile, "usage.json") }

// sophteamCfgOf 把配置翻成 handler 的 Team 桥配置。
func sophteamCfgOf(c *Config) server.SophteamConfig {
	if c == nil {
		return server.SophteamConfig{}
	}
	return server.SophteamConfig{
		Enabled:        c.Sophteam.Enabled,
		OnlyMode:       c.Sophteam.OnlyMode,
		BaseURL:        c.Sophteam.BaseURL,
		OrgID:          c.Sophteam.OrgID,
		Timeout:        time.Duration(c.Sophteam.TimeoutSeconds) * time.Second,
		PollInterval:   time.Duration(c.Sophteam.PollIntervalMs) * time.Millisecond,
		MaxConcurrency: c.Sophteam.MaxConcurrency,
		MaxAttempts:    c.Sophteam.MaxAttempts,
		AccountUIDs:    append([]string(nil), c.Sophteam.AccountUIDs...),
		DedicatedAgent: c.Sophteam.DedicatedAgent,
		AgentName:      c.Sophteam.AgentName,
	}
}

func requestArchiveDir(cfg *Config) string {
	if d := cfg.Logging.RequestArchiveDir; d != "" {
		return d
	}
	return stateSibling(cfg.StateFile, "requests")
}

func stateSibling(stateFile, name string) string {
	dir := filepath.Dir(stateFile)
	if dir == "" || dir == "." {
		return name
	}
	return filepath.Join(dir, name)
}

func paceOf(c *Config) scheduler.Pace {
	if c == nil {
		return scheduler.Pace{Concurrency: 1}
	}
	b := c.Schedule.BalanceRefresh
	sec := func(f float64) time.Duration { return time.Duration(f * float64(time.Second)) }
	return scheduler.Pace{Concurrency: b.Concurrency, GapMin: sec(b.GapMinSeconds), GapMax: sec(b.GapMaxSeconds)}.Normalize()
}

func main() {
	cfgPath := flag.String("config", "config.json", "path to config json")
	flag.Parse()

	logs := panel.NewRing(400)
	log.SetOutput(io.MultiWriter(os.Stderr, logs))

	if *cfgPath != "" {
		if _, statErr := os.Stat(*cfgPath); os.IsNotExist(statErr) {
			key, err := WriteDefault(*cfgPath)
			if err != nil {
				log.Printf("生成默认配置 %s 失败（继续用内置默认值）: %v", *cfgPath, err)
			} else {
				log.Printf("首次运行：已生成默认配置 %s（已随机生成 api_key）", *cfgPath)
				fmt.Fprintf(os.Stderr, "api_key = %s   （写在 %s 的 api_key 里，也可在面板里改）\n", key, *cfgPath)
			}
		}
	}
	cfg, err := Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if err := os.MkdirAll(cfg.AuthDir, 0o700); err != nil {
		log.Fatalf("创建账号目录 %s: %v", cfg.AuthDir, err)
	}
	auths, err := auth.LoadDir(cfg.AuthDir)
	if err != nil {
		log.Fatalf("load auths: %v", err)
	}
	log.Printf("loaded %d account(s) from %s", len(auths), cfg.AuthDir)
	if len(auths) == 0 {
		log.Printf("还没有账号：打开面板 → 账号 → 短信验证码登录 / 导入凭证")
	}

	bound := cfg.Clone()
	var cfgMu sync.Mutex

	p := pool.New(cfg.StateFile)
	p.ApplyLimits(limitsOf(cfg))
	p.SyncToDir(auths)

	usagePath := usagePathFor(cfg.StateFile)
	rec := usage.New(usagePath)
	rec.Start()
	defer rec.Stop()
	log.Printf("[usage] 用量台账 %s（%s）", usagePath, rec.Describe())

	rlog := reqlog.New(reqlog.Config{
		Dir:           requestArchiveDir(cfg),
		Enabled:       cfg.Logging.RequestArchiveEnabled,
		RetentionDays: cfg.Logging.RequestArchiveRetentionDays,
		MaxBytes:      int64(cfg.Logging.RequestArchiveMaxMB) << 20,
	})
	defer rlog.Close()

	up := sophnet.New()
	applyUpstream(up, cfg)
	// 目录刷新时把 SophNet 模型价（元/百万 token）灌进用量估算，面板能显示 ≈费用。
	up.OnCatalog = func(list []sophnet.ModelInfo) {
		prices := make(map[string][3]float64, len(list))
		for _, mi := range list {
			if mi.InputPrice > 0 || mi.OutputPrice > 0 {
				prices[mi.ID] = [3]float64{mi.InputPrice, mi.OutputPrice, mi.InputCachedPrice}
			}
		}
		// Team 桥模型的 ≈ 单价（按底层 SophNet 模型目录价折算）。
		for id, p := range sophteam.ModelPriceCNY {
			prices[id] = p
		}
		if len(prices) > 0 {
			usage.SetPrices(prices)
		}
	}

	sess := session.New(session.Config{
		Enabled:    cfg.SessionSticky.Enabled,
		TTL:        cfg.SessionTTL,
		GCInterval: cfg.SessionGCInterval,
	})
	defer sess.Stop()

	sch := scheduler.New(scheduler.Config{
		Pool:                   p,
		Upstream:               up,
		BalanceRefreshInterval: cfg.BalanceRefreshInt,
		BalancePace:            paceOf(cfg),
	})

	h := server.NewHandler(server.Config{
		Pool:              p,
		Upstream:          up,
		APIKey:            cfg.APIKey,
		DefaultModel:      cfg.DefaultModel,
		PromptMode:        cfg.Prompt.Mode,
		PromptText:        cfg.PromptText,
		MaxRotate:         cfg.Retry.MaxRotate,
		BusyRotate:        cfg.Retry.BusyRotate,
		RetryDelay:        time.Duration(cfg.Retry.DelayMs) * time.Millisecond,
		RetryMaxDelay:     time.Duration(cfg.Retry.MaxDelayMs) * time.Millisecond,
		Session:           sess,
		Usage:             rec,
		RequestLog:        rlog,
		RequestClientInfo: cfg.Logging.RequestClientInfo,
		PreferHighspeed:   cfg.ModelRouting.PreferHighspeed,
		HighspeedModels:   cfg.ModelRouting.HighspeedModels,
		Sophteam:          sophteamCfgOf(cfg),
	})
	var pn *panel.Panel
	pn = panel.New(panel.Config{
		Pool:           p,
		Upstream:       up,
		Scheduler:      sch,
		AuthDir:        cfg.AuthDir,
		StateFile:      cfg.StateFile,
		APIKey:         cfg.APIKey,
		Version:        appVersion,
		Logs:           logs,
		Models:         h.Models,
		SophteamStatus: h.SophteamStatus,
		Usage:          rec,
		RequestLog:     rlog,
		ConfigPath:     *cfgPath,
		Session:        sess,
		LoadConfig: func() (any, error) {
			cfgMu.Lock()
			defer cfgMu.Unlock()
			return cfg.Clone(), nil
		},
		SaveConfig: func(raw []byte) ([]string, error) {
			cfgMu.Lock()
			defer cfgMu.Unlock()
			next, err := ParseBody(cfg, raw)
			if err != nil {
				return nil, err
			}
			path := *cfgPath
			if path == "" {
				path = "config.json"
			}
			if err := SaveFile(path, next); err != nil {
				return nil, err
			}
			*cfg = *next
			p.ApplyLimits(limitsOf(next))
			h.ApplyRuntime(server.Runtime{
				DefaultModel:    next.DefaultModel,
				PromptMode:      next.Prompt.Mode,
				PromptText:      next.PromptText,
				APIKey:          next.APIKey,
				MaxRotate:       next.Retry.MaxRotate,
				BusyRotate:      next.Retry.BusyRotate,
				RetryDelay:      time.Duration(next.Retry.DelayMs) * time.Millisecond,
				RetryMaxDelay:   time.Duration(next.Retry.MaxDelayMs) * time.Millisecond,
				PreferHighspeed: next.ModelRouting.PreferHighspeed,
				HighspeedModels: next.ModelRouting.HighspeedModels,
				Sophteam:        sophteamCfgOf(next),
			})
			sch.ApplySchedule(next.BalanceRefreshInt, paceOf(next))
			pn.ApplyAPIKey(next.APIKey)
			applyUpstream(up, next)
			sess.Apply(session.Config{Enabled: next.SessionSticky.Enabled, TTL: next.SessionTTL})
			h.SetRequestClientInfo(next.Logging.RequestClientInfo)
			return RestartFields(bound, next), nil
		},
	})
	h.MountPanel(pn)
	sch.SetOnBalance(pn.NoteBalanceBulk)
	sch.SetOnBalanceDone(pn.InvalidateDashCache)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go sch.Run(ctx)
	go sch.CatchUp()
	// 周期探测各账号可用模型（GET /v1/models），供按模型能力选号。
	go pn.ModelProbeLoop(ctx, func() time.Duration {
		cfgMu.Lock()
		defer cfgMu.Unlock()
		return time.Duration(cfg.ModelRouting.AccountModelsTTLMinutes) * time.Minute
	})
	// 启动时尽力刷一次模型目录（pricing + 公开能力 + 推理域 /v1/models 补缺）。
	go func() {
		if a := p.Peek(); a != nil {
			_, _ = up.RefreshModels(a, true)
		}
	}()

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           h,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	host := cfg.Listen
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}
	log.Printf("sophnet2api-panel listening on %s (api_key=%v) panel http://%s/panel/", cfg.Listen, cfg.APIKey != "", host)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http: %v", err)
	}
	log.Printf("bye")
}
