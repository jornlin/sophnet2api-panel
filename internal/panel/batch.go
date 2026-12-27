package panel

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
)

// balanceBulkConcurrency 面板「刷新全部余额」并发数（与验活/模型探测同量级）。
const balanceBulkConcurrency = 4

// 批量任务进度：后台执行、前端轮询。所有批量操作共用同一套进度结构。
//
// 设计：
//   - Start(kind, label, total) 建任务并返回 taskID；任务体按账号逐个 Inc 递增进度；
//   - GET /panel/api/batch/progress?id=<taskID> 返回 {id,kind,label,total,done,ok,failed,skipped,current,finished,elapsed_ms,started_at,finished_at?,results?}；
//   - 任务结束（finished）后保留 5 分钟，过期清理；同时只允许同 kind 一个任务（避免重复触发）。

// BatchProgress 批量任务进度快照。
type BatchProgress struct {
	ID         string        `json:"id"`
	Kind       string        `json:"kind"`
	Label      string        `json:"label,omitempty"`
	Total      int           `json:"total"`
	Done       int           `json:"done"`
	OK         int           `json:"ok"`
	Failed     int           `json:"failed"`
	Skipped    int           `json:"skipped,omitempty"`
	Current    string        `json:"current,omitempty"`
	Finished   bool          `json:"finished"`
	ElapsedMs  int64         `json:"elapsed_ms"`
	StartedAt  string        `json:"started_at"`
	FinishedAt string        `json:"finished_at,omitempty"`
	Results    []batchResult `json:"results,omitempty"`
}

// batchTask 运行中的任务。
type batchTask struct {
	mu       sync.Mutex
	progress BatchProgress
	start    time.Time
}

// BatchManager 管理批量任务进度（内存，面板生命周期）。
type BatchManager struct {
	mu    sync.Mutex
	tasks map[string]*batchTask
}

func newBatchManager() *BatchManager { return &BatchManager{tasks: map[string]*batchTask{}} }

func (m *BatchManager) get(id string) *batchTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tasks[id]
}

// Start 建一个批量任务，返回可轮询的进度对象与 taskID。
// label 用于前端展示；total=账号数。调用方随后逐账号调用 task.Inc 更新。
// 同 kind 若有未完成任务，返回 errBatchBusy。
func (m *BatchManager) Start(kind, label string, total int) (*batchTask, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 清理 5 分钟前完成的旧任务
	for id, t := range m.tasks {
		t.mu.Lock()
		old := t.progress.Finished && time.Since(t.start) > 5*time.Minute
		t.mu.Unlock()
		if old {
			delete(m.tasks, id)
		}
	}
	for _, t := range m.tasks {
		t.mu.Lock()
		sameBusy := t.progress.Kind == kind && !t.progress.Finished
		t.mu.Unlock()
		if sameBusy {
			return nil, "", errBatchBusy
		}
	}
	id := fmt.Sprintf("%s-%d", kind, time.Now().UnixNano())
	t := &batchTask{start: time.Now(), progress: BatchProgress{
		ID: id, Kind: kind, Label: label, Total: total,
		StartedAt: time.Now().Format(time.RFC3339),
	}}
	m.tasks[id] = t
	return t, id, nil
}

// Snapshot 返回进度快照（线程安全）。
func (t *batchTask) Snapshot() BatchProgress {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.progress
	if !p.Finished {
		p.ElapsedMs = time.Since(t.start).Milliseconds()
	}
	p.Results = append([]batchResult(nil), p.Results...)
	return p
}

// Inc 累加一条结果（done+1；ok/failed/skipped 按结果统计）。
func (t *batchTask) Inc(r batchResult) {
	t.mu.Lock()
	t.progress.Done++
	if r.OK {
		t.progress.OK++
	} else {
		t.progress.Failed++
	}
	if r.Skipped {
		t.progress.Skipped++
	}
	t.progress.Current = r.UID
	if r.UID != "" || r.Message != "" {
		t.progress.Results = append(t.progress.Results, r)
	}
	t.mu.Unlock()
}

// IncSkipped 记一条跳过（不计失败）。
func (t *batchTask) IncSkipped(uid, msg string) {
	t.mu.Lock()
	t.progress.Done++
	t.progress.Skipped++
	t.progress.Current = uid
	t.progress.Results = append(t.progress.Results, batchResult{UID: uid, OK: true, Skipped: true, Message: msg})
	t.mu.Unlock()
}

// Finish 标记完成。
func (t *batchTask) Finish() {
	t.mu.Lock()
	t.progress.Finished = true
	t.progress.ElapsedMs = time.Since(t.start).Milliseconds()
	t.progress.FinishedAt = time.Now().Format(time.RFC3339)
	t.progress.Current = ""
	t.mu.Unlock()
}

