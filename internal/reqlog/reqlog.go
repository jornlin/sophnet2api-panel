// Package reqlog 记录脱敏的请求级指标与可选 JSONL 归档。
//
// 内存指标有界保存最近 100 条并维护进程级计数；磁盘归档只写请求元数据，
// 不写提示词、响应正文、Authorization 或其它凭证。可选的调用来源（客户端 IP /
// User-Agent，见 Event.ClientIP/UserAgent）由 server 按配置开关决定是否填充。
// 归档队列满时丢弃并计数，不允许日志写盘阻塞模型请求。
package reqlog

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	recentLimit     = 100
	defaultFileMax  = int64(16 << 20)
	defaultQueue    = 1024
	defaultReadMax  = 1000
	archiveFileGlob = "requests-*.jsonl"
)

// NewRequestID 生成不含用户信息的本地请求 ID。
func NewRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return fmt.Sprintf("req-%x", b[:])
	}
	return fmt.Sprintf("req-%d", time.Now().UnixNano())
}

const (
	OutcomeSuccess   = "success"
	OutcomeHTTPError = "http_error"
)

// Config 归档参数。Enabled=false 时仍保留内存指标。
type Config struct {
	Dir           string
	Enabled       bool
	RetentionDays int
	MaxBytes      int64
	FileMaxBytes  int64
	QueueSize     int
}

// Attempt 是一次账号尝试的轨迹（换号重试记录）：哪把号、上游回了什么、耗时多久。
// 只记元数据与截断后的错误原因，不写请求/响应正文或凭证。
type Attempt struct {
	Account string `json:"account,omitempty"`
	// Status 上游 HTTP 状态码；0 = 传输/本地错误，499 = 调用方取消。
	Status int `json:"status,omitempty"`
	// Kind 错误分类（soft_rate / client / server / busy / session_dead / error / canceled…）。
	Kind string `json:"kind,omitempty"`
	Msg  string `json:"msg,omitempty"`
	Ms   int64  `json:"ms,omitempty"`
}

// Event 是一条脱敏请求记录。Account 只保存“昵称(uid8)”标签，不保存完整 UID。
//
// ClientIP / UserAgent 是**调用来源**：面板「运行日志」用它回答"这条请求是谁打进来的"。
// 二者由 server 侧按 logging.request_client_info 开关决定是否填充（关掉即保持空串，
// 归档里不会出现来源字段）——来源信息比 token 计数敏感，运营可自行决定是否落盘。
// 仍然不写提示词、响应正文、Authorization 或其它凭证。
type Event struct {
	Time      time.Time `json:"time"`
	RequestID string    `json:"request_id"`
	Path      string    `json:"path"`
	// Channel 请求通道：sophnet（标准 API）/ sophteam（Sophteam Team 桥）。面板据此区分展示/筛选。
	Channel    string `json:"channel,omitempty"`
	Account    string `json:"account,omitempty"`
	Model      string `json:"model,omitempty"`
	Status     int    `json:"status"`
	OK         bool   `json:"ok"`
	Outcome    string `json:"outcome"`
	DurationMs int64  `json:"duration_ms"`
	TTFBMs     int64  `json:"ttfb_ms,omitempty"`
	// UpTTFBMs 只算上游首字节（不含网关排队/重试）；与 TTFBMs 的差值即网关开销。
	UpTTFBMs int64 `json:"upstream_ttfb_ms,omitempty"`
	Attempts int   `json:"attempts,omitempty"`
	// Trail 逐次尝试轨迹：Attempts>1 时能看出换了几次号、每次失败原因。
	Trail            []Attempt `json:"trail,omitempty"`
	PromptTokens     int64     `json:"prompt_tokens,omitempty"`
	CompletionTokens int64     `json:"completion_tokens,omitempty"`
	TotalTokens      int64     `json:"total_tokens,omitempty"`
	Credit           float64   `json:"credit,omitempty"`
	HasCredit        bool      `json:"credit_known"`
	// CacheHitTokens / CacheMissTokens 上游前缀缓存命中/未命中 token（issue #92 同步）。
	// 上游未回该维度时两者皆零值省略；hit=0 + miss>0 即整段未命中。
	CacheHitTokens  int64 `json:"cache_hit_tokens,omitempty"`
	CacheMissTokens int64 `json:"cache_miss_tokens,omitempty"`
	// ToolsDeclared / ToolCalls 工具面观测量：客户端声明的工具数、实际发生的工具调用数。
	// 声明 >0 而调用 ==0 的完成轮在归档里与正常收尾逐字节相同，只能翻原始 SSE 逐帧数。
	ToolsDeclared int    `json:"tools_declared,omitempty"`
	ToolCalls     int    `json:"tool_calls,omitempty"`
	ClientIP      string `json:"client_ip,omitempty"`
	UserAgent     string `json:"user_agent,omitempty"`
}

