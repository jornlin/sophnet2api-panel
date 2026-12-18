// invite.go 账号邀请与福利（账户侧 /api/sys/user/invite/*）。
//
// 接口（账户侧会话 token 鉴权，实测 200）：
//   - GET /api/sys/user/invite/code            我的邀请码（inviteCode + inviteUrl）
//   - GET /api/sys/user/invite/statistics/info 邀请统计（推荐人数/充值人数/奖励金）
//   - GET /api/sys/user/invite/list            邀请记录（分页）
package sophnet

import (
	"net/http"
	"strconv"
)

// InviteInfo 邀请概览（合并 code + statistics + 两个分页列表）。
type InviteInfo struct {
	InviteCode        string         `json:"invite_code"`
	InviteURL         string         `json:"invite_url"`
	TotalInviteCount  int            `json:"total_invite_count"`
	MonthInviteCount  int            `json:"month_invite_count"`
	RechargeCount     int            `json:"recharge_count"`
	TotalRewardAmount float64        `json:"total_reward_amount"`   // 累计奖励金（元）
	CurrentRewardAmt  float64        `json:"current_reward_amount"` // 当前可兑换奖励金（元）
	Records           []InviteRecord `json:"records"`
	RecordTotal       int            `json:"record_total"`
	RecordsPage       int            `json:"records_page"`
	RecordsSize       int            `json:"records_size"`
	Cards             []PrepaidCard  `json:"cards"`
	CardTotal         int            `json:"card_total"`
	CardPage          int            `json:"card_page"`
	CardSize          int            `json:"card_size"`
}

// InviteRecord 邀请记录一行（字段名来自官方前端 welfare.js 的表格列）。
type InviteRecord struct {
	CreatedAt          string  `json:"created_at"`
	RechargeStatus     string  `json:"recharge_status"`
	PhoneNumber        string  `json:"phone_number"`
	Email              string  `json:"email"`
	RechargeAmount     float64 `json:"recharge_amount"`
	InviteRewardAmount float64 `json:"invite_reward_amount"`
}

// PrepaidCard 充值卡一行。
type PrepaidCard struct {
	CreatedAt     string  `json:"created_at"`
	ConsumeStatus string  `json:"consume_status"`
	Denomination  float64 `json:"denomination"`
	CardKey       string  `json:"card_key"` // 官方列表给打码值（前 2 后 2）
}

// InviteSummaryOf 只拉邀请码 + 统计（汇总列表用，不拉邀请记录/充值卡分页，少 2 个上游请求）。
func (c *Client) InviteSummaryOf(token string) (*InviteInfo, error) {
	info := &InviteInfo{}
	if obj, st, raw, err := c.accountJSON(http.MethodGet, "/api/sys/user/invite/code", nil, token); err == nil && st < 400 && obj != nil {
		info.InviteCode = text(obj, "inviteCode")
		info.InviteURL = text(obj, "inviteUrl")
	} else if err != nil {
		return nil, err
	} else if st >= 400 {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取邀请码失败"}
	}
	if obj, st, raw, err := c.accountJSON(http.MethodGet, "/api/sys/user/invite/statistics/info", nil, token); err == nil && st < 400 && obj != nil {
		info.TotalInviteCount = int(ftext(obj, "totalInviteCount"))
		info.MonthInviteCount = int(ftext(obj, "monthInviteCount"))
		info.RechargeCount = int(ftext(obj, "rechargeCount"))
		info.TotalRewardAmount = ftext(obj, "totalInviteRewardAmount")
		info.CurrentRewardAmt = ftext(obj, "currentInviteRewardAmount")
	} else if err != nil {
		return nil, err
	} else if st >= 400 {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取邀请统计失败"}
	}
	return info, nil
}

// InviteInfoOf 拉账号的邀请概览 + 记录 + 充值卡（pageNum/pageSize 用于两个分页列表）。
func (c *Client) InviteInfoOf(token string, pageNum, pageSize int) (*InviteInfo, error) {
	info := &InviteInfo{Records: []InviteRecord{}, Cards: []PrepaidCard{}}
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	// 邀请码
	if obj, st, raw, err := c.accountJSON(http.MethodGet, "/api/sys/user/invite/code", nil, token); err == nil && st < 400 && obj != nil {
		info.InviteCode = text(obj, "inviteCode")
		info.InviteURL = text(obj, "inviteUrl")
	} else if err != nil {
		return nil, err
	} else if st >= 400 {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取邀请码失败"}
	}

	// 统计
	if obj, st, raw, err := c.accountJSON(http.MethodGet, "/api/sys/user/invite/statistics/info", nil, token); err == nil && st < 400 && obj != nil {
		info.TotalInviteCount = int(ftext(obj, "totalInviteCount"))
		info.MonthInviteCount = int(ftext(obj, "monthInviteCount"))
		info.RechargeCount = int(ftext(obj, "rechargeCount"))
		info.TotalRewardAmount = ftext(obj, "totalInviteRewardAmount")
		info.CurrentRewardAmt = ftext(obj, "currentInviteRewardAmount")
	} else if err != nil {
		return nil, err
	} else if st >= 400 {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取邀请统计失败"}
	}

	// 邀请记录（分页）
	q := "/api/sys/user/invite/list?pageNum=" + strconv.Itoa(pageNum) + "&pageSize=" + strconv.Itoa(pageSize)
	if obj, st, raw, err := c.accountJSON(http.MethodGet, q, nil, token); err == nil && st < 400 && obj != nil {
		info.RecordTotal = int(ftext(obj, "total"))
		info.RecordsPage = pageNum
		info.RecordsSize = pageSize
		for _, m := range listOf(obj) {
			info.Records = append(info.Records, InviteRecord{
				CreatedAt:          text(m, "createdAt"),
				RechargeStatus:     text(m, "rechargeStatus"),
				PhoneNumber:        text(m, "phoneNumber"),
				Email:              text(m, "email"),
				RechargeAmount:     ftext(m, "rechargeAmount"),
				InviteRewardAmount: ftext(m, "inviteRewardAmount"),
			})
		}
	} else if st >= 400 && err == nil {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取邀请记录失败"}
	}

	// 充值卡（分页）
	q2 := "/api/sys/user/prepaid-card/list?pageNum=" + strconv.Itoa(pageNum) + "&pageSize=" + strconv.Itoa(pageSize)
	if obj, st, raw, err := c.accountJSON(http.MethodGet, q2, nil, token); err == nil && st < 400 && obj != nil {
		info.CardTotal = int(ftext(obj, "total"))
		info.CardPage = pageNum
		info.CardSize = pageSize
		for _, m := range listOf(obj) {
			info.Cards = append(info.Cards, PrepaidCard{
				CreatedAt:     text(m, "createdAt"),
				ConsumeStatus: text(m, "consumeStatus"),
				Denomination:  ftext(m, "denomination"),
				CardKey:       text(m, "cardKey"),
			})
		}
	} else if st >= 400 && err == nil {
		return nil, &Error{Kind: Classify(st, string(raw)), Status: st, Msg: "拉取充值卡失败"}
	}
	return info, nil
}
