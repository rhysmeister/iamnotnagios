// Package notify routes state changes to subscriptions, which deliver by
// email and to webhooks (Slack, Teams, Discord, …), with optional rollup
// (digest) windows.
package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"html/template"
	"log"
	"mime"
	"net"
	"net/smtp"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

type item struct {
	Ev engine.Event
	St engine.State
	N  int // notification number: 0 or 1 for the first, 2 for the first repeat (renotify)
	// Tier is the escalation tier (1 for the first) this was sent to, and
	// After how long the problem had been unacknowledged when it escalated.
	Tier  int
	After time.Duration
}

type batch struct {
	sub   *config.Subscription
	items []item
	first time.Time
}

// Notifier implements engine.Notifier.
type Notifier struct {
	UserSubs func() []*config.Subscription
	OnEvent  func(engine.Event)
	// Problems lists the notified problems that haven't recovered, for
	// repeats and escalation: engine.Engine.NotifiedProblems.
	Problems func() []engine.State

	mu      sync.Mutex
	model   *config.Model
	batches map[string]*batch
	sent    map[string]int  // subscription|key|notified-at → last notification number sent
	tiers   map[string]int  // subscription|key|notified-at → escalation tiers reached
	open    map[string]bool // subscription → its time period was open at the last check (catch_up)

	failures int                  // deliveries that failed in a row
	lastErr  string               // the last failure
	counts   map[string]*[2]int64 // channel ("email" or "webhook NAME") → sent, failed
}

// Deliveries reports, per channel ("email", "webhook NAME"), how many
// deliveries worked and failed since IANN started.
func (n *Notifier) Deliveries() map[string][2]int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make(map[string][2]int64, len(n.counts))
	for k, v := range n.counts {
		out[k] = *v
	}
	return out
}

// Failures reports how many deliveries failed in a row, and the last error.
func (n *Notifier) Failures() (int, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.failures, n.lastErr
}

// delivered records whether a delivery worked.
func (n *Notifier) delivered(err error, what string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.counts == nil {
		n.counts = map[string]*[2]int64{}
	}
	c := n.counts[what]
	if c == nil {
		c = &[2]int64{}
		n.counts[what] = c
	}
	if err == nil {
		c[0]++
		n.failures, n.lastErr = 0, ""
		return
	}
	c[1]++
	n.failures++
	n.lastErr = what + ": " + err.Error()
}

// New creates a Notifier.
func New() *Notifier {
	return &Notifier{batches: map[string]*batch{}, sent: map[string]int{}, tiers: map[string]int{}, open: map[string]bool{}}
}

// inPeriod reports whether s may send at t: it has no time period, or t is
// inside it. A period that no longer exists doesn't hold anything back.
func inPeriod(m *config.Model, s *config.Subscription, t time.Time) bool {
	if s.Period == "" || m == nil {
		return true
	}
	p := m.TimePeriods[s.Period]
	return p == nil || p.Active(t)
}

func followKey(s *config.Subscription, st engine.State) string {
	return s.Name + "|" + st.Key + "|" + st.NotifiedAt.Format(time.RFC3339Nano)
}

// tierSub is escalation tier i of s, as a subscription of its own.
func tierSub(s *config.Subscription, i int) *config.Subscription {
	t := s.Escalate[i]
	return &config.Subscription{Name: fmt.Sprintf("%s (escalation %d)", s.Name, i+1), To: t.To, Webhooks: t.Webhooks, States: s.States, Period: s.Period}
}

// Reload updates the configuration used for matching and delivery.
func (n *Notifier) Reload(m *config.Model) {
	n.mu.Lock()
	n.model = m
	n.mu.Unlock()
}

func (n *Notifier) subs() []*config.Subscription {
	n.mu.Lock()
	m := n.model
	n.mu.Unlock()
	var out []*config.Subscription
	if m != nil {
		out = append(out, m.Cfg.Notifications.Subscriptions...)
	}
	if n.UserSubs != nil {
		out = append(out, n.UserSubs()...)
	}
	return out
}

