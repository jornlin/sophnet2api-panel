package pool

import (
	"path/filepath"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

func mkWithKey(uid string) *auth.Auth {
	return &auth.Auth{Data: auth.Data{UID: uid, Nickname: uid, Token: "tok-" + uid, APIKey: "scak-" + uid}}
}

// 选号按模型能力：能服务 highspeed 变体的账号优先，其次是只支持基础模型的账号，能力未知的账号排最后。
func TestPickAcquireForModelsPrefersCapableAccount(t *testing.T) {
	p := New("")
	for _, uid := range []string{"a", "b", "c"} {
		p.Add(mkWithKey(uid))
	}
	base := "DeepSeek-V4.1-Flash-1214"
	hs := "deepseek-v4.1-flash-1214-highspeed"
	p.SetAccountModels("a", []string{base})
	p.SetAccountModels("b", []string{base, hs})
	// c 未探测（能力未知）
	prefer := []string{hs, base}

	acct, model, ok := p.PickAcquireExcludingRealmForModels(nil, "", prefer)
	if !ok || acct.UID != "b" || model != hs {
		t.Fatalf("step1: acct=%v model=%q ok=%v, want b / highspeed", acct, model, ok)
	}
	p.Release("b")

	// b 去掉 highspeed 后，a/b 都只支持 base，c 未知排后面 → 选 a 或 b，模型为基础模型。
	p.NoteModelUnsupported("b", hs)
	acct, model, ok = p.PickAcquireExcludingRealmForModels(nil, "", prefer)
	if !ok || model != base || (acct.UID != "a" && acct.UID != "b") {
		t.Fatalf("step2: acct=%v model=%q ok=%v, want a|b / base", acct, model, ok)
	}
	p.Release(acct.UID)

	// a/b 已知都不支持 base → 只剩未知的 c，用基础模型兜底。
	p.NoteModelUnsupported("a", base)
	p.NoteModelUnsupported("b", base)
	acct, model, ok = p.PickAcquireExcludingRealmForModels(nil, "", prefer)
	if !ok || acct.UID != "c" || model != base {
		t.Fatalf("step3: acct=%v model=%q ok=%v, want c / base", acct, model, ok)
	}
	p.Release("c")

	// 全部已知不支持 → 回退不按模型过滤（交给上游裁决）。
	p.SetAccountModels("c", []string{"other"})
	acct, model, ok = p.PickAcquireExcludingRealmForModels(nil, "", prefer)
	if !ok || model != base {
		t.Fatalf("step4 fallback: acct=%v model=%q ok=%v", acct, model, ok)
	}
	p.Release(acct.UID)
}

func TestAccountModelCapabilityHelpers(t *testing.T) {
	p := New("")
	p.Add(mkWithKey("a"))
	p.SetAccountModels("a", []string{"ModelA", "modelB"})
	if !p.AccountCanServe("a", []string{"modelA"}) {
		t.Fatal("a should serve modelA")
	}
	if p.AccountCanServe("a", []string{"modelC"}) {
		t.Fatal("a is known to lack modelC")
	}
	if got := p.PreferredModel("a", []string{"modelC", "modelB"}); got != "modelB" {
		t.Fatalf("PreferredModel = %q", got)
	}
	// 未知账号：视为可能支持，用 prefer 最后一项（基础模型）。
	p.Add(mkWithKey("u"))
	if !p.AccountCanServe("u", []string{"whatever"}) {
		t.Fatal("unknown account should be treated as possible")
	}
	if got := p.PreferredModel("u", []string{"hs", "base"}); got != "base" {
		t.Fatalf("unknown PreferredModel = %q", got)
	}
	if !p.NoteModelUnsupported("a", "modelA") || p.NoteModelUnsupported("a", "modelA") {
		t.Fatal("NoteModelUnsupported should report change once")
	}
	if !p.NoteModelSupported("a", "modelA") || p.NoteModelSupported("a", "modelA") {
		t.Fatal("NoteModelSupported should report change once")
	}
}

func TestModelsPersistenceAndCounts(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	p := New(state)
	p.Add(mkWithKey("a"))
	p.Add(mkWithKey("b"))
	p.SetAccountModels("a", []string{"ModelA", "modelB"})
	p.SetAccountModels("b", []string{"modela"})
	if err := p.SaveModels(); err != nil {
		t.Fatalf("SaveModels: %v", err)
	}
	p2 := New(state)
	p2.Add(mkWithKey("a"))
	p2.Add(mkWithKey("b"))
	counts := p2.ModelSupportCounts()
	if counts["modela"] != 2 || counts["modelb"] != 1 {
		t.Fatalf("counts = %v", counts)
	}
	st, _ := p2.Status("a")
	if st.ModelsCount != 2 || st.ModelsAt == "" {
		t.Fatalf("status models = %d %q", st.ModelsCount, st.ModelsAt)
	}
	if p2.ModelsProbed() != 2 {
		t.Fatalf("probed = %d", p2.ModelsProbed())
	}
}

// 优先账号若不支持请求的模型，不算「可用优先账号」（不能压住普通账号的会话粘性）。
func TestHasAvailablePriorityForRespectsModel(t *testing.T) {
	p := New("")
	p.Add(mkWithKey("a"))
	p.Add(mkWithKey("b"))
	p.SetPriority("a", true)
	p.SetAccountModels("a", []string{"other"})
	if p.HasAvailablePriorityFor(nil, "", []string{"target"}) {
		t.Fatal("priority account a cannot serve target")
	}
	if !p.HasAvailablePriorityFor(nil, "", []string{"other"}) {
		t.Fatal("priority account a can serve other")
	}
	if !p.HasAvailablePriorityFor(nil, "", nil) {
		t.Fatal("nil prefer should keep old behavior")
	}
}
