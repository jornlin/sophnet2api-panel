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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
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
	Email        string `json:"email,omitempty"`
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
	// APIKey 是网关当前在用的账户 API Key（scak- 前缀），推理出站用它。
	APIKey string `json:"api_key,omitempty"`
	// APIKeys 保存该账号历次创建/绑定的全部 Key 明文（不含 APIKey，去重），
	// 每把都能查看/复制/切换回网关；api_key 只是其中「当前在用」的那把。
	APIKeys []string `json:"api_keys,omitempty"`
	// Password 可选：用户选择在此保存账号登录密码（明文，仅本地面板查看/使用）。
	// 空 = 未保存。
	Password string `json:"password,omitempty"`
	// PasswordSetAt 最近一次通过面板「首次设置/修改密码」成功的时间（RFC3339）；空 = 未记录。
	PasswordSetAt string `json:"password_set_at,omitempty"`
	// CreatedAt 账号首次入库时间（面板落盘时写入；没有上游「注册时间」来源）。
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

// PasswordValue 返回已保存的账号登录密码（读锁快照）。
func (a *Auth) PasswordValue() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.Password
}

// SetPassword 保存/清除账号登录密码（空串 = 清除）。
func (a *Auth) SetPassword(pw string) {
	a.mu.Lock()
	a.Password = strings.TrimSpace(pw)
	a.mu.Unlock()
}

// SetPasswordSetAt 记录密码最近一次设置/修改成功的时间。
func (a *Auth) SetPasswordSetAt(t string) {
	a.mu.Lock()
	a.PasswordSetAt = t
	a.mu.Unlock()
}

// SetAPIKey 写入当前在用的账户 API Key（同时把旧值收进 APIKeys，不再丢明文）。
func (a *Auth) SetAPIKey(key string) {
	key = strings.TrimSpace(key)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.APIKey != "" && a.APIKey != key {
		a.pushKeyLocked(a.APIKey)
	}
	a.APIKey = key
	if key != "" {
		a.pushKeyLocked(key)
	}
}

// pushKeyLocked 追加去重（调用方持写锁）。
func (a *Auth) pushKeyLocked(key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	for _, k := range a.APIKeys {
		if k == key {
			return
		}
	}
	a.APIKeys = append(a.APIKeys, key)
}

// APIKeysSnapshot 返回全部已知 Key 明文（当前在用的 APIKey 排在最前，去重）。
func (a *Auth) APIKeysSnapshot() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]string, 0, len(a.APIKeys)+1)
	if a.APIKey != "" {
		out = append(out, a.APIKey)
	}
	for _, k := range a.APIKeys {
		if k != "" && k != a.APIKey {
			out = append(out, k)
		}
	}
	return out
}

// UseAPIKey 把某把本地保存的 Key 设为网关在用的（旧值保留在 APIKeys）。
func (a *Auth) UseAPIKey(key string) bool {
	key = strings.TrimSpace(key)
	a.mu.Lock()
	defer a.mu.Unlock()
	found := false
	for _, k := range a.APIKeys {
		if k == key {
			found = true
			break
		}
	}
	if !found && key != a.APIKey {
		return false
	}
	if key == "" {
		a.APIKey = ""
		return true
	}
	if a.APIKey != "" && a.APIKey != key {
		a.pushKeyLocked(a.APIKey)
	}
	a.APIKey = key
	return true
}

// RemoveAPIKey 删除本地保存的一把 Key（不删上游）；若它是当前在用的，则清空 APIKey。
func (a *Auth) RemoveAPIKey(key string) bool {
	key = strings.TrimSpace(key)
	a.mu.Lock()
	defer a.mu.Unlock()
	removed := false
	kept := a.APIKeys[:0]
	for _, k := range a.APIKeys {
		if k == key {
			removed = true
			continue
		}
		kept = append(kept, k)
	}
	a.APIKeys = kept
	if a.APIKey == key {
		a.APIKey = ""
		removed = true
	}
	return removed
}