func globAny(patterns []string, vals ...string) bool { return config.GlobAny(patterns, vals...) }

// Matches reports whether a subscription wants this event.
func Matches(s *config.Subscription, ev engine.Event, st engine.State, m *config.Model) bool {
	if len(s.Environments) > 0 && !globAny(s.Environments, st.Environment) {
		return false
	}
	if len(s.Hosts) > 0 && (st.Host == "" || !globAny(s.Hosts, st.Host)) {
		return false
	}
	if len(s.HostGroups) > 0 {
		var groups []string
		if m != nil && st.Host != "" {
			for name, g := range m.HostGroups {
				for _, h := range g.Members {
					if h == st.Host {
						groups = append(groups, name)
					}
				}
			}
		}
		if !globAny(s.HostGroups, groups...) {
			return false
		}
	}
	if len(s.Services) > 0 && (st.Kind != "service" || !globAny(s.Services, st.Name, st.Key)) {
		return false
	}
	if len(s.ServiceGroups) > 0 && (st.Kind != "service" || !globAny(s.ServiceGroups, st.Groups...)) {
		return false
	}
	if len(s.Namespaces) > 0 && (st.Namespace == "" || !globAny(s.Namespaces, st.Namespace)) {
		return false
	}
	if (ev.Type == "ack" || isDowntime(ev)) && len(s.States) == 0 {
		return false // acknowledgements and downtimes go only to subscriptions that list ACK or DOWNTIME
	}
	if len(s.States) > 0 {
		want := ev.To.String()
		if ev.To == status.OK {
			want = "RECOVERY"
		}
		if ev.Type == "ack" {
			want = "ACK"
		}
		if isDowntime(ev) {
			want = "DOWNTIME"
		}
		found := false
		for _, x := range s.States {
			x = strings.ToUpper(x)
			if x == want || (x == "OK" && want == "RECOVERY") {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func isDowntime(ev engine.Event) bool {
	return ev.Type == engine.EventDowntimeStart || ev.Type == engine.EventDowntimeEnd
}

// NotifyGroup sends the objects entering or leaving one downtime: each
// matching subscription gets one message with the objects it covers, at once
// (no roll-up, no repeats, no escalation).
func (n *Notifier) NotifyGroup(evs []engine.Event, sts []engine.State, m *config.Model) {
	for _, s := range n.subs() {
		var list []item
		for i := range evs {
			if Matches(s, evs[i], sts[i], m) {
				list = append(list, item{Ev: evs[i], St: sts[i], N: 1})
			}
		}
		if len(list) == 0 {
			continue
		}
		if !inPeriod(m, s, time.Now()) {
			if m != nil {
				n.record(engine.Event{Subscription: s.Name, Outcome: engine.OutcomeOutsidePeriod,
					Message: fmt.Sprintf("not sent to %s (outside time period %s): %s", s.Name, s.Period, buildSubject(m, list))}, list)
			}
			continue
		}
		go n.deliver(s, list)
	}
}

// Notify routes a state change to matching subscriptions. The engine has
// already decided that it should be sent (acks, host down: engine.notifyDecision).
func (n *Notifier) Notify(ev engine.Event, st engine.State, m *config.Model) {
	for _, s := range n.subs() {
		if !Matches(s, ev, st, m) {
			continue
		}
		if !inPeriod(m, s, time.Now()) {
			if m != nil {
				one := []item{{Ev: ev, St: st}}
				n.record(engine.Event{Subscription: s.Name, Outcome: engine.OutcomeOutsidePeriod,
					Message: fmt.Sprintf("not sent to %s (outside time period %s): %s", s.Name, s.Period, buildSubject(m, one))}, one)
			}
			continue
		}
		if ev.Type == "ack" && len(s.Escalate) > 0 {
			// The tiers the problem escalated to hear who took it.
			n.mu.Lock()
			reached := n.tiers[followKey(s, st)]
			n.mu.Unlock()
			for i := 0; i < reached && i < len(s.Escalate); i++ {
				go n.deliver(tierSub(s, i), []item{{Ev: ev, St: st, N: 1, Tier: i + 1}})
			}
		}
		if ev.To == status.OK && len(s.Escalate) > 0 && ev.Type != "ack" {
			// The tiers the problem escalated to hear that it recovered.
			k := followKey(s, st)
			n.mu.Lock()
			reached := n.tiers[k]
			delete(n.tiers, k)
			delete(n.sent, k)
			n.mu.Unlock()
			for i := 0; i < reached && i < len(s.Escalate); i++ {
				go n.deliver(tierSub(s, i), []item{{Ev: ev, St: st, N: 1, Tier: i + 1}})
			}
		}
		if s.Rollup == 0 {
			go n.deliver(s, []item{{Ev: ev, St: st, N: 1}})
			continue
		}
		n.batch(s, item{Ev: ev, St: st, N: 1})
	}
}

func (n *Notifier) batch(s *config.Subscription, it item) {
	key := s.Name + "|" + strings.Join(s.To, ",") + "|" + strings.Join(s.Webhooks, ",")
	n.mu.Lock()
	b, ok := n.batches[key]
	if !ok {
		b = &batch{sub: s, first: time.Now()}
		n.batches[key] = b
	}
	b.items = append(b.items, it)
	n.mu.Unlock()
}

// followUp repeats and escalates notified problems that nobody has
// acknowledged. Repeat #N (renotify) is due renotify×(N-1) after the
// problem was first notified; escalation tier i once it has been notified
// for its after. A problem first seen late (after a restart, or a new
// subscription) waits for the next repeat or tier rather than catching up.
// Repeats also go to the tiers already reached.
func (n *Notifier) followUp(now time.Time) {
	if n.Problems == nil {
		return
	}
	var subs []*config.Subscription
	for _, s := range n.subs() {
		if s.Renotify > 0 || len(s.Escalate) > 0 || s.CatchUp {
			subs = append(subs, s)
		}
	}
	n.mu.Lock()
	m := n.model
	n.mu.Unlock()
	if m == nil {
		return
	}
	// Periods that open now, for catch_up.
	open, opening := map[string]bool{}, map[string]bool{}
	n.mu.Lock()
	for _, s := range subs {
		open[s.Name] = inPeriod(m, s, now)
		if was, known := n.open[s.Name]; s.CatchUp && known && !was && open[s.Name] {
			opening[s.Name] = true
		}
		n.open[s.Name] = open[s.Name]
	}
	n.mu.Unlock()
	catchUp := map[*config.Subscription][]item{}
	live := map[string]bool{}
	if len(subs) > 0 {
		for _, st := range n.Problems() {
			ev := engine.Event{Type: "state", StateType: "HARD", Key: st.Key, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment,
				From: st.Status, To: st.Status, Output: st.Output, Time: now}
			for _, s := range subs {
				if !Matches(s, ev, st, m) {
					continue
				}
				k := followKey(s, st)
				live[k] = true
				if !engine.Repeatable(st) {
					continue
				}
				age := now.Sub(st.NotifiedAt)
				reached := 0
				for _, t := range s.Escalate {
					if t != nil && age >= t.After.D() {
						reached++
					}
				}
				if opening[s.Name] {
					cev := ev
					cev.Message = fmt.Sprintf("still %s when %s began", st.Status, s.Period)
					catchUp[s] = append(catchUp[s], item{Ev: cev, St: st, N: 1})
				}
				num, repeat := 0, false
				n.mu.Lock()
				had, seen := n.tiers[k]
				if !seen {
					had = reached
				}
				n.tiers[k] = max(had, reached)
				if s.Renotify > 0 {
					num = 1 + int(age/s.Renotify.D())
					last, seen := n.sent[k]
					if !seen {
						last = num
					}
					n.sent[k] = max(last, num)
					repeat = num > last
				}
				n.mu.Unlock()
				if !open[s.Name] {
					continue // outside its time period: counted, not sent
				}
				if repeat {
					rev := ev
					rev.Message = fmt.Sprintf("still %s, notification #%d", st.Status, num)
					if s.Rollup == 0 {
						n.deliver(s, []item{{Ev: rev, St: st, N: num}})
					} else {
						n.batch(s, item{Ev: rev, St: st, N: num})
					}
					for i := 0; i < had; i++ {
						n.deliver(tierSub(s, i), []item{{Ev: rev, St: st, N: num, Tier: i + 1, After: s.Escalate[i].After.D()}})
					}
				}
				for i := had; i < reached; i++ {
					after := s.Escalate[i].After.D()
					eev := ev
					eev.Message = fmt.Sprintf("still %s and unacknowledged after %s: escalated", st.Status, shortDur(after))
					n.deliver(tierSub(s, i), []item{{Ev: eev, St: st, N: max(num, 1), Tier: i + 1, After: after}})
				}
			}
		}
	}
	for s, items := range catchUp {
		n.deliver(s, items) // one message with everything still open
	}
	n.mu.Lock()
	for name := range n.open {
		if !open[name] && !slices.ContainsFunc(subs, func(s *config.Subscription) bool { return s.Name == name }) {
			delete(n.open, name)
		}
	}
	for k := range n.sent {
		if !live[k] {
			delete(n.sent, k)
		}
	}
	for k := range n.tiers {
		if !live[k] {
			delete(n.tiers, k)
		}
	}
	n.mu.Unlock()
}

// shortDur is 30m rather than 30m0s.
func shortDur(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// Run flushes rollup batches when their window closes.
func (n *Notifier) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			n.flush(true)
			return
		case <-t.C:
			n.followUp(time.Now())
			n.flush(false)
		}
	}
}

func (n *Notifier) flush(all bool) {
	n.mu.Lock()
	var ready []*batch
	for k, b := range n.batches {
		if all || time.Since(b.first) >= b.sub.Rollup.D() {
			ready = append(ready, b)
			delete(n.batches, k)
		}
	}
	n.mu.Unlock()
	for _, b := range ready {
		n.deliver(b.sub, b.items)
	}
}

// Pending returns how many alerts are waiting in rollup windows.
func (n *Notifier) Pending() map[string]int {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := map[string]int{}
	for _, b := range n.batches {
		out[b.sub.Name] += len(b.items)
	}
	return out
}

func (n *Notifier) event(msg string) {
	log.Printf("notify: %s", msg)
	if n.OnEvent != nil {
		n.OnEvent(engine.Event{Type: "notification", Message: msg})
	}
}

// record logs a notification about the objects in list: which ones, what
// it said about each, and (in ev) where it went and how that went. A
// notification about one object also gets its key, so it shows on that
// object's page; one about several, in one environment, gets that
// environment.
func (n *Notifier) record(ev engine.Event, list []item) {
	log.Printf("notify: %s", ev.Message)
	if n.OnEvent == nil {
		return
	}
	ev.Type = "notification"
	envs := map[string]bool{}
	for _, it := range list {
		what := label(it) + repeatMark(it)
		if it.Tier > 0 && it.Ev.To != status.OK && it.Ev.Type != "ack" {
			what += fmt.Sprintf(" · escalation tier %d", it.Tier)
		}
		ev.Notified = append(ev.Notified, engine.Notified{Key: it.Ev.Key, Host: it.Ev.Host, Env: it.Ev.Env, What: what})
		envs[it.Ev.Env] = true
	}
	if len(list) == 1 {
		it := list[0].Ev
		ev.Key, ev.Kind, ev.Host, ev.Name, ev.From, ev.To = it.Key, it.Kind, it.Host, it.Name, it.From, it.To
	}
	if len(envs) == 1 {
		for e := range envs {
			ev.Env = e
		}
	}
	n.OnEvent(ev)
}

func (n *Notifier) deliver(s *config.Subscription, items []item) {
	n.mu.Lock()
	m := n.model
	n.mu.Unlock()
	if m == nil {
		return
	}
	// Collapse multiple events for the same object to the latest, but keep counts.
	latest := map[string]item{}
	changes := map[string]int{}
	var order []string
	for _, it := range items {
		if _, seen := latest[it.Ev.Key]; !seen {
			order = append(order, it.Ev.Key)
		}
		latest[it.Ev.Key] = it
		changes[it.Ev.Key]++
	}
	var list []item
	for _, k := range order {
		list = append(list, latest[k])
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Ev.To.Rank() > list[j].Ev.To.Rank() })

	if len(s.Webhooks) > 0 {
		n.sendWebhooks(m, s, buildMessage(m, s, list, changes), list)
	}
	if len(s.To) == 0 {
		return
	}
	subject := buildSubject(m, list)
	text, html := renderBody(m, s, list, changes)
	smtpCfg := m.Cfg.Notifications.SMTP
	mail := engine.Event{Channel: "email", Recipients: append([]string{}, s.To...), Subscription: s.Name}
	if smtpCfg.Host == "" {
		mail.Outcome, mail.Message = engine.OutcomeNotSent, fmt.Sprintf("NOT SENT (no SMTP configured) to %s: %s", strings.Join(s.To, ", "), subject)
		n.record(mail, list)
		return
	}
	err := Send(smtpCfg, s.To, subject, text, html)
	n.delivered(err, "email")
	if err != nil {
		mail.Outcome, mail.Message = engine.OutcomeFailed, fmt.Sprintf("FAILED to email %s (%s): %v", strings.Join(s.To, ", "), s.Name, err)
		n.record(mail, list)
		return
	}
	mail.Outcome, mail.Message = engine.OutcomeSent, fmt.Sprintf("emailed %s (%s): %s", strings.Join(s.To, ", "), s.Name, subject)
	n.record(mail, list)
}

func label(it item) string {
	switch it.Ev.Type {
	case "ack":
		return "ACKNOWLEDGED"
	case engine.EventDowntimeStart:
		return "DOWNTIME STARTED"
	case engine.EventDowntimeEnd:
		return "DOWNTIME ENDED"
	}
	if it.Ev.To == status.OK {
		return "RECOVERY"
	}
	return it.Ev.To.String()
}

// repeatMark is " #3" on the third notification of a problem (renotify),
// and says when it was escalated.
func repeatMark(it item) string {
	m := ""
	if it.N > 1 {
		m = fmt.Sprintf(" #%d", it.N)
	}
	if it.Ev.Type == "ack" {
		return " by " + it.Ev.User
	}
	if isDowntime(it.Ev) {
		return ""
	}
	if it.Tier > 0 && it.Ev.To != status.OK {
		m += fmt.Sprintf(" · unacknowledged for %s", shortDur(it.After))
	}
	return m
}

func buildSubject(m *config.Model, list []item) string {
	prefix := "[" + m.Cfg.Server.Title + "]"
	if len(list) > 0 && isDowntime(list[0].Ev) {
		// One downtime: "[IANN] Downtime patching started: 12 objects (prod)".
		envs := map[string]bool{}
		for _, it := range list {
			envs[it.Ev.Env] = true
		}
		var e []string
		for k := range envs {
			e = append(e, k)
		}
		sort.Strings(e)
		what := strings.SplitN(list[0].Ev.Message, " · ", 2)[0] // "downtime NAME started, until …"
		what = strings.ToUpper(what[:1]) + what[1:]
		objs := list[0].Ev.Key
		if len(list) > 1 {
			objs = fmt.Sprintf("%d objects", len(list))
		}
		return fmt.Sprintf("%s %s: %s (%s)", prefix, what, objs, strings.Join(e, ", "))
	}
	if len(list) == 1 {
		it := list[0]
		return fmt.Sprintf("%s %s: %s (%s)%s", prefix, label(it), it.Ev.Key, it.Ev.Env, repeatMark(it))
	}
	counts := map[string]int{}
	envs := map[string]bool{}
	for _, it := range list {
		counts[label(it)]++
		envs[it.Ev.Env] = true
	}
	var parts []string
	for _, l := range []string{"CRITICAL", "UNKNOWN", "WARNING", "ACKNOWLEDGED", "RECOVERY"} {
		if counts[l] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[l], l))
		}
	}
	var e []string
	for k := range envs {
		e = append(e, k)
	}
	sort.Strings(e)
	return fmt.Sprintf("%s %s (%s)", prefix, strings.Join(parts, ", "), strings.Join(e, ", "))
}

