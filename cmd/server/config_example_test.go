package main

import (
	"os"
	"path/filepath"
	"testing"
)

// config.example.json 必须能被 Load 正常读入（防止示例与 Config 漂移）。
func TestExampleConfigLoads(t *testing.T) {
	if _, err := Load("../../config.example.json"); err != nil {
		t.Fatalf("config.example.json 解析失败: %v", err)
	}
}

// 旧配置里残留的已废弃键（plan_credit / soft_rate / breaker_cooldown_max）必须被容忍：
// 仍能正常 Load，且不报错。
func TestLegacyCooldownKeysStillLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := `{
		"cooldown": {"plan_credit": "12h", "soft_rate": "10s", "soft_rate_max": "60s"},
		"pool": {"breaker_cooldown_max": "2h", "breaker_cooldown": "10m", "degrade_cooldown": "10m"}
	}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("legacy config load failed: %v", err)
	}
	if c.SoftRateMaxDur.Seconds() != 60 {
		t.Fatalf("soft_rate_max lost: %v", c.SoftRateMaxDur)
	}
	if c.BreakerCooldownDur.Minutes() != 10 {
		t.Fatalf("breaker_cooldown lost: %v", c.BreakerCooldownDur)
	}
}