// Filter 用于从归档中筛选最近记录。字符串字段一律「包含」匹配（大小写不敏感），
// 便于面板用一段 IP 前缀或 UA 片段捞请求；From/To 是闭区间（零值 = 该侧不设界），
// 供「今天 / 近 7 天 / 自定义区间」这类时间查询使用。
type Filter struct {
	Channel   string
	Outcome   string
	Account   string
	Model     string
	ClientIP  string
	UserAgent string
	// Retried 是否发生过换号重试："" = 全部，"yes" = Attempts>=2，"no" = Attempts<=1。
	Retried string
	From    time.Time
	To      time.Time
	// Raw 关键词：命中任意文本字段（request_id / path / model / account / outcome / ip / ua / 尝试轨迹）。
	Raw string
}

// ArchiveStats 归档存储状态。
type ArchiveStats struct {
	Enabled       bool   `json:"enabled"`
	Dir           string `json:"dir,omitempty"`
	Files         int    `json:"files"`
	Bytes         int64  `json:"bytes"`
	DroppedWrites uint64 `json:"dropped_writes"`
	LastError     string `json:"last_error,omitempty"`
}

// Snapshot 一次面板读取的完整指标快照。
type Snapshot struct {
	StartedAt       time.Time    `json:"started_at"`
	Completed       int64        `json:"completed"`
	InFlight        int64        `json:"in_flight"`
	Succeeded       int64        `json:"succeeded"`
	Failed          int64        `json:"failed"`
	SuccessRate     float64      `json:"success_rate"`
	HTTPSuccessRate float64      `json:"http_success_rate"`
	AvgDurationMs   float64      `json:"avg_duration_ms"`
	Recent          []Event      `json:"recent"`
	Archive         ArchiveStats `json:"archive"`
}

// Recorder 并发安全的有界请求指标与归档记录器。
type Recorder struct {
	mu          sync.Mutex
	started     time.Time
	inFlight    int64
	completed   int64
	succeeded   int64
	httpSuccess int64
	durationSum int64
	recent      []Event
	archive     *archiveWriter
}

// New 创建记录器；Dir 为空或 Enabled=false 时只启用内存指标。
func New(cfg Config) *Recorder {
	if cfg.FileMaxBytes <= 0 {
		cfg.FileMaxBytes = defaultFileMax
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = defaultQueue
	}
	r := &Recorder{started: time.Now(), recent: make([]Event, 0, recentLimit)}
	r.archive = newArchiveWriter(cfg)
	return r
}

// Begin 标记一个请求进入处理。
func (r *Recorder) Begin() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.inFlight++
	r.mu.Unlock()
}

