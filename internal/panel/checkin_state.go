package panel

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/safefile"
)

// checkinDaily 当天签到 / 提现 / 奖励金兑换进度，批量操作据此直接跳过已处理账号（不再打上游）：
//   - checkedIn：今日已签到（签到成功 / welfare 观测到 todayCheckedIn）；
//   - withdrawn：今日已提现或确认无可提现 Token（提现成功 / welfare 观测到 tokenBalance<=0）；
//   - exchanged：今日已兑换奖励金或确认无可兑换奖励金（兑换成功 / 邀请汇总观测到 currentReward<=0）。
//
// 有新 Token 入账（签到成功、领取任务成功、welfare 查到 tokenBalance>0）时清除 withdrawn；
// 有新奖励金（邀请汇总 currentReward>0）时清除 exchanged。
// 跨天自动清空；持久化到 state.json 同目录 checkin_state.json（stateFile 为空则仅内存）。
type checkinDaily struct {
	mu        sync.Mutex
	fp        string
	day       string
	checkedIn map[string]bool
	withdrawn map[string]bool
	exchanged map[string]bool
}

type checkinDailyFile struct {
	Day       string   `json:"day"`
	CheckedIn []string `json:"checked_in,omitempty"`
	Withdrawn []string `json:"withdrawn,omitempty"`
	Exchanged []string `json:"exchanged,omitempty"`
}

func todayKey() string { return time.Now().Format("2006-01-02") }

func newCheckinDaily(stateFile string) *checkinDaily {
	c := &checkinDaily{checkedIn: map[string]bool{}, withdrawn: map[string]bool{}, exchanged: map[string]bool{}}
	if stateFile != "" {
		dir := filepath.Dir(stateFile)
		if dir == "" || dir == "." {
			c.fp = "checkin_state.json"
		} else {
			c.fp = filepath.Join(dir, "checkin_state.json")
		}
	}
	c.load()
	return c
}

func (c *checkinDaily) load() {
	if c.fp == "" {
		return
	}
	raw, err := safefile.Read(c.fp, nil)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("WARN: 读取签到状态失败 %s: %v", c.fp, err)
		}
		return
	}
	if len(raw) == 0 {
		return
	}
	var f checkinDailyFile
	if err := json.Unmarshal(raw, &f); err != nil {
		log.Printf("WARN: 解析签到状态失败 %s: %v", c.fp, err)
		return
	}
	if f.Day != todayKey() {
		return
	}
	for _, uid := range f.CheckedIn {
		if uid != "" {
			c.checkedIn[uid] = true
		}
	}
	for _, uid := range f.Withdrawn {
		if uid != "" {
			c.withdrawn[uid] = true
		}
	}
	for _, uid := range f.Exchanged {
		if uid != "" {
			c.exchanged[uid] = true
		}
	}
	c.day = f.Day
}

// rollLocked 跨天清空（调用方持锁）。
func (c *checkinDaily) rollLocked() {
	day := todayKey()
	if c.day == day {
		return
	}
	c.day = day
	c.checkedIn = map[string]bool{}
	c.withdrawn = map[string]bool{}
	c.exchanged = map[string]bool{}
}

func (c *checkinDaily) saveLocked() {
	if c.fp == "" {
		return
	}
	f := checkinDailyFile{Day: c.day}
	for uid := range c.checkedIn {
		f.CheckedIn = append(f.CheckedIn, uid)
	}
	for uid := range c.withdrawn {
		f.Withdrawn = append(f.Withdrawn, uid)
	}
	for uid := range c.exchanged {
		f.Exchanged = append(f.Exchanged, uid)
	}
	b, err := json.Marshal(f)
	if err != nil {
		return
	}
	if err := safefile.WriteKeep(c.fp, b, 0o600); err != nil {
		log.Printf("WARN: 保存签到状态失败 %s: %v", c.fp, err)
	}
}

func (c *checkinDaily) IsCheckedIn(uid string) bool {
	if uid == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	return c.checkedIn[uid]
}

func (c *checkinDaily) IsWithdrawn(uid string) bool {
	if uid == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	return c.withdrawn[uid]
}

// MarkCheckedIn 标记今日已签到；签到会带来新 Token，同时清除「已提现」标记。
func (c *checkinDaily) MarkCheckedIn(uid string) {
	if uid == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	changed := false
	if !c.checkedIn[uid] {
		c.checkedIn[uid] = true
		changed = true
	}
	if c.withdrawn[uid] {
		delete(c.withdrawn, uid)
		changed = true
	}
	if changed {
		c.saveLocked()
	}
}

// MarkWithdrawn 标记今日已提现（或确认无可提现 Token）。
func (c *checkinDaily) MarkWithdrawn(uid string) {
	if uid == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	if c.withdrawn[uid] {
		return
	}
	c.withdrawn[uid] = true
	c.saveLocked()
}

// ClearWithdrawn 清除「已提现」标记（有新 Token 入账：领取任务奖励等）。
func (c *checkinDaily) ClearWithdrawn(uid string) {
	if uid == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	if !c.withdrawn[uid] {
		return
	}
	delete(c.withdrawn, uid)
	c.saveLocked()
}

// Observe 批量写入 welfare / 邀请汇总观测结果（fetchInviteAll 用，只落盘一次）。
//   - checkedIn：todayCheckedIn=true 的账号；
//   - tokenPositive：tokenBalance>0（清除 withdrawn）；
//   - tokenEmpty：tokenBalance<=0（标记 withdrawn）；
//   - rewardPositive：currentReward>0（清除 exchanged）；
//   - rewardEmpty：currentReward<=0（标记 exchanged）。
func (c *checkinDaily) Observe(checkedIn, tokenPositive, tokenEmpty, rewardPositive, rewardEmpty []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	changed := false
	for _, uid := range checkedIn {
		if uid == "" {
			continue
		}
		if !c.checkedIn[uid] {
			c.checkedIn[uid] = true
			changed = true
		}
		if c.withdrawn[uid] {
			delete(c.withdrawn, uid)
			changed = true
		}
	}
	for _, uid := range tokenPositive {
		if uid != "" && c.withdrawn[uid] {
			delete(c.withdrawn, uid)
			changed = true
		}
	}
	for _, uid := range tokenEmpty {
		if uid != "" && !c.withdrawn[uid] {
			c.withdrawn[uid] = true
			changed = true
		}
	}
	for _, uid := range rewardPositive {
		if uid != "" && c.exchanged[uid] {
			delete(c.exchanged, uid)
			changed = true
		}
	}
	for _, uid := range rewardEmpty {
		if uid != "" && !c.exchanged[uid] {
			c.exchanged[uid] = true
			changed = true
		}
	}
	if changed {
		c.saveLocked()
	}
}

// IsExchanged 今日已兑换或确认无可兑换奖励金。
func (c *checkinDaily) IsExchanged(uid string) bool {
	if uid == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	return c.exchanged[uid]
}

// MarkExchanged 标记今日已兑换（或确认无可兑换奖励金）。
func (c *checkinDaily) MarkExchanged(uid string) {
	if uid == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	if c.exchanged[uid] {
		return
	}
	c.exchanged[uid] = true
	c.saveLocked()
}

// ClearExchanged 清除「已兑换」标记（有新的奖励金可兑换）。
func (c *checkinDaily) ClearExchanged(uid string) {
	if uid == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rollLocked()
	if !c.exchanged[uid] {
		return
	}
	delete(c.exchanged, uid)
	c.saveLocked()
}