var colors = map[string]string{"CRITICAL": "#ef4444", "WARNING": "#f59e0b", "UNKNOWN": "#a855f7", "RECOVERY": "#22c55e", "OK": "#22c55e", "ACKNOWLEDGED": "#60a5fa",
	"DOWNTIME STARTED": "#94a3b8", "DOWNTIME ENDED": "#94a3b8"}

var htmlTmpl = template.Must(template.New("mail").Parse(`<!DOCTYPE html><html><body style="margin:0;background:#0b1020;font-family:-apple-system,Segoe UI,Roboto,sans-serif;color:#e2e8f0">
<div style="max-width:680px;margin:0 auto;padding:24px">
<div style="font-size:20px;font-weight:700;letter-spacing:.5px;margin-bottom:4px">{{.Title}}</div>
<div style="color:#94a3b8;font-size:13px;margin-bottom:20px">{{.Summary}}</div>
{{range .Items}}
<div style="background:#111833;border:1px solid #1e293b;border-left:4px solid {{.Color}};border-radius:10px;padding:14px 16px;margin-bottom:12px">
 <div><span style="background:{{.Color}};color:#0b1020;font-weight:700;font-size:11px;padding:2px 8px;border-radius:999px">{{.Label}}</span>
 <span style="font-weight:600;margin-left:8px">{{.Key}}</span> <span style="color:#64748b;font-size:12px">· {{.Env}}{{if .Changes}} · {{.Changes}} changes{{end}}{{if .Repeat}} · notification {{.Repeat}}{{end}}</span></div>
 <div style="font-family:SFMono-Regular,Menlo,monospace;font-size:12px;color:#cbd5e1;margin-top:8px;white-space:pre-wrap">{{.Output}}</div>
 {{if .Hint}}<div style="margin-top:8px;font-size:12px;color:#fbbf24">💡 {{.Hint}}</div>{{end}}
 {{if .Link}}<div style="margin-top:8px"><a href="{{.Link}}" style="color:#60a5fa;font-size:12px">Open in IANN →</a></div>{{end}}
</div>
{{end}}
<div style="color:#475569;font-size:11px;margin-top:20px">Subscription: {{.Sub}} · {{.Time}}</div>
</div></body></html>`))