// Record 记录一个请求完成事件并写入归档队列。
func (r *Recorder) Record(e Event) {
	if r == nil {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if e.Outcome == "" {
		if e.Status == 200 && e.OK {
			e.Outcome = OutcomeSuccess
		} else {
			e.Outcome = OutcomeHTTPError
		}
	}
	r.mu.Lock()
	if r.inFlight > 0 {
		r.inFlight--
	}
	r.completed++
	if e.OK {
		r.succeeded++
	}
	if e.Status >= 200 && e.Status < 300 {
		r.httpSuccess++
	}
	r.durationSum += e.DurationMs
	r.recent = append([]Event{e}, r.recent...)
	if len(r.recent) > recentLimit {
		r.recent = r.recent[:recentLimit]
	}
	r.mu.Unlock()
	if r.archive != nil {
		r.archive.enqueue(e)
	}
}

// Snapshot 返回进程内指标和归档状态。
func (r *Recorder) Snapshot() Snapshot {
	if r == nil {
		return Snapshot{}
	}
	r.mu.Lock()
	s := Snapshot{
		StartedAt: r.started,
		Completed: r.completed,
		InFlight:  r.inFlight,
		Succeeded: r.succeeded,
		Recent:    append([]Event(nil), r.recent...),
	}
	if r.completed > 0 {
		s.Failed = r.completed - r.succeeded
		s.SuccessRate = round1(float64(r.succeeded) / float64(r.completed) * 100)
		s.HTTPSuccessRate = round1(float64(r.httpSuccess) / float64(r.completed) * 100)
		s.AvgDurationMs = float64(r.durationSum) / float64(r.completed)
	}
	r.mu.Unlock()
	if r.archive != nil {
		s.Archive = r.archive.stats()
	}
	return s
}

// ReadArchive 返回最近的归档事件（按时间倒序）。limit<=0 时回落 200，最大 1000。
func (r *Recorder) ReadArchive(limit int, filter Filter) ([]Event, error) {
	if r == nil || r.archive == nil {
		return nil, nil
	}
	return r.archive.read(limit, filter)
}

// Close 刷盘并停止后台归档。
func (r *Recorder) Close() {
	if r == nil || r.archive == nil {
		return
	}
	r.archive.close()
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}

type archiveWriter struct {
	cfg       Config
	ch        chan Event
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	dropped   atomic.Uint64
	lastErrMu sync.Mutex
	lastErr   string

	file *os.File
	buf  *bufio.Writer
	path string
	day  string
	size int64

	// readCache 归档读取的短期缓存（key 见 archiveReadKey）：每次请求记录查询都要
	// 扫描 7 天 ~60MB 的 JSONL，约 0.8~1.1s。缓存 3 秒，翻页/筛选/连续切页命中即毫秒级。
	rcMu   sync.Mutex
	rcData []Event
	rcKey  string
	rcAt   time.Time
}

func newArchiveWriter(cfg Config) *archiveWriter {
	if !cfg.Enabled || strings.TrimSpace(cfg.Dir) == "" {
		return &archiveWriter{cfg: cfg}
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = 7
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = 100 << 20
	}
	if cfg.FileMaxBytes <= 0 {
		cfg.FileMaxBytes = defaultFileMax
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = defaultQueue
	}
	w := &archiveWriter{
		cfg:  cfg,
		ch:   make(chan Event, cfg.QueueSize),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		w.setErr(err)
		w.cfg.Enabled = false
		close(w.done)
		return w
	}
	go w.run()
	return w
}

func (w *archiveWriter) enabled() bool {
	return w != nil && w.cfg.Enabled && w.cfg.Dir != "" && w.done != nil
}

func (w *archiveWriter) enqueue(e Event) {
	if !w.enabled() {
		return
	}
	select {
	case <-w.stop:
		// 已关停（Close 之后还有请求在收尾）：写不进去了，如实计 dropped。
		w.dropped.Add(1)
		return
	default:
	}
	select {
	case w.ch <- e:
	default:
		w.dropped.Add(1)
	}
}

func (w *archiveWriter) run() {
	defer close(w.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case e := <-w.ch:
			w.writeEvent(e)
		case <-ticker.C:
			w.flush()
			w.prune()
		case <-w.stop:
			for {
				select {
				case e := <-w.ch:
					w.writeEvent(e)
				default:
					w.flush()
					w.closeFile()
					return
				}
			}
		}
	}
}

