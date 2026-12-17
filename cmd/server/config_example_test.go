package main

import "testing"

// config.example.json 必须能被 Load 正常读入（防止示例与 Config 漂移）。
func TestExampleConfigLoads(t *testing.T) {
	if _, err := Load("../../config.example.json"); err != nil {
		t.Fatalf("config.example.json 解析失败: %v", err)
	}
}