// batchProgress 前端轮询进度：GET /panel/api/batch/progress?id=<taskID>。
func (p *Panel) batchProgress(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "缺少 id")
		return
	}
	t := p.batch.get(id)
	if t == nil {
		writeJSON(w, http.StatusOK, map[string]any{"finished": true, "missing": true})
		return
	}
	writeJSON(w, http.StatusOK, t.Snapshot())
}

var errBatchBusy = fmt.Errorf("同一类批量任务还在进行中，请稍候")

// startBatch 建任务并异步执行 run（run 内逐账号 Inc）；返回 taskID。
// run 结束自动 Finish。
func (p *Panel) startBatch(kind, label string, total int, run func(t *batchTask)) (string, error) {
	t, id, err := p.batch.Start(kind, label, total)
	if err != nil {
		return "", err
	}
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				t.Inc(batchResult{OK: false, Message: fmt.Sprintf("内部错误: %v", rec)})
			}
			t.Finish()
		}()
		run(t)
	}()
	return id, nil
}

// batchFn 单账号批量函数签名。
type batchFn func(a *auth.Auth, st pool.Status) batchResult

// batchConcurrency 签到/提现/领取/兑换等批量操作的账号级并发上限
// （账户侧单次 ~0.2-0.5s；全账号串行需要数分钟，并发 8 可压到十几秒）。
const batchConcurrency = 8

// runBatchAsync 通用批量执行器：对池中所有账号并发执行 fn，逐账号更新进度。
func (p *Panel) runBatchAsync(w http.ResponseWriter, kind, label string, fn batchFn) {
	uidList := p.cfg.Pool.List()
	id, err := p.startBatch(kind, label, len(uidList), func(t *batchTask) {
		sem := make(chan struct{}, batchConcurrency)
		var wg sync.WaitGroup
		for _, st := range uidList {
			a := p.cfg.Pool.AuthByUID(st.UID)
			if a == nil {
				t.Inc(batchResult{UID: st.UID, OK: false, Message: "账号不存在"})
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(a *auth.Auth, st pool.Status) {
				defer wg.Done()
				defer func() { <-sem }()
				var r batchResult
				defer func() {
					if rec := recover(); rec != nil {
						r = batchResult{UID: st.UID, Nickname: st.Nickname, OK: false, Message: fmt.Sprintf("内部错误: %v", rec)}
					}
					t.Inc(r)
				}()
				r = fn(a, st)
				r.UID = st.UID
				r.Nickname = st.Nickname
			}(a, st)
		}
		wg.Wait()
		p.invalidateInviteCache()
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"busy": true, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task_id": id, "total": len(uidList), "kind": kind})
}

// balanceAllAsync 批量刷新余额（进度版）：并发刷新各账号余额并逐条 Inc，整批结束后统一失效看板缓存。
//
// 并发（而非旧版的串行 + 账号间 1~2s 停顿）：单账号余额接口实测约 0.15s，99 个账号在
// 并发 4 下十来秒即可完成；串行等待（98×1~2s≈2~3 分钟）才是「刷新全部余额」慢的根因。
// 与验活/模型探测同一并发量级，账户侧 GET 请求压力与上游风控无本质区别。
func (p *Panel) balanceAllAsync(w http.ResponseWriter, r *http.Request) {
	uidList := p.cfg.Pool.List()
	id, err := p.startBatch("balance", "刷新全部余额", len(uidList), func(t *batchTask) {
		sem := make(chan struct{}, balanceBulkConcurrency)
		var wg sync.WaitGroup
		for _, st := range uidList {
			a := p.cfg.Pool.AuthByUID(st.UID)
			if a == nil {
				t.Inc(batchResult{UID: st.UID, OK: false, Message: "账号不存在"})
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(a *auth.Auth, st pool.Status) {
				defer wg.Done()
				defer func() { <-sem }()
				b, err := p.refreshBalanceBulk(a)
				if err != nil {
					t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: false, Message: publicErr(err)})
					return
				}
				usable := b.APIUsableBalance()
				alert := b != nil && b.BalanceThreshold > 0 && usable < b.BalanceThreshold
				msg := "已刷新"
				if alert {
					msg = "已刷新（余额低于阈值）"
				}
				if b != nil {
					msg = fmt.Sprintf("API 可用 ¥%.2f（阈值 ¥%.2f）", usable, b.BalanceThreshold)
				}
				t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: true, Message: msg})
			}(a, st)
		}
		wg.Wait()
		if p.cfg.Pool != nil {
			_ = p.cfg.Pool.SaveBalances()
		}
		// 注意：不要在这里失效 dashCache（billing_board 看板：本月/今日费用，与余额无关）；
		// 失效会让余额页刷新后紧接着重拉 222 账号看板（旧并发 4 时 25 秒）。
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"busy": true, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task_id": id, "total": len(uidList), "kind": "balance"})
}