// SetProfile 用用户中心资料回填账号展示字段（昵称/手机号/邮箱，非空才覆盖）。
func (a *Auth) SetProfile(name, phone, email string) bool {
	name, phone, email = strings.TrimSpace(name), strings.TrimSpace(phone), strings.TrimSpace(email)
	a.mu.Lock()
	defer a.mu.Unlock()
	changed := false
	if name != "" && a.Nickname != name {
		a.Nickname = name
		changed = true
	}
	if phone != "" && a.Phone != phone {
		a.Phone = phone
		changed = true
	}
	if email != "" && a.Email != email {
		a.Email = email
		changed = true
	}
	return changed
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
	// map/切片浅拷贝：避免外部拿到内部引用后并发写。
	if a.UserInfo != nil {
		d.UserInfo = make(map[string]any, len(a.UserInfo))
		for k, v := range a.UserInfo {
			d.UserInfo[k] = v
		}
	}
	if len(a.APIKeys) > 0 {
		d.APIKeys = append([]string(nil), a.APIKeys...)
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
		AccessToken2   string         `json:"accessToken"`
		RefreshToken   string         `json:"refreshToken"`
		RefreshToken2  string         `json:"refresh_token"`
		Expires        any            `json:"expires"`
		ExpiresAt      any            `json:"expires_at"`
		RefreshExpires any            `json:"refreshExpires"`
		UID            any            `json:"uid"`
		UserID         any            `json:"user_id"`
		UserID2        any            `json:"userId"`
		Nickname       string         `json:"nickname"`
		Name           string         `json:"name"`
		Username       string         `json:"username"`
		Phone          string         `json:"phone"`
		OrgID          string         `json:"org_id"`
		OrgUUID        string         `json:"org_uuid"`
		ProjectID      string         `json:"project_id"`
		ProjectUUID    string         `json:"project_uuid"`
		UserInfo       map[string]any `json:"userInfo"`
		APIKey         string         `json:"api_key"`
		APIKeys        []string       `json:"api_keys"`
		Password       string         `json:"password"`
		PasswordSetAt  string         `json:"password_set_at"`
		CreatedAt      string         `json:"created_at"`
		LastRefresh    string         `json:"last_refresh"`
		Note           string         `json:"note"`
		// p 是浏览器 localStorage 形如 {u, uid, p:{accessToken,...}, t} 的嵌套凭证。
		P struct {
			AccessToken    string `json:"accessToken"`
			RefreshToken   string `json:"refreshToken"`
			Expires        any    `json:"expires"`
			RefreshExpires any    `json:"refreshExpires"`
			Username       string `json:"username"`
			Nickname       string `json:"nickname"`
			UserID         any    `json:"userId"`
			UID            any    `json:"uid"`
		} `json:"p"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("解析账号 JSON: %w", err)
	}
	token := stripBearer(firstNonEmpty(in.Token, in.AccessToken, in.AccessToken2, in.P.AccessToken))
	refresh := stripBearer(firstNonEmpty(in.RefreshToken, in.RefreshToken2, in.P.RefreshToken))
	// 允许只有 refreshToken 的格式（浏览器存储的裸对象）：导入后由调用方续期换 token。
	if token == "" && refresh == "" {
		return nil, errors.New("缺少 token（或 refreshToken）")
	}
	uid := firstNonEmpty(anyStr(in.UID), anyStr(in.UserID), anyStr(in.UserID2), anyStr(in.P.UID), anyStr(in.P.UserID), userInfoID(in.UserInfo))
	nick := firstNonEmpty(in.Nickname, in.Name, in.Username, userInfoStr(in.UserInfo, "name"))
	if nick == "" {
		nick = firstNonEmpty(in.P.Nickname, in.P.Username)
	}
	// 导入数据的 nickname 可能是 UTF-8 被按 Latin-1 解码的乱码（如「ç\x94¨æ\x88·6629」），
	// 或干脆缺失：用 JWT 里的 name 声明兜底（token 本身就是 UTF-8 JSON，权威且不受导入方转码影响）。
	if nick == "" || Mojibake(nick) != "" {
		if jn := JWTName(token); jn != "" {
			nick = jn
		} else if fixed := Mojibake(nick); fixed != "" {
			nick = fixed
		}
	}
	if len(token) > MaxTokenLength {
		return nil, errors.New("token 过长")
	}
	expVal := in.Expires
	if expVal == nil {
		expVal = in.P.Expires
	}
	rexpVal := in.RefreshExpires
	if rexpVal == nil {
		rexpVal = in.P.RefreshExpires
	}
	exp := stringifyTime(expVal, in.ExpiresAt)
	rexp := stringifyTime(rexpVal, nil)

	a := &Auth{Data: Data{
		UID:            uid,
		Nickname:       nick,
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
		APIKeys:        in.APIKeys,
		Password:       strings.TrimSpace(in.Password),
		PasswordSetAt:  in.PasswordSetAt,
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

// anyStr 把 JSON 任意值（字符串/数字）转成字符串；nil 返回空串。
func anyStr(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case json.Number:
		return x.String()
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	}
	return ""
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
		// 老账号文件没有 created_at：用文件 mtime 补齐并回写，之后不再变动。
		// 历史导入数据里的 Latin-1 乱码昵称：Parse 已在内存里还原，这里按原始 JSON 判断并写回。
		rewrite := false
		if strings.TrimSpace(a.CreatedAt) == "" {
			if fi, err := os.Stat(path); err == nil {
				a.CreatedAt = fi.ModTime().Format(time.RFC3339)
				rewrite = true
			}
		}
		var rawNick struct {
			Nickname string `json:"nickname"`
		}
		if json.Unmarshal(raw, &rawNick) == nil && Mojibake(rawNick.Nickname) != "" {
			rewrite = true
		}
		if rewrite {
			_ = a.SaveAtomic()
		}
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

// JWTName 从 JWT 的 name 声明解出昵称；不可解返回空。
func JWTName(token string) string {
	claims := jwtClaims(token)
	if claims == nil {
		return ""
	}
	raw, ok := claims["name"]
	if !ok {
		return ""
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

// Mojibake 尝试把「UTF-8 字节被按 Latin-1 解码」的乱码（如「ç\x94¨æ\x88·6629」）还原成原文；
// 不是这种乱码或无法还原时返回空串（正常昵称不能被误伤，所以这里只做可逆校验）。
// 纯 ASCII 串按 Latin-1 反转仍是它自己，不算乱码：要求反转后至少含一个非 ASCII 字符。
func Mojibake(s string) string {
	if s == "" {
		return ""
	}
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			return ""
		}
		b = append(b, byte(r))
	}
	if !utf8.Valid(b) {
		return ""
	}
	for _, r := range b {
		if r >= 0x80 {
			return string(b)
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