func renderBody(m *config.Model, s *config.Subscription, list []item, changes map[string]int) (string, string) {
	base := strings.TrimRight(m.Cfg.Server.BaseURL, "/")
	type row struct {
		Label, Color, Key, Env, Output, Hint, Link, Repeat string
		Changes                                            int
	}
	var rows []row
	var tb strings.Builder
	for _, it := range list {
		l := label(it)
		r := row{Label: l, Color: colors[l], Key: it.Ev.Key, Env: it.Ev.Env, Output: it.St.Output, Hint: it.St.Hint, Repeat: strings.TrimSpace(repeatMark(it))}
		if it.Ev.Type == "ack" || isDowntime(it.Ev) {
			r.Output = it.Ev.Message + " — " + it.St.Output
		}
		if changes[it.Ev.Key] > 1 {
			r.Changes = changes[it.Ev.Key]
		}
		if base != "" {
			r.Link = base + "/#/object/" + it.Ev.Key
		}
		rows = append(rows, r)
		fmt.Fprintf(&tb, "%-9s %s [%s]%s\n          %s\n", l, it.Ev.Key, it.Ev.Env, repeatMark(it), it.St.Output)
		if it.St.Hint != "" {
			fmt.Fprintf(&tb, "          hint: %s\n", it.St.Hint)
		}
		if r.Link != "" {
			fmt.Fprintf(&tb, "          %s\n", r.Link)
		}
		tb.WriteString("\n")
	}
	summary := fmt.Sprintf("%d alert(s)", len(list))
	if s.Rollup > 0 {
		summary += fmt.Sprintf(" rolled up over %s", s.Rollup.D())
	}
	var hb bytes.Buffer
	_ = htmlTmpl.Execute(&hb, map[string]any{"Title": m.Cfg.Server.Title + " alert", "Summary": summary, "Items": rows,
		"Sub": s.Name, "Time": time.Now().Format(time.RFC1123)})
	tb.WriteString("-- \nSubscription: " + s.Name + "\n")
	return tb.String(), hb.String()
}