func (w *archiveWriter) writeEvent(e Event) {
	raw, err := json.Marshal(e)
	if err != nil {
		w.setErr(err)
		return
	}
	now := e.Time
	if now.IsZero() {
		now = time.Now()
	}
	day := now.Format("2006-01-02")
	if w.file == nil || w.day != day {
		if err := w.openFile(now, false); err != nil {
			w.setErr(err)
			return
		}
	}
	if w.size > 0 && w.size+int64(len(raw))+1 > w.cfg.FileMaxBytes {
		if err := w.openFile(now, true); err != nil {
			w.setErr(err)
			return
		}
	}
	if _, err := w.buf.Write(raw); err != nil {
		w.setErr(err)
		return
	}
	if err := w.buf.WriteByte('\n'); err != nil {
		w.setErr(err)
		return
	}
	w.size += int64(len(raw)) + 1
}

func (w *archiveWriter) openFile(now time.Time, rotate bool) error {
	w.closeFile()
	day := now.Format("2006-01-02")
	if err := os.MkdirAll(w.cfg.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(w.cfg.Dir, "requests-"+day+".jsonl")
	if rotate {
		path = nextArchivePath(w.cfg.Dir, day)
	} else if latest := latestArchiveForDay(w.cfg.Dir, day); latest != "" {
		path = filepath.Join(w.cfg.Dir, latest)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.buf = bufio.NewWriterSize(f, 64<<10)
	w.path = path
	w.day = day
	w.size = info.Size()
	return nil
}

func latestArchiveForDay(dir, day string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	prefix := "requests-" + day
	best := ""
	bestIndex := -1
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		idx := 0
		if name[len(prefix):len(name)-len(".jsonl")] != "" {
			part := strings.TrimSuffix(strings.TrimPrefix(name[len(prefix):], "."), ".jsonl")
			n, err := strconv.Atoi(part)
			if err != nil {
				continue
			}
			idx = n
		}
		if idx > bestIndex {
			bestIndex = idx
			best = name
		}
	}
	if best == "" {
		return ""
	}
	return best
}

func nextArchivePath(dir, day string) string {
	base := filepath.Join(dir, "requests-"+day)
	path := base + ".jsonl"
	for i := 1; fileExists(path); i++ {
		path = fmt.Sprintf("%s.%d.jsonl", base, i)
	}
	return path
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (w *archiveWriter) flush() {
	if w.buf == nil {
		return
	}
	if err := w.buf.Flush(); err != nil {
		w.setErr(err)
	}
}

func (w *archiveWriter) closeFile() {
	if w.buf != nil {
		_ = w.buf.Flush()
	}
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file = nil
	w.buf = nil
	w.path = ""
	w.day = ""
	w.size = 0
}

func (w *archiveWriter) prune() {
	if !w.enabled() {
		return
	}
	entries, err := os.ReadDir(w.cfg.Dir)
	if err != nil {
		w.setErr(err)
		return
	}
	type item struct {
		path  string
		size  int64
		mtime time.Time
	}
	items := make([]item, 0, len(entries))
	var total int64
	cutoff := time.Now().AddDate(0, 0, -w.cfg.RetentionDays)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "requests-") || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(w.cfg.Dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, item{path: path, size: info.Size(), mtime: info.ModTime()})
		total += info.Size()
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].mtime.Equal(items[j].mtime) {
			return items[i].path < items[j].path
		}
		return items[i].mtime.Before(items[j].mtime)
	})
	for _, it := range items {
		if it.path != w.path && (it.mtime.Before(cutoff) || total > w.cfg.MaxBytes) {
			if err := os.Remove(it.path); err == nil {
				total -= it.size
			}
		}
	}
}

// archiveReadTTL 归档读取缓存有效期：短 TTL 保证新请求很快可见（当前写入中的分片
// 是异步刷盘的，本身就有 1s 级延迟），同时把 0.8~1.1s 的全量扫描降为毫秒级。
const archiveReadTTL = 3 * time.Second

