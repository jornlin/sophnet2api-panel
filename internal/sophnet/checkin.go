// checkin.go 签到领 Token 与奖励金兑换（账户侧 /api/sys/checkin/*、/api/sys/user/exchange）。
//
// 接口（账户侧会话 token 鉴权，来自官方前端 welfare 页）：
//   - GET  /api/sys/checkin/welfare            签到状态 + 本月日历 + 每日任务 + Token 汇总
//   - POST /api/sys/checkin/do                 签到
//   - POST /api/sys/checkin/task/claim?taskKey= 领取任务奖励
//   - POST /api/sys/checkin/token/withdraw     Token 提现到余额
//   - GET  /api/sys/checkin/token/transactions Token 流水（分页）
//   - POST /api/sys/user/exchange              奖励金兑换（到余额 / 充值卡）
package sophnet

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// CheckinWelfare 签到福利聚合。
type CheckinWelfare struct {
	CheckIn      CheckInState `json:"checkIn"`
	DailyTasks   DailyTasks   `json:"dailyTasks"`
	TokenSummary TokenSummary `json:"tokenSummary"`
}

type CheckInState struct {
	TokenBalance          int64         `json:"tokenBalance"`
	TotalEarned           int64         `json:"totalEarned"`
	TotalWithdrawn        int64         `json:"totalWithdrawn"`
	TodayCheckedIn        bool          `json:"todayCheckedIn"`
	CurrentContinuousDays int           `json:"currentContinuousDays"`
	TotalCheckInDays      int           `json:"totalCheckInDays"`
	LastCheckInDate       string        `json:"lastCheckInDate"`
	TodayPotentialReward  TodayReward   `json:"todayPotentialReward"`
	NextMilestone         *Milestone    `json:"nextMilestone"`
	MonthlyCalendar       []CalendarDay `json:"monthlyCalendar"`
}

type TodayReward struct {
	DailyReward     int64  `json:"dailyReward"`
	MilestoneReward int64  `json:"milestoneReward"`
	TotalReward     int64  `json:"totalReward"`
	MilestoneDesc   string `json:"milestoneDesc"`
}

type Milestone struct {
	Days          int   `json:"days"`
	Reward        int64 `json:"reward"`
	RemainingDays int   `json:"remainingDays"`
}

type CalendarDay struct {
	Date      string `json:"date"`
	CheckedIn bool   `json:"checkedIn"`
	Reward    *int64 `json:"reward"`
}

type DailyTasks struct {
	Tasks []DailyTask `json:"tasks"`
}

type DailyTask struct {
	TaskKey         string `json:"taskKey"`
	TaskName        string `json:"taskName"`
	TaskType        string `json:"taskType"`
	Threshold       int    `json:"threshold"`
	CurrentProgress int    `json:"currentProgress"`
	Completed       bool   `json:"completed"`
	Rewarded        bool   `json:"rewarded"`
	RewardTokens    int64  `json:"rewardTokens"`
}

type TokenSummary struct {
	Balance        int64 `json:"balance"`
	TotalEarned    int64 `json:"totalEarned"`
	TotalWithdrawn int64 `json:"totalWithdrawn"`
}

// CheckinTxn Token 流水一行。
type CheckinTxn struct {
	Amount       int64  `json:"amount"`
	BalanceAfter int64  `json:"balance_after"`
	Type         string `json:"type"`
	SourceKey    string `json:"source_key"`
	Description  string `json:"description"`
	CreatedAt    string `json:"created_at"`
}

// CheckinTxnPage 流水分页。
type CheckinTxnPage struct {
	Content       []CheckinTxn `json:"content"`
	TotalElements int          `json:"total_elements"`
	TotalPages    int          `json:"total_pages"`
	PageSize      int          `json:"page_size"`
	PageNumber    int          `json:"page_number"`
}

