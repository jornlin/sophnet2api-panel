// Package auth 解析 SophNet 账号凭证：磁盘形态、原子写回与目录扫描。
//
// 一个账号一个 JSON（accounts/<uid>.json，0600），实测字段形态：
//
//	{"token":"eyJ…","refreshToken":"Icy…","expires":"2026-12-17T16:35:50.728+08:00",
//	 "refreshExpires":"2026-12-31T06:35:50.727+00:00",
//	 "uid":"100001","nickname":"测试用户","phone":"13800000000",
//	 "org_id":"200001","org_uuid":"…","project_id":"300001","project_uuid":"…",
//	 "userInfo":{…},"api_key":"scak-…"}
//
// 登录响应形如 {token, expires, refreshToken, refreshExpires, secureMode, userInfo,
// isFirstLogin}。token 是 access JWT，refreshToken 是不透明串（86 字符，非 JWT）；
// 续期（/api/sys/login/refresh）会轮换 refreshToken，所以新票必须落盘（见 SaveAtomic）。
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// tmpSeq 让同一个账号文件的临时名在进程内唯一（见 SaveAtomic）。
var tmpSeq atomic.Uint64

// MaxTokenLength 是 token 字段长度上限。
const MaxTokenLength = 8192

// Auth 归一化后的 SophNet 账号凭证（含自动创建的账户 API Key 引用）。
//
// 并发模型：mu 保护可变字段，写路径（续期/刷新）持写锁整段执行，读路径持读锁取快照。
type Auth struct {
	Data
	mu       sync.RWMutex
	FilePath string `json:"-"`
}

// Data 是可序列化字段（不含锁与路径，避免拷锁）。
//
// 与实测账号文件字段保持一致：token/refreshToken/expires/refreshExpires 为登录响应
// 的原始形状；org_*/project_*/userInfo 为登录后补全的上下文（面板展示与 Key 操作）。
type Data struct {
	UID          string `json:"uid"`
	Nickname     string `json:"nickname,omitempty"`
	Phone        string `json:"phone,omitempty"`
	Token        string `json:"token"`
	RefreshToken string `json:"refreshToken,omitempty"`
	// Expires / RefreshExpires 保持 ISO 8601 字符串原样（实测登录响应就是字符串），
	// 不改成毫秒——避免与上游口径来回转换出错。
	Expires        string `json:"expires,omitempty"`
	RefreshExpires string `json:"refreshExpires,omitempty"`
	OrgID          string `json:"org_id,omitempty"`
	OrgUUID        string `json:"org_uuid,omitempty"`
	ProjectID      string `json:"project_id,omitempty"`
	ProjectUUID    string `json:"project_uuid,omitempty"`
	// UserInfo 登录响应 userInfo 原样保留底（{id,email,name,phoneNumber,
	// loginIdentityType,dualPasswordEnabled}）。按 map 存，避免字段漂移丢数据。
	UserInfo map[string]any `json:"userInfo,omitempty"`
	// APIKey 是自动化流程为该账号创建/复用的账户 Key（scak- 前缀）。可选：
	// 面板/脚本可直接拿它调用模型，不必再经会话换票。
	APIKey string `json:"api_key,omitempty"`
	// Password 可选：用户选择在此保存登录密码（加密存），用于自动重新登录。
	// 空 = 不保存。
	CreatedAt   string `json:"created_at,omitempty"`
	LastRefresh string `json:"last_refresh,omitempty"`
	// Exhausted / Disabled：Key/账号额度或权限异常时的面板标记（不参与登录逻辑）。
	Note string `json:"note,omitempty"`
}

// Lock / Unlock / RLock / RUnlock 供其他包在改写字段期间加锁。
func (a *Auth) Lock()    { a.mu.Lock() }
func (a *Auth) Unlock()  { a.mu.Unlock() }
func (a *Auth) RLock()   { a.mu.RLock() }
func (a *Auth) RUnlock() { a.mu.RUnlock() }

// TokenValue 返回当前 access token 的读锁快照。
func (a *Auth) TokenValue() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Token
}

// RefreshTokenValue 返回当前刷新串的读锁快照。
func (a *Auth) RefreshTokenValue() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.RefreshToken
}

// APIKeyValue 返回当前账户 API Key 的读锁快照。
func (a *Auth) APIKeyValue() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.APIKey
}

// ExpiresValue 返回 access token 到期时刻（解析 ISO 字符串 → Unix 毫秒；0 = 未知）。
func (a *Auth) ExpiresValue() int64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return parseISOMillis(a.Expires)
}

// SetSession 写入登录/续期得到的新凭证（token/refreshToken/expires/refreshExpires）。
func (a *Auth) SetSession(token, refreshToken, expires, refreshExpires string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if token != "" {
		a.Token = token
	}
	if refreshToken != "" {
		a.RefreshToken = refreshToken
	}
	if expires != "" {
		a.Expires = expires
	}
	if refreshExpires != "" {
		a.RefreshExpires = refreshExpires
	}
}

