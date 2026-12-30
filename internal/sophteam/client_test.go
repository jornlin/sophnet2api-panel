package sophteam

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgents(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/digital-employee/servers/srv_sophteam/agents" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok-1" {
			t.Fatalf("auth = %q", got)
		}
		_, _ = w.Write([]byte(`{"status":"ok","items":[{"agent_id":"agt_a","name":"DeepSeek","model":"model-dfmodel"},{"agent_id":"agt_b","name":"Qwen","model":"model-qmodel"}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	list, err := c.Agents(context.Background(), "tok-1", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].AgentID != "agt_a" || list[0].Name != "DeepSeek" || list[1].Model != "model-qmodel" {
		t.Fatalf("agents = %+v", list)
	}
}

func TestCreateAndDeleteChannel(t *testing.T) {
	var created bool
	var deleted bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/digital-employee/servers/srv_sophteam/channels":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["name"] != "api-test" {
				t.Fatalf("name = %v", in["name"])
			}
			if ids, _ := in["agent_ids"].([]any); len(ids) != 1 || ids[0] != "agt_a" {
				t.Fatalf("agent_ids = %v", in["agent_ids"])
			}
			modes, _ := in["agent_reply_modes"].(map[string]any)
			if modes["agt_a"] != "mention_only" {
				t.Fatalf("agent_reply_modes = %v", in["agent_reply_modes"])
			}
			created = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"status":"ok","ch_id":"ch_1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/sophteam/v1/channels/ch_1":
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	ch, err := c.CreateChannel(context.Background(), "tok", "", "api-test", "agt_a")
	if err != nil || ch != "ch_1" || !created {
		t.Fatalf("CreateChannel = %q %v created=%v", ch, err, created)
	}
	if err := c.DeleteChannel(context.Background(), "tok", ch); err != nil || !deleted {
		t.Fatalf("DeleteChannel = %v deleted=%v", err, deleted)
	}
}

func TestSendMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/digital-employee/messages/send" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		var in struct {
			ChID     string    `json:"ch_id"`
			ServerID string    `json:"server_id"`
			Text     string    `json:"text"`
			Muid     string    `json:"muid"`
			Kind     string    `json:"kind"`
			Mentions []Mention `json:"mentions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.ChID != "ch_1" || in.ServerID != "srv_sophteam" || in.Text != "hi" || in.Muid == "" || in.Kind != "text" {
			t.Fatalf("body = %+v", in)
		}
		if len(in.Mentions) != 1 || in.Mentions[0].UID != "agt_a" || in.Mentions[0].Kind != "agent" {
			t.Fatalf("mentions = %+v", in.Mentions)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"ok","message_id":"msg_1","seq":1,"turn":{"id":"run_1","status":"queued"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	res, err := c.SendMessage(context.Background(), "tok", "", "ch_1", "hi", Mention{UID: "agt_a", Name: "DeepSeek"})
	if err != nil {
		t.Fatal(err)
	}
	if res.MessageID != "msg_1" || res.Seq != 1 || res.RunID != "run_1" {
		t.Fatalf("res = %+v", res)
	}
}

func TestRunAndMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/sophteam/v1/runs/run_1":
			_, _ = w.Write([]byte(`{"status":"done","run_id":"run_1","display_state":"completed","output":{"message_id":"msg_2","files":[]},"error":null,"failure":null,"tool_calls":0,"steps":1}`))
		case "/api/sophteam/v1/runs/run_2":
			_, _ = w.Write([]byte(`{"status":"failed","run_id":"run_2","error":{"message":"model failed"},"failure":null}`))
		case "/api/digital-employee/channels/ch_1/messages":
			if r.URL.Query().Get("limit") != "50" {
				t.Fatalf("limit = %s", r.URL.Query().Get("limit"))
			}
			_, _ = w.Write([]byte(`{"status":"ok","items":[{"message_id":"msg_1","seq":1,"sender":{"member_kind":"human","member_id":"1","display_name":"u"},"text":"hi"},{"message_id":"msg_2","seq":2,"sender":{"member_kind":"agent","member_id":"agt_a","display_name":"DeepSeek"},"text":"OK","metadata":{"digital_employee":{"run":{"run_id":"run_1","trigger_message_id":"msg_1"}}}}]}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	run, err := c.Run(context.Background(), "tok", "run_1")
	if err != nil {
		t.Fatal(err)
	}
	if !run.Terminal() || !run.Succeeded() || run.OutputMessageID != "msg_2" {
		t.Fatalf("run = %+v", run)
	}
	run2, err := c.Run(context.Background(), "tok", "run_2")
	if err != nil {
		t.Fatal(err)
	}
	if !run2.Terminal() || run2.Succeeded() || !strings.Contains(run2.ErrMessage(), "model failed") {
		t.Fatalf("run2 = %+v err=%q", run2, run2.ErrMessage())
	}
	msgs, err := c.Messages(context.Background(), "tok", "ch_1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[1].Text != "OK" || msgs[1].Sender.MemberKind != "agent" || msgs[1].Metadata.DigitalEmployee.Run.RunID != "run_1" {
		t.Fatalf("msgs = %+v", msgs)
	}
}

func TestErrorEnvelopeAndUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/unauth" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthenticated","error_description":"unauthenticated"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"status":"error","error":"forbidden","message":"Administrator required"}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	err := c.doJSON(context.Background(), http.MethodGet, "/forbidden", "tok", nil, nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 403 || ae.Code != "forbidden" || !strings.Contains(ae.Message, "Administrator") {
		t.Fatalf("err = %v", err)
	}
	err = c.doJSON(context.Background(), http.MethodGet, "/unauth", "tok", nil, nil)
	if !IsUnauthorized(err) {
		t.Fatalf("expected unauthorized, got %v", err)
	}
}

func TestCurrentOrg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","current_org_id":"srv_sophteam","default_org_id":"srv_sophteam"}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	org, err := c.CurrentOrg(context.Background(), "tok")
	if err != nil || org != "srv_sophteam" {
		t.Fatalf("CurrentOrg = %q %v", org, err)
	}
}

func TestAgentManagementAndReasoning(t *testing.T) {
	var created map[string]any
	var patchedModel map[string]any
	var patchedEffort map[string]any
	var deleted map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/digital-employee/servers/srv_sophteam/agents":
			_ = json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"status":"ok","agent_id":"agt_bridge","name":"sophnet2api Bridge"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/digital-employee/agents/agt_bridge":
			_, _ = w.Write([]byte(`{"status":"ok","agent":{"agent_id":"agt_bridge","name":"sophnet2api Bridge","model":"model-dfmodel","config_version":3,"status":"idle"}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/digital-employee/servers/srv_sophteam/agents/agt_bridge/profile":
			_ = json.NewDecoder(r.Body).Decode(&patchedModel)
			_, _ = w.Write([]byte(`{"status":"ok","agent_id":"agt_bridge","model":"model-glm-5-3","version":4}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/digital-employee/agents/agt_bridge/dm-reasoning":
			_, _ = w.Write([]byte(`{"status":"ok","levels":["default","low","medium","high","max"],"effort":"default","version":4}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/digital-employee/agents/agt_bridge/dm-reasoning":
			_ = json.NewDecoder(r.Body).Decode(&patchedEffort)
			_, _ = w.Write([]byte(`{"status":"ok","effort":"high","version":5}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/sophteam/v1/agents/agt_bridge":
			_ = json.NewDecoder(r.Body).Decode(&deleted)
			if deleted["confirm"] != true || deleted["confirm_name"] != "sophnet2api Bridge" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"status":"error","error":"invalid_request"}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	id, err := c.CreateAgent(context.Background(), "tok", "", "sophnet2api Bridge", "desc", "directive", "model-dfmodel")
	if err != nil || id != "agt_bridge" {
		t.Fatalf("CreateAgent = %q %v", id, err)
	}
	if created["payer_confirmed"] != true || created["name"] != "sophnet2api Bridge" || created["model"] != "model-dfmodel" {
		t.Fatalf("create body = %+v", created)
	}
	ad, err := c.Agent(context.Background(), "tok", "agt_bridge")
	if err != nil || ad.Model != "model-dfmodel" || ad.ConfigVersion != 3 || ad.Status != "idle" {
		t.Fatalf("Agent = %+v %v", ad, err)
	}
	nv, err := c.UpdateAgentModel(context.Background(), "tok", "", "agt_bridge", "model-glm-5-3", 3)
	if err != nil || nv != 4 {
		t.Fatalf("UpdateAgentModel = %d %v", nv, err)
	}
	if patchedModel["model"] != "model-glm-5-3" || patchedModel["version"].(float64) != 3 {
		t.Fatalf("patch model body = %+v", patchedModel)
	}
	effort, ver, levels, err := c.GetDMReasoning(context.Background(), "tok", "agt_bridge")
	if err != nil || effort != "default" || ver != 4 || len(levels) != 5 {
		t.Fatalf("GetDMReasoning = %q %d %v %v", effort, ver, levels, err)
	}
	nv, err = c.SetDMReasoning(context.Background(), "tok", "agt_bridge", "high", 4)
	if err != nil || nv != 5 {
		t.Fatalf("SetDMReasoning = %d %v", nv, err)
	}
	if patchedEffort["effort"] != "high" || patchedEffort["version"].(float64) != 4 {
		t.Fatalf("patch effort body = %+v", patchedEffort)
	}
	if err := c.DeleteAgent(context.Background(), "tok", "agt_bridge", "sophnet2api Bridge"); err != nil {
		t.Fatalf("DeleteAgent: %v", err)
	}
}

func TestRunThinking(t *testing.T) {
	r := &Run{StepsDetail: []RunStep{{Kind: "thinking", Text: "step1"}, {Kind: "tool", Text: "x"}, {Kind: "thinking", Text: "step2"}}}
	if got := r.Thinking(); got != "step1\nstep2" {
		t.Fatalf("Thinking = %q", got)
	}
}

func TestSplitMessage(t *testing.T) {
	if got := SplitMessage("", 100); got != nil {
		t.Fatalf("empty = %v", got)
	}
	if got := SplitMessage("hello", 100); len(got) != 1 || got[0] != "hello" {
		t.Fatalf("short = %v", got)
	}
	long := strings.Repeat("a", 2500)
	parts := SplitMessage(long, 1000)
	if len(parts) != 3 {
		t.Fatalf("parts = %d", len(parts))
	}
	if strings.Join(parts, "") != long {
		t.Fatalf("round-trip mismatch")
	}
	for _, p := range parts {
		if len([]rune(p)) > 1000 {
			t.Fatalf("part too long: %d", len([]rune(p)))
		}
	}
	// 中文按 rune 切，不能切断字符
	zh := strings.Repeat("你好", 3000)
	zp := SplitMessage(zh, 8000)
	if strings.Join(zp, "") != zh {
		t.Fatalf("zh round-trip mismatch")
	}
	// 优先在换行处断开
	nl := strings.Repeat("x", 900) + "\n" + strings.Repeat("y", 900)
	np := SplitMessage(nl, 1000)
	if len(np) != 2 || strings.HasPrefix(np[1], "\n") {
		t.Fatalf("newline split = %d parts, second prefix %q", len(np), np[1][:2])
	}
}

func TestSendChunkedMessages(t *testing.T) {
	var texts []string
	var mentions [][]map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/digital-employee/messages/send" {
			t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if r.ContentLength > 0 && r.ContentLength > 100000 {
			t.Fatalf("body too big")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		texts = append(texts, body["text"].(string))
		var ms []map[string]any
		if raw, ok := body["mentions"].([]any); ok {
			for _, m := range raw {
				ms = append(ms, m.(map[string]any))
			}
		}
		mentions = append(mentions, ms)
		if len(ms) == 0 {
			_, _ = w.Write([]byte(`{"status":"ok","message_id":"m1","seq":1}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","message_id":"m2","seq":2,"turn":{"id":"run_x","status":"queued"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	long := strings.Repeat("中", 10000)
	res, err := c.SendChunkedMessages(context.Background(), "tok", "srv_sophteam", "ch1", long, Mention{UID: "agt", Name: "Bridge", Kind: "agent"})
	if err != nil {
		t.Fatal(err)
	}
	if res.RunID != "run_x" || res.MessageID != "m2" {
		t.Fatalf("res = %+v", res)
	}
	if len(texts) != 2 {
		t.Fatalf("chunks = %d", len(texts))
	}
	if len(mentions[0]) != 0 || len(mentions[1]) != 1 {
		t.Fatalf("mentions = %v", mentions)
	}
	for _, tx := range texts {
		if n := len([]rune(tx)); n > MaxMessageChars {
			t.Fatalf("chunk too long: %d", n)
		}
	}
}
