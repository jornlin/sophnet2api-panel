package pool

import (
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

func mk(uid string) *auth.Auth {
	return &auth.Auth{Data: auth.Data{UID: uid, Nickname: uid, Token: "tok-" + uid}}
}

func TestPickAndAcquire(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.Add(mk("b"))
	if p.Pick() == nil {
		t.Fatal("pick nil with healthy accounts")
	}
	if !p.Acquire("a") {
		t.Fatal("acquire a")
	}
	if !p.Acquire("a") {
		t.Fatal("acquire a second in-flight slot")
	}
	if !p.Acquire("a") {
		t.Fatal("acquire a third in-flight slot")
	}
	if p.Acquire("a") {
		t.Fatal("must respect MaxInFlight=3")
	}
	p.Release("a")
	if !p.Acquire("a") {
		t.Fatal("acquire after release")
	}
}

func TestSessionDeadDisablesAfterThreshold(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	for i := 0; i < SessionDeadThreshold()-1; i++ {
		if p.NoteSessionDead("a") {
			t.Fatalf("disabled too early at %d", i+1)
		}
	}
	if !p.NoteSessionDead("a") {
		t.Fatal("should disable at threshold")
	}
	st, ok := p.Status("a")
	if !ok || !st.Disabled {
		t.Fatalf("status = %+v", st)
	}
	if p.HasHealthy("") {
		t.Fatal("disabled account must not be healthy")
	}
	p.Enable("a")
	if !p.HasHealthy("") {
		t.Fatal("enable should restore health")
	}
}

func TestCooldowns(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.CooldownSoft("a", "429", 0)
	st, _ := p.Status("a")
	if !st.Cooling {
		t.Fatal("soft cooldown should mark cooling")
	}
	if p.Acquire("a") {
		t.Fatal("cooling account must not be acquirable")
	}
	p.ClearCooldown("a")
	if st, _ := p.Status("a"); st.Cooling {
		t.Fatal("clear cooldown failed")
	}
}

func TestAuthByUIDAndRemove(t *testing.T) {
	p := New("")
	a := mk("a")
	p.Add(a)
	if p.AuthByUID("a") != a {
		t.Fatal("AuthByUID mismatch")
	}
	if got, ok := p.Remove("a"); !ok || got != a {
		t.Fatal("remove failed")
	}
	if p.AuthByUID("a") != nil {
		t.Fatal("removed account still present")
	}
}

func TestStatePersistence(t *testing.T) {
	dir := t.TempDir()
	fp := dir + "/state.json"
	p := New(fp)
	p.Add(mk("a"))
	p.Disable("a", "manual")
	p2 := New(fp)
	p2.Add(mk("a"))
	st, ok := p2.Status("a")
	if !ok || !st.Disabled {
		t.Fatalf("state not persisted: %+v", st)
	}
	_ = time.Now()
}