// SetAPIKey 写入账户 API Key。
func (a *Auth) SetAPIKey(key string) {
	a.mu.Lock()
	a.APIKey = strings.TrimSpace(key)
	a.mu.Unlock()
}

// SetContext 写入登录后补全的组织/项目上下文。
func (a *Auth) SetContext(orgID, orgUUID, projectID, projectUUID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if orgID != "" {
		a.OrgID = orgID
	}
	if orgUUID != "" {
		a.OrgUUID = orgUUID
	}
	if projectID != "" {
		a.ProjectID = projectID
	}
	if projectUUID != "" {
		a.ProjectUUID = projectUUID
	}
}

// CanRefresh 是否可自动续期（有 refreshToken）。
func (a *Auth) CanRefresh() bool { return a.RefreshTokenValue() != "" }

// NeedsRefresh 距离 access token 到期不足 within 时返回 true（0/未知 = 视为需要）。
func (a *Auth) NeedsRefresh(within time.Duration) bool {
	return a.needsRefresh(within, time.Now())
}

func (a *Auth) needsRefresh(within time.Duration, now time.Time) bool {
	exp := a.ExpiresValue()
	if exp <= 0 {
		return true
	}
	return now.Add(within).UnixMilli() >= exp
}

// FileNameFor 给出账号文件的规范名。
func FileNameFor(uid string) string {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return "unknown.json"
	}
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '_'
	}, uid)
	return safe + ".json"
}