// CheckinWelfareOf 拉签到福利数据。
func (c *Client) CheckinWelfareOf(token string) (*CheckinWelfare, error) {
	obj, st, raw, err := c.accountJSON(http.MethodGet, "/api/sys/checkin/welfare", nil, token)
	if err != nil {
		return nil, err
	}
	if st >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取签到数据失败"}
	}
	out := &CheckinWelfare{}
	if ci, ok := obj["checkIn"].(map[string]any); ok {
		out.CheckIn = CheckInState{
			TokenBalance:          int64(ftext(ci, "tokenBalance")),
			TotalEarned:           int64(ftext(ci, "totalEarned")),
			TotalWithdrawn:        int64(ftext(ci, "totalWithdrawn")),
			TodayCheckedIn:        boolOf(ci, "todayCheckedIn"),
			CurrentContinuousDays: int(ftext(ci, "currentContinuousDays")),
			TotalCheckInDays:      int(ftext(ci, "totalCheckInDays")),
			LastCheckInDate:       text(ci, "lastCheckInDate"),
		}
		if tr, ok := ci["todayPotentialReward"].(map[string]any); ok {
			out.CheckIn.TodayPotentialReward = TodayReward{
				DailyReward:     int64(ftext(tr, "dailyReward")),
				MilestoneReward: int64(ftext(tr, "milestoneReward")),
				TotalReward:     int64(ftext(tr, "totalReward")),
				MilestoneDesc:   text(tr, "milestoneDesc"),
			}
		}
		if nm, ok := ci["nextMilestone"].(map[string]any); ok && nm != nil {
			out.CheckIn.NextMilestone = &Milestone{
				Days:          int(ftext(nm, "days")),
				Reward:        int64(ftext(nm, "reward")),
				RemainingDays: int(ftext(nm, "remainingDays")),
			}
		}
		if arr, ok := ci["monthlyCalendar"].([]any); ok {
			for _, v := range arr {
				m, ok := v.(map[string]any)
				if !ok {
					continue
				}
				cd := CalendarDay{Date: text(m, "date"), CheckedIn: boolOf(m, "checkedIn")}
				if rv, ok := m["reward"]; ok && rv != nil {
					if fv, ok := asFloat(rv); ok {
						rv64 := int64(fv)
						cd.Reward = &rv64
					}
				}
				out.CheckIn.MonthlyCalendar = append(out.CheckIn.MonthlyCalendar, cd)
			}
		}
	}
	if dt, ok := obj["dailyTasks"].(map[string]any); ok {
		for _, m := range arrayOf(dt["tasks"]) {
			out.DailyTasks.Tasks = append(out.DailyTasks.Tasks, DailyTask{
				TaskKey:         text(m, "taskKey"),
				TaskName:        text(m, "taskName"),
				TaskType:        text(m, "taskType"),
				Threshold:       int(ftext(m, "threshold")),
				CurrentProgress: int(ftext(m, "currentProgress")),
				Completed:       boolOf(m, "completed"),
				Rewarded:        boolOf(m, "rewarded"),
				RewardTokens:    int64(ftext(m, "rewardTokens")),
			})
		}
	}
	if ts, ok := obj["tokenSummary"].(map[string]any); ok {
		out.TokenSummary = TokenSummary{
			Balance:        int64(ftext(ts, "balance")),
			TotalEarned:    int64(ftext(ts, "totalEarned")),
			TotalWithdrawn: int64(ftext(ts, "totalWithdrawn")),
		}
	}
	return out, nil
}

// CheckinDo 今日签到。返回上游 result（可能带奖励信息）。
func (c *Client) CheckinDo(token string) (map[string]any, error) {
	return c.checkinPost(token, "/api/sys/checkin/do", nil)
}

// CheckinTaskClaim 领取每日任务奖励。
func (c *Client) CheckinTaskClaim(token, taskKey string) (map[string]any, error) {
	if strings.TrimSpace(taskKey) == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少 taskKey"}
	}
	return c.checkinPost(token, "/api/sys/checkin/task/claim?taskKey="+url.QueryEscape(taskKey), nil)
}

// CheckinWithdraw Token 提现到余额。
func (c *Client) CheckinWithdraw(token string) (map[string]any, error) {
	return c.checkinPost(token, "/api/sys/checkin/token/withdraw", nil)
}

func (c *Client) checkinPost(token, path string, body []byte) (map[string]any, error) {
	obj, st, raw, err := c.accountJSON(http.MethodPost, path, body, token)
	if err != nil {
		return nil, err
	}
	if st >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "操作失败"}
	}
	return obj, nil
}

// CheckinTransactionsOf 拉 Token 流水（page 从 0 开始）。
func (c *Client) CheckinTransactionsOf(token string, page, size int) (*CheckinTxnPage, error) {
	if page < 0 {
		page = 0
	}
	if size <= 0 {
		size = 20
	}
	obj, st, raw, err := c.accountJSON(http.MethodGet,
		"/api/sys/checkin/token/transactions?page="+strconv.Itoa(page)+"&size="+strconv.Itoa(size), nil, token)
	if err != nil {
		return nil, err
	}
	if st >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取 Token 流水失败"}
	}
	pg := &CheckinTxnPage{
		TotalElements: int(ftext(obj, "totalElements")),
		TotalPages:    int(ftext(obj, "totalPages")),
	}
	if p, ok := obj["pageable"].(map[string]any); ok {
		pg.PageSize = int(ftext(p, "pageSize"))
		pg.PageNumber = int(ftext(p, "pageNumber"))
	}
	if arr, ok := obj["content"].([]any); ok {
		for _, v := range arr {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			pg.Content = append(pg.Content, CheckinTxn{
				Amount:       int64(ftext(m, "amount")),
				BalanceAfter: int64(ftext(m, "balanceAfter")),
				Type:         text(m, "type"),
				SourceKey:    text(m, "sourceKey"),
				Description:  text(m, "description"),
				CreatedAt:    text(m, "createdAt"),
			})
		}
	}
	return pg, nil
}

// RewardExchange 奖励金兑换：exchangeType 为 "exchange-to-balance"（换到账号余额）或
// "exchange-to-prepaid-card"（换充值卡）。orgID 由账号组织上下文带出。
func (c *Client) RewardExchange(token, orgID string, amount float64, exchangeType string) (map[string]any, error) {
	if exchangeType != "exchange-to-balance" && exchangeType != "exchange-to-prepaid-card" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "不支持的兑换类型"}
	}
	if amount <= 0 {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "兑换金额必须大于 0"}
	}
	body, _ := json.Marshal(map[string]any{
		"orgId":          orgID,
		"exchangeAmount": amount,
		"exchangeType":   exchangeType,
	})
	obj, st, raw, err := c.accountJSON(http.MethodPost, "/api/sys/user/exchange", body, token)
	if err != nil {
		return nil, err
	}
	if st >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "兑换失败"}
	}
	return obj, nil
}

func boolOf(m map[string]any, key string) bool {
	if v, ok := m[key].(bool); ok {
		return v
	}
	return false
}

// arrayOf 把 []any 转成 []map[string]any（跳过非对象项）。
func arrayOf(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
