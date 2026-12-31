package notify

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

func init() { retryDelays = []time.Duration{time.Millisecond, time.Millisecond} }

func model(hooks ...*config.Webhook) *config.Model {
	return &config.Model{Cfg: &config.Config{
		Server:        config.Server{Title: "IANN", BaseURL: "https://iann.example.com/"},
		Notifications: config.Notifications{Webhooks: hooks},
	}}
}

func sampleItems() []item {
	return []item{
		{Ev: engine.Event{Key: "web01/disk", Env: "prod", From: status.OK, To: status.Critical, Time: time.Unix(1700000000, 0)},
			St: engine.State{Key: "web01/disk", Kind: "service", Name: "disk", Host: "web01", Output: "DISK CRITICAL - / 97% used", Hint: "free some space"}, N: 1},
		{Ev: engine.Event{Key: "db01", Env: "prod", From: status.Critical, To: status.OK},
			St: engine.State{Key: "db01", Kind: "host", Name: "db01", Host: "db01", Output: "PING OK"}, N: 1},
	}
}

func sampleMessage() Message {
	return buildMessage(model(), &config.Subscription{Name: "oncall"}, sampleItems(), map[string]int{"web01/disk": 3})
}

func TestBuildMessage(t *testing.T) {
	msg := sampleMessage()
	if msg.Count != 2 || msg.Worst != "CRITICAL" || msg.Subscription != "oncall" {
		t.Fatalf("msg = %+v", msg)
	}
	a := msg.Alerts[0]
	if a.State != "CRITICAL" || a.Previous != "OK" || a.Host != "web01" || a.Service != "disk" || a.Changes != 3 ||
		a.Link != "https://iann.example.com/#/object/web01/disk" {
		t.Errorf("alert = %+v", a)
	}
	if b := msg.Alerts[1]; b.State != "RECOVERY" || b.Service != "" || b.Changes != 1 {
		t.Errorf("recovery alert = %+v", b)
	}
}

func decode(t *testing.T, typ string, msg Message) map[string]any {
	t.Helper()
	b, ct, err := Payload(&config.Webhook{Name: "x", Type: typ}, msg)
	if err != nil {
		t.Fatal(err)
	}
	if ct != "application/json" {
		t.Errorf("%s: content type %q", typ, ct)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: invalid JSON: %v\n%s", typ, err, b)
	}
	return v
}

func TestPayloadFormats(t *testing.T) {
	msg := sampleMessage()

	sl := decode(t, "slack", msg)
	att := sl["attachments"].([]any)
	if len(att) != 2 || att[0].(map[string]any)["color"] != "#ef4444" || att[0].(map[string]any)["title_link"] == nil {
		t.Errorf("slack = %v", sl)
	}

	tm := decode(t, "teams", msg)
	card := tm["attachments"].([]any)[0].(map[string]any)
	if card["contentType"] != "application/vnd.microsoft.card.adaptive" {
		t.Errorf("teams = %v", tm)
	}
	body := card["content"].(map[string]any)["body"].([]any)
	if c := body[2].(map[string]any); c["style"] != "attention" {
		t.Errorf("teams critical container = %v", c)
	}

	dc := decode(t, "discord", msg)
	emb := dc["embeds"].([]any)
	if len(emb) != 2 || emb[0].(map[string]any)["color"].(float64) != 0xef4444 {
		t.Errorf("discord = %v", dc)
	}

	gc := decode(t, "google_chat", msg)
	if txt := gc["text"].(string); !strings.Contains(txt, "*CRITICAL* web01/disk") || !strings.Contains(txt, "<https://iann.example.com/#/object/web01/disk|Open in IANN>") {
		t.Errorf("google chat = %q", txt)
	}

	gen := decode(t, "generic", msg)
	if gen["worst"] != "CRITICAL" || len(gen["alerts"].([]any)) != 2 {
		t.Errorf("generic = %v", gen)
	}
}

func TestPayloadSlackEscapes(t *testing.T) {
	msg := sampleMessage()
	msg.Alerts[0].Output = "<script> & co"
	b, _, _ := Payload(&config.Webhook{Type: "slack"}, msg)
	if !strings.Contains(string(b), `&lt;script&gt; &amp; co`) {
		t.Errorf("slack text not escaped: %s", b)
	}
}

func TestPayloadCapsItems(t *testing.T) {
	msg := sampleMessage()
	for len(msg.Alerts) < 15 {
		msg.Alerts = append(msg.Alerts, msg.Alerts[0])
	}
	dc := decode(t, "discord", msg)
	if n := len(dc["embeds"].([]any)); n != maxItems {
		t.Errorf("discord embeds = %d, want %d", n, maxItems)
	}
	if !strings.Contains(dc["content"].(string), "5 more") {
		t.Errorf("discord content = %q", dc["content"])
	}
}