func (w *archiveWriter) read(limit int, filter Filter) ([]Event, error) {
	if !w.enabled() {
		return nil, nil
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > defaultReadMax {
		limit = defaultReadMax
	}
	key := archiveReadKey(limit, filter)
	w.rcMu.Lock()
	if w.rcKey == key && time.Since(w.rcAt) < archiveReadTTL {
		out := w.rcData
		w.rcMu.Unlock()
		return append([]Event(nil), out...), nil
	}
	w.rcMu.Unlock()
	out, err := w.readSlow(limit, filter)
	if err == nil {
		w.rcMu.Lock()
		w.rcKey, w.rcData, w.rcAt = key, append([]Event(nil), out...), time.Now()
		w.rcMu.Unlock()
	}
	return out, err
}

// archiveReadKey 从 limit + filter 生成缓存键（结构化，无碰撞歧义）。
func archiveReadKey(limit int, f Filter) string {
	return fmt.Sprintf("%d|%s|%s|%s|%s|%s|%s|%s|%d|%d|%s",
		limit, f.Channel, f.Outcome, f.Account, f.Model, f.ClientIP, f.UserAgent, f.Retried,
		f.From.UnixNano(), f.To.UnixNano(), f.Raw)
}

// readSlow 实际扫归档：从最新分片/最新行倒着读，收满 limit 条匹配即停
// （原实现会把 7 天 ~60MB / 8 万行 JSONL 全量 json.Unmarshal 一遍，单次 0.8~1.1s）。
// 分片按 events 的日期命名（requests-YYYY-MM-DD[.N].jsonl），可按 from/to 日期剪枝。
func (w *archiveWriter) readSlow(limit int, filter Filter) ([]Event, error) {
	entries, err := os.ReadDir(w.cfg.Dir)
	if err != nil {
		return nil, err
	}
	type fileItem struct {
		path string
		day  string
		idx  int
	}
	files := make([]fileItem, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		day, idx, ok := parseArchiveName(entry.Name())
		if !ok {
			continue
		}
		files = append(files, fileItem{path: filepath.Join(w.cfg.Dir, entry.Name()), day: day, idx: idx})
	}
	// 最新分片优先（日期降序，同日按轮转序号降序）。
	sort.Slice(files, func(i, j int) bool {
		if files[i].day != files[j].day {
			return files[i].day > files[j].day
		}
		return files[i].idx > files[j].idx
	})
	fromDay, toDay := "", ""
	if !filter.From.IsZero() {
		fromDay = filter.From.Format("2006-01-02")
	}
	if !filter.To.IsZero() {
		toDay = filter.To.Format("2006-01-02")
	}
	out := make([]Event, 0, limit)
	for _, file := range files {
		if len(out) >= limit {
			break
		}
		if toDay != "" && file.day > toDay {
			continue
		}
		if fromDay != "" && file.day < fromDay {
			break
		}
		if err := readFileTail(file.path, filter, limit-len(out), &out); err != nil {
			// 单个分片读不了（被清理/权限/半截行）不该让整个「请求记录」页 500：
			// 跳过它、把原因留在 stats.last_error 里，其余分片照读。
			w.setErr(err)
			log.Printf("[reqlog] 归档分片 %s 读取失败，跳过: %v", file.path, err)
			continue
		}
	}
	// 按事件时间倒序（同一毫秒稳定保持读入顺序＝新行在前）。
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// parseArchiveName 解析归档分片文件名 requests-YYYY-MM-DD[.N].jsonl。
func parseArchiveName(name string) (day string, idx int, ok bool) {
	if !strings.HasPrefix(name, "requests-") || !strings.HasSuffix(name, ".jsonl") {
		return "", 0, false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(name, "requests-"), ".jsonl")
	base, suffix, hasSuffix := strings.Cut(rest, ".")
	if len(base) != 10 || base[4] != '-' || base[7] != '-' {
		return "", 0, false
	}
	if _, err := time.Parse("2006-01-02", base); err != nil {
		return "", 0, false
	}
	if hasSuffix {
		n, err := strconv.Atoi(suffix)
		if err != nil || n <= 0 {
			return "", 0, false
		}
		idx = n
	}
	return base, idx, true
}

// readFileTail 从文件末尾倒着按块读，把匹配 filter 的事件按「新→旧」追加进 out，
// 直到凑满 need 条或文件读完。倒读避免把整天的 10MB+ 分片全部解析。
func readFileTail(path string, filter Filter, need int, out *[]Event) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	if size == 0 || need <= 0 {
		return nil
	}
	const chunk = 64 << 10
	target := len(*out) + need
	var carry []byte // 上一个（更晚的）块开头被截断的半行，拼到下一个更早的块末尾
	pos := size
	for pos > 0 && len(*out) < target {
		n := int64(chunk)
		if pos < n {
			n = pos
		}
		pos -= n
		buf := make([]byte, n)
		if _, err := f.ReadAt(buf, pos); err != nil {
			return err
		}
		data := buf
		if len(carry) > 0 {
			data = append(buf, carry...)
		}
		var rest []byte
		if pos > 0 {
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				carry = data // 整块还是同一行的一部分，继续往前读
				continue
			}
			carry = append([]byte(nil), data[:i]...)
			rest = data[i+1:]
		} else {
			carry = nil
			rest = data
		}
		// 从块尾往前逐行解析（行内可能含不含换行符的最后一行）。
		end := len(rest)
		for end > 0 && len(*out) < target {
			j := bytes.LastIndexByte(rest[:end], '\n')
			var line []byte
			if j < 0 {
				line = rest[:end]
				end = 0
			} else {
				line = rest[j+1 : end]
				end = j
			}
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}
			var e Event
			if json.Unmarshal(line, &e) == nil && filter.match(e) {
				*out = append(*out, e)
			}
		}
	}
	return nil
}