// Send delivers a multipart email via SMTP.
func Send(c config.SMTP, to []string, subject, text, html string) error {
	port := c.Port
	if port == 0 {
		switch c.TLS {
		case "tls":
			port = 465
		case "none":
			port = 25
		default:
			port = 587
		}
	}
	from := c.From
	if from == "" {
		host, _ := os.Hostname()
		from = "iann@" + host
	}
	pw := c.Password
	if c.PasswordEnv != "" {
		pw = os.Getenv(c.PasswordEnv)
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	boundary := "iann-" + hex.EncodeToString(b)
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nX-Mailer: IANN\r\n",
		from, strings.Join(to, ", "), mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z))
	fmt.Fprintf(&msg, "Content-Type: multipart/alternative; boundary=%s\r\n\r\n", boundary)
	fmt.Fprintf(&msg, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", boundary, strings.ReplaceAll(text, "\n", "\r\n"))
	fmt.Fprintf(&msg, "--%s\r\nContent-Type: text/html; charset=utf-8\r\n\r\n%s\r\n--%s--\r\n", boundary, html, boundary)

	addr := net.JoinHostPort(c.Host, fmt.Sprint(port))
	tlsCfg := &tls.Config{ServerName: c.Host, InsecureSkipVerify: c.Insecure}
	var conn net.Conn
	var err error
	d := net.Dialer{Timeout: 15 * time.Second}
	if c.TLS == "tls" {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, tlsCfg)
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connect %s: %w", addr, err)
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("smtp handshake: %w", err)
	}
	defer cl.Close()
	if c.TLS != "tls" && c.TLS != "none" {
		if okExt, _ := cl.Extension("STARTTLS"); okExt {
			if err := cl.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("STARTTLS: %w", err)
			}
		} else if c.TLS == "starttls" {
			return fmt.Errorf("server %s does not support STARTTLS (set tls: none or tls: tls)", addr)
		}
	}
	if c.User != "" {
		if err := cl.Auth(smtp.PlainAuth("", c.User, pw, c.Host)); err != nil {
			return fmt.Errorf("authentication failed: %w", err)
		}
	}
	if err := cl.Mail(addrOnly(from)); err != nil {
		return fmt.Errorf("MAIL FROM %s: %w", from, err)
	}
	for _, r := range to {
		if err := cl.Rcpt(addrOnly(r)); err != nil {
			return fmt.Errorf("RCPT TO %s: %w", r, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg.Bytes()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}

func addrOnly(a string) string {
	if i := strings.Index(a, "<"); i >= 0 {
		return strings.Trim(a[i:], "<> ")
	}
	return strings.TrimSpace(a)
}

// SendTest sends a test email using the current configuration.
func (n *Notifier) SendTest(to string) error {
	n.mu.Lock()
	m := n.model
	n.mu.Unlock()
	if m == nil || m.Cfg.Notifications.SMTP.Host == "" {
		return fmt.Errorf("no SMTP server configured (notifications.smtp.host)")
	}
	err := Send(m.Cfg.Notifications.SMTP, []string{to}, "["+m.Cfg.Server.Title+"] Test email",
		"This is a test email from IANN. Email delivery works!\n",
		`<div style="font-family:sans-serif;padding:20px"><h2>✅ IANN test email</h2><p>Email delivery works.</p></div>`)
	if err != nil {
		n.event(fmt.Sprintf("FAILED test email to %s: %v", to, err))
		return err
	}
	n.event("sent test email to " + to)
	return nil
}