// docsWebhooks loads the webhook example from the documentation (docs.js).
func docsWebhooks(t *testing.T) *config.Model {
	t.Helper()
	b, err := os.ReadFile("../web/static/docs.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "${code(`\nnotifications:\n  webhooks:")
	if i < 0 {
		t.Fatal("webhook example not found in docs.js")
	}
	src = src[i+len("${code(`\n"):]
	src = src[:strings.Index(src, "`)}")]
	dir := t.TempDir()
	p := filepath.Join(dir, "iann.yaml")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, files, probs := config.Load(p)
	m := config.Resolve(cfg, files)
	for _, pr := range append(probs, m.Problems...) {
		if pr.Severity == "error" {
			t.Errorf("docs example: %s", pr)
		}
	}
	return m
}

// The PagerDuty example in the docs must render valid JSON.
func TestPayloadGenericTemplate(t *testing.T) {
	t.Setenv("IANN_PAGERDUTY_KEY", "R0UTING")
	w := webhookByName(docsWebhooks(t), "pagerduty")
	if w == nil {
		t.Fatal("no pagerduty webhook in the docs example")
	}
	b, ct, err := Payload(w, sampleMessage())
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, b)
	}
	if ct != "application/json" || v["routing_key"] != "R0UTING" || v["event_action"] != "trigger" || v["dedup_key"] != "web01/disk" ||
		v["payload"].(map[string]any)["severity"] != "critical" {
		t.Errorf("got %s", b)
	}
	// An acknowledgement acknowledges the PagerDuty incident.
	ack := sampleMessage()
	ack.Worst = "ACKNOWLEDGED"
	b, _, err = Payload(w, ack)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil || v["event_action"] != "acknowledge" {
		t.Errorf("ack: %v %s", err, b)
	}
}

func TestAckNotification(t *testing.T) {
	var mu sync.Mutex
	var msgs []string
	n := New()
	m := &config.Model{Cfg: &config.Config{Server: config.Server{Title: "IANN"}}}
	n.Reload(m)
	n.OnEvent = func(ev engine.Event) { mu.Lock(); msgs = append(msgs, ev.Message); mu.Unlock() }
	n.UserSubs = func() []*config.Subscription {
		return []*config.Subscription{
			{Name: "all", To: config.StringList{"all@example.com"}},                                        // no states: not acks
			{Name: "acks", To: config.StringList{"acks@example.com"}, States: []string{"CRITICAL", "ACK"}}, // asked for them
		}
	}
	st := engine.State{Key: "db01", Kind: "host", Name: "db01", Host: "db01", Status: status.Critical, AckComment: "rebooting"}
	ev := engine.Event{Type: "ack", Key: "db01", From: status.Critical, To: status.Critical, User: "alice", Message: "acknowledged: rebooting"}
	n.Notify(ev, st, m)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	got := strings.Join(msgs, "\n")
	mu.Unlock()
	if strings.Contains(got, "all@example.com") || !strings.Contains(got, "to acks@example.com: [IANN] ACKNOWLEDGED: db01 () by alice") {
		t.Errorf("got:\n%s", got)
	}
	msg := buildMessage(m, &config.Subscription{Name: "acks"}, []item{{Ev: ev, St: st}}, nil)
	if a := msg.Alerts[0]; a.State != "ACKNOWLEDGED" || a.By != "alice" || a.Comment != "rebooting" || msg.Worst != "ACKNOWLEDGED" {
		t.Errorf("webhook alert = %+v, worst %s", a, msg.Worst)
	}
}

func TestPostRetriesAndHidesURL(t *testing.T) {
	var calls atomic.Int32
	var gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
	}))
	defer srv.Close()
	t.Setenv("HOOK_TOKEN", "s3cret")
	w := &config.Webhook{Name: "x", Type: "slack", URL: srv.URL + "/T000/SECRETPATH", Headers: map[string]string{"Authorization": "Bearer ${HOOK_TOKEN}"}}
	if err := Post(t.Context(), w, sampleMessage()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || gotAuth != "Bearer s3cret" || !strings.Contains(gotBody, "attachments") {
		t.Errorf("calls=%d auth=%q body=%q", calls.Load(), gotAuth, gotBody)
	}

	// 4xx is not retried; errors include the response but never the URL.
	calls.Store(0)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "invalid_token", http.StatusForbidden)
	}))
	defer bad.Close()
	w.URL = bad.URL + "/T000/SECRETPATH"
	err := Post(t.Context(), w, sampleMessage())
	if err == nil || !strings.Contains(err.Error(), "HTTP 403: invalid_token") || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}

	w.URL = "http://127.0.0.1:1/T000/SECRETPATH" // connection refused, retried
	err = Post(t.Context(), w, sampleMessage())
	if err == nil || strings.Contains(err.Error(), "SECRETPATH") {
		t.Fatalf("network error should not reveal the URL: %v", err)
	}
}

func TestPostURLEnv(t *testing.T) {
	w := &config.Webhook{Name: "x", Type: "generic", URLEnv: "IANN_TEST_UNSET_HOOK"}
	if err := Post(t.Context(), w, sampleMessage()); err == nil || !strings.Contains(err.Error(), "IANN_TEST_UNSET_HOOK") {
		t.Fatalf("err = %v", err)
	}
}

// A subscription with webhooks and no email recipients delivers only to the webhooks, rolled up.
func TestNotifierRoutesToWebhook(t *testing.T) {
	got := make(chan Message, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m Message
		_ = json.NewDecoder(r.Body).Decode(&m)
		got <- m
	}))
	defer srv.Close()
	m := model(&config.Webhook{Name: "ops", Type: "generic", URL: srv.URL})
	sub := &config.Subscription{Name: "ops", Webhooks: []string{"ops"}, Rollup: config.Duration(time.Hour)}
	m.Cfg.Notifications.Subscriptions = []*config.Subscription{sub}
	n := New()
	n.Reload(m)
	for _, it := range sampleItems() {
		n.Notify(it.Ev, it.St, m)
	}
	if p := n.Pending()["ops"]; p != 2 {
		t.Fatalf("pending = %d", p)
	}
	n.flush(true)
	select {
	case msg := <-got:
		if msg.Count != 2 || msg.Subscription != "ops" || !strings.Contains(msg.Summary, "rolled up over 1h0m0s") {
			t.Errorf("msg = %+v", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("webhook not called")
	}
}