// SaveAtomic 原子写回（临时文件 + rename，0600）。
// FilePath 为空 = 内存账号（测试/匿名凭证）：直接跳过（不往当前目录写垃圾）。
func (a *Auth) SaveAtomic() error {
	a.mu.Lock()
	path := a.FilePath
	snap := a.snapshotLocked()
	a.mu.Unlock()
	if path == "" {
		return nil
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	tmp := fmt.Sprintf("%s.%d-%d.tmp", path, os.Getpid(), tmpSeq.Add(1))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// snapshotLocked 返回可序列化副本（调用方持锁）。
func (a *Auth) snapshotLocked() Data {
	d := a.Data
	// map 浅拷贝：避免外部拿到内部 map 引用后并发写。
	if a.UserInfo != nil {
		d.UserInfo = make(map[string]any, len(a.UserInfo))
		for k, v := range a.UserInfo {
			d.UserInfo[k] = v
		}
	}
	return d
}

// Snapshot 返回读锁副本。
func (a *Auth) Snapshot() Data {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.snapshotLocked()
}

// Parse 解析一份账号 JSON（面板粘贴 / 磁盘文件 / 登录响应同形）。
//
// 兼容三种命名：token/access_token、refreshToken/refresh_token、
// expires/expires_at（字符串或毫秒数字皆可）。uid 优先显式字段，其次 userInfo.id，
// 最后 token 的 JWT 里解；都没有就用 token 哈希兜底。
func Parse(raw []byte) (*Auth, error) {
	var in struct {
		Token          string         `json:"token"`
		AccessToken    string         `json:"access_token"`
		RefreshToken   string         `json:"refreshToken"`
		RefreshToken2  string         `json:"refresh_token"`
		Expires        any            `json:"expires"`
		ExpiresAt      any            `json:"expires_at"`
		RefreshExpires any            `json:"refreshExpires"`
		UID            string         `json:"uid"`
		UserID         string         `json:"user_id"`
		Nickname       string         `json:"nickname"`
		Name           string         `json:"name"`
		Phone          string         `json:"phone"`
		OrgID          string         `json:"org_id"`
		OrgUUID        string         `json:"org_uuid"`
		ProjectID      string         `json:"project_id"`
		ProjectUUID    string         `json:"project_uuid"`
		UserInfo       map[string]any `json:"userInfo"`
		APIKey         string         `json:"api_key"`
		CreatedAt      string         `json:"created_at"`
		LastRefresh    string         `json:"last_refresh"`
		Note           string         `json:"note"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("解析账号 JSON: %w", err)
	}
	token := stripBearer(firstNonEmpty(in.Token, in.AccessToken))
	if token == "" {
		return nil, errors.New("缺少 token")
	}
	if len(token) > MaxTokenLength {
		return nil, errors.New("token 过长")
	}
	refresh := stripBearer(firstNonEmpty(in.RefreshToken, in.RefreshToken2))
	exp := stringifyTime(in.Expires, in.ExpiresAt)
	rexp := stringifyTime(in.RefreshExpires, nil)

	a := &Auth{Data: Data{
		UID:            firstNonEmpty(in.UID, in.UserID, userInfoID(in.UserInfo)),
		Nickname:       firstNonEmpty(in.Nickname, in.Name, userInfoStr(in.UserInfo, "name")),
		Phone:          firstNonEmpty(in.Phone, userInfoStr(in.UserInfo, "phoneNumber")),
		Token:          token,
		RefreshToken:   refresh,
		Expires:        exp,
		RefreshExpires: rexp,
		OrgID:          in.OrgID,
		OrgUUID:        in.OrgUUID,
		ProjectID:      in.ProjectID,
		ProjectUUID:    in.ProjectUUID,
		UserInfo:       in.UserInfo,
		APIKey:         strings.TrimSpace(in.APIKey),
		CreatedAt:      in.CreatedAt,
		LastRefresh:    in.LastRefresh,
		Note:           in.Note,
	}}
	if a.UID == "" {
		a.UID = JWTUserID(token)
	}
	if a.UID == "" {
		a.UID = "t" + hashTail(firstNonEmpty(refresh, token))
	}
	if a.Nickname == "" {
		a.Nickname = a.UID
	}
	if a.Expires == "" {
		// 没有过期时间：尽量从 JWT exp 还原 ISO（仅当可解析）。
		if exp := JWTExpiry(token); exp > 0 {
			a.Expires = time.UnixMilli(exp).Format(time.RFC3339Nano)
		}
	}
	return a, nil
}

// LoadDir 读目录下所有 *.json 账号（单个坏文件只跳过，不阻塞启动）。
func LoadDir(dir string) ([]*Auth, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]*Auth, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		a, err := Parse(raw)
		if err != nil {
			continue
		}
		a.FilePath = path
		out = append(out, a)
	}
	return out, nil
}

func stripBearer(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 7 && strings.EqualFold(v[:7], "bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return v
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func hashTail(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])[:12]
}

func userInfoID(ui map[string]any) string {
	if ui == nil {
		return ""
	}
	if v, ok := ui["id"]; ok {
		return fmt.Sprintf("%v", v)
	}
	if v, ok := ui["userId"]; ok {
		return fmt.Sprintf("%v", v)
	}
	return ""
}

func userInfoStr(ui map[string]any, key string) string {
	if ui == nil {
		return ""
	}
	if v, ok := ui[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// parseISOMillis 解析 ISO 8601 时间串为 Unix 毫秒；数字/空返回 0。
func parseISOMillis(v string) int64 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

// stringifyTime 把 JSON 里的时间值（ISO 字符串 / 毫秒数 / 秒数）统一成字符串。
func stringifyTime(v, fallback any) string {
	for _, cand := range []any{v, fallback} {
		switch x := cand.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				return s
			}
		case float64:
			ms := int64(x)
			if ms > 0 {
				if ms < 1e12 {
					ms *= 1000
				}
				return time.UnixMilli(ms).Format(time.RFC3339Nano)
			}
		case json.Number:
			if ms, err := x.Int64(); err == nil && ms > 0 {
				if ms < 1e12 {
					ms *= 1000
				}
				return time.UnixMilli(ms).Format(time.RFC3339Nano)
			}
		}
	}
	return ""
}

// JWTExpiry 从 JWT 的 exp 声明解出过期时刻（Unix 毫秒）；不可解返回 0。
func JWTExpiry(token string) int64 {
	claims := jwtClaims(token)
	if claims == nil {
		return 0
	}
	raw, ok := claims["exp"]
	if !ok {
		return 0
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0
	}
	if v <= 0 {
		return 0
	}
	if v < 1e12 {
		v *= 1000
	}
	return int64(v)
}

// JWTUserID 从 JWT 的 userId 声明解出用户标识；不可解返回空。
func JWTUserID(token string) string {
	claims := jwtClaims(token)
	if claims == nil {
		return ""
	}
	for _, k := range []string{"userId", "user_id", "uid", "sub"} {
		if raw, ok := claims[k]; ok {
			var v any
			if err := json.Unmarshal(raw, &v); err == nil && v != nil {
				s := strings.TrimSpace(fmt.Sprintf("%v", v))
				if s != "" && s != "0" {
					return s
				}
			}
		}
	}
	return ""
}

// jwtClaims 解 JWT payload（不验签：只读取声明）。
func jwtClaims(token string) map[string]json.RawMessage {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	payload, err := decodeJWTSegment(parts[1])
	if err != nil {
		return nil
	}
	var claims map[string]json.RawMessage
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil
	}
	return claims
}

// decodeJWTSegment 解 base64url 段（补齐 padding）。
func decodeJWTSegment(seg string) ([]byte, error) {
	seg = strings.TrimRight(seg, "=")
	if m := len(seg) % 4; m != 0 {
		seg += strings.Repeat("=", 4-m)
	}
	return base64URLDecode(seg)
}

// base64URLDecode 解 base64url（无填充）。
func base64URLDecode(seg string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(seg, "="))
}

// NewFileKey 为账号生成稳定的文件键（当 uid 缺失时用于文件名）。
func NewFileKey() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "t" + hashTail(fmt.Sprintf("%d", time.Now().UnixNano()))
	}
	return "t" + hex.EncodeToString(b[:])
}

// 地区常量（SophNet 只有一套模型 id；保留符号供 server 的模型别名/地区逻辑复用）。
const (
	RealmCN     = "cn"
	RealmGlobal = "cn"
	RealmIntl   = "cn"
)

// Realm 返回账号地区（SophNet 单地区）。
func (a *Auth) Realm() string { return RealmCN }
