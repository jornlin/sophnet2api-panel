// models_probe.go 账号模型能力探测：每个账号用 API Key 拉上游 /v1/models，
// 得到「该账号真正能调用的模型清单」（含 -highspeed/-global 等变体），
// 写入 pool 的模型能力缓存（data/account_models.json），供路由按模型能力选号。
package panel

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
)

// modelsProbeConcurrency 全账号探测并发数（单次 /v1/models 约 0.15s，并发 4→8 后 200+ 账号约 5s）。
const modelsProbeConcurrency = 8

// probeAccountModels 探测单个账号的可用模型并写入缓存。
func (p *Panel) probeAccountModels(a *auth.Auth) ([]string, error) {
	if a == nil {
		return nil, fmt.Errorf("账号不存在")
	}
	key := a.APIKeyValue()
	if key == "" {
		return nil, fmt.Errorf("该账号没有 API Key")
	}
	ids, err := p.cfg.Upstream.AccountModels(key)
	if err != nil {
		return nil, err
	}
	p.cfg.Pool.SetAccountModels(a.UID, ids)
	return ids, nil
}

// mergeProbedModels 把探测出的模型并集并入目录缓存（补齐单账号看不到的稀有模型）。
func (p *Panel) mergeProbedModels(union map[string]struct{}) {
	if len(union) == 0 {
		return
	}
	all := make([]string, 0, len(union))
	for id := range union {
		all = append(all, id)
	}
	p.cfg.Upstream.MergeModelIDs(all)
}

// accountModelsRefresh 单账号刷新可用模型（POST /panel/api/accounts/{uid}/models/refresh）。
func (p *Panel) accountModelsRefresh(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	ids, err := p.probeAccountModels(a)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	_ = p.cfg.Pool.SaveModels()
	union := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		union[id] = struct{}{}
	}
	p.mergeProbedModels(union)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uid": uid, "count": len(ids), "models": ids})
}

// modelsProbe 全账号探测模型能力（异步批量任务，进度走 /panel/api/batch/progress）。
func (p *Panel) modelsProbe(w http.ResponseWriter, r *http.Request) {
	if !p.probeMu.TryLock() {
		writeJSON(w, http.StatusOK, map[string]any{"busy": true, "message": "账号模型探测正在进行中"})
		return
	}
	uidList := p.cfg.Pool.List()
	id, err := p.startBatch("models-probe", "探测账号模型", len(uidList), func(t *batchTask) {
		defer p.probeMu.Unlock()
		sem := make(chan struct{}, modelsProbeConcurrency)
		var wg sync.WaitGroup
		var mu sync.Mutex
		union := map[string]struct{}{}
		for _, st := range uidList {
			a := p.cfg.Pool.AuthByUID(st.UID)
			if a == nil {
				t.Inc(batchResult{UID: st.UID, OK: false, Message: "账号不存在"})
				continue
			}
			if a.APIKeyValue() == "" {
				t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: true, Skipped: true, Message: "无 API Key，跳过"})
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(a *auth.Auth, st pool.Status) {
				defer wg.Done()
				defer func() { <-sem }()
				ids, err := p.probeAccountModels(a)
				if err != nil {
					t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: false, Message: publicErr(err)})
					return
				}
				mu.Lock()
				for _, id := range ids {
					union[id] = struct{}{}
				}
				mu.Unlock()
				t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: true, Message: fmt.Sprintf("%d 个模型", len(ids))})
			}(a, st)
		}
		wg.Wait()
		_ = p.cfg.Pool.SaveModels()
		p.mergeProbedModels(union)
	})
	if err != nil {
		p.probeMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"busy": true, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task_id": id, "total": len(uidList), "kind": "models-probe"})
}

// probeAllModels 同步探测全部账号（定时循环用）。正在手动探测时跳过。
func (p *Panel) probeAllModels() {
	if !p.probeMu.TryLock() {
		return
	}
	defer p.probeMu.Unlock()
	uidList := p.cfg.Pool.List()
	sem := make(chan struct{}, modelsProbeConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	union := map[string]struct{}{}
	for _, st := range uidList {
		a := p.cfg.Pool.AuthByUID(st.UID)
		if a == nil || a.APIKeyValue() == "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(a *auth.Auth) {
			defer wg.Done()
			defer func() { <-sem }()
			ids, err := p.probeAccountModels(a)
			if err != nil {
				return
			}
			mu.Lock()
			for _, id := range ids {
				union[id] = struct{}{}
			}
			mu.Unlock()
		}(a)
	}
	wg.Wait()
	_ = p.cfg.Pool.SaveModels()
	p.mergeProbedModels(union)
}

// ModelProbeLoop 周期探测账号模型能力（启动后先等 5s 再跑第一轮，避免与启动刷新抢上游）。
// interval 返回 0/负数时按 60 分钟兜底。
func (p *Panel) ModelProbeLoop(ctx context.Context, interval func() time.Duration) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(5 * time.Second):
	}
	p.probeAllModels()
	for {
		d := interval()
		if d <= 0 {
			d = 60 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
		p.probeAllModels()
	}
}