// Match 报告一条事件是否命中筛选条件。归档读盘内部用 match；面板在「归档关闭、
// 回落到进程内最近事件」那条路径上要用同一套判据，否则同一组筛选条件在开/关归档时
// 会给出不同结果。
func (f Filter) Match(e Event) bool { return f.match(e) }

func (f Filter) match(e Event) bool {
	if f.Channel != "" && !strings.EqualFold(e.Channel, f.Channel) {
		return false
	}
	if f.Outcome != "" && e.Outcome != f.Outcome {
		return false
	}
	if !containsFold(e.Account, f.Account) {
		return false
	}
	if !containsFold(e.Model, f.Model) {
		return false
	}
	if !containsFold(e.ClientIP, f.ClientIP) {
		return false
	}
	if !containsFold(e.UserAgent, f.UserAgent) {
		return false
	}
	switch f.Retried {
	case "yes":
		if e.Attempts < 2 {
			return false
		}
	case "no":
		if e.Attempts >= 2 {
			return false
		}
	}
	if !f.From.IsZero() && e.Time.Before(f.From) {
		return false
	}
	if !f.To.IsZero() && e.Time.After(f.To) {
		return false
	}
	if f.Raw != "" {
		hay := e.RequestID + " " + e.Path + " " + e.Channel + " " + e.Model + " " + e.Account + " " + e.Outcome + " " + e.ClientIP + " " + e.UserAgent
		for _, a := range e.Trail {
			hay += " " + a.Account + " " + a.Kind + " " + a.Msg
			if a.Status != 0 {
				hay += " " + strconv.Itoa(a.Status)
			}
		}
		if !containsFold(hay, f.Raw) {
			return false
		}
	}
	return true
}

// containsFold 大小写不敏感的子串匹配；needle 为空视为命中（不筛该字段）。
func containsFold(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func (w *archiveWriter) stats() ArchiveStats {
	s := ArchiveStats{Enabled: w.enabled(), Dir: w.cfg.Dir, DroppedWrites: w.dropped.Load(), LastError: w.errString()}
	if !s.Enabled {
		return s
	}
	entries, err := os.ReadDir(w.cfg.Dir)
	if err != nil {
		s.LastError = err.Error()
		return s
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "requests-") || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		if info, err := entry.Info(); err == nil {
			s.Files++
			s.Bytes += info.Size()
		}
	}
	return s
}

func (w *archiveWriter) close() {
	if !w.enabled() {
		return
	}
	w.closeOnce.Do(func() {
		close(w.stop)
		<-w.done
	})
}

func (w *archiveWriter) setErr(err error) {
	if err == nil {
		return
	}
	w.lastErrMu.Lock()
	w.lastErr = err.Error()
	w.lastErrMu.Unlock()
}

func (w *archiveWriter) errString() string {
	w.lastErrMu.Lock()
	defer w.lastErrMu.Unlock()
	return w.lastErr
}
