package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/engine"
)

// Alert is one state change in a webhook message. Its fields are available
// in a generic webhook's body template as {{.Key}}, {{.State}}, …
type Alert struct {
	Key          string    `json:"key"`
	Kind         string    `json:"kind"`              // host | service
	Host         string    `json:"host,omitempty"`    // empty for standalone services
	Service      string    `json:"service,omitempty"` // empty for hosts
	Environment  string    `json:"environment"`
	State        string    `json:"state"`    // CRITICAL | WARNING | UNKNOWN | RECOVERY | ACKNOWLEDGED | DOWNTIME STARTED | DOWNTIME ENDED
	Previous     string    `json:"previous"` // the status before: OK, WARNING, …
	Output       string    `json:"output"`
	Hint         string    `json:"hint,omitempty"`
	ErrorKind    string    `json:"error_kind,omitempty"`
	Link         string    `json:"link,omitempty"` // needs server.base_url
	NotesURL     string    `json:"notes_url,omitempty"`
	Changes      int       `json:"changes"`              // state changes in the roll-up window (1 when immediate)
	Notification int       `json:"notification"`         // 1 for the first notification of this problem, 2, 3… for repeats (renotify)
	Escalation   int       `json:"escalation,omitempty"` // the escalation tier (1 for the first) this was sent to
	By           string    `json:"by,omitempty"`         // ACKNOWLEDGED: who acknowledged it; DOWNTIME STARTED: who scheduled an ad-hoc downtime
	Comment      string    `json:"comment,omitempty"`    // ACKNOWLEDGED: their comment; DOWNTIME *: the downtime, its end and comment
	Time         time.Time `json:"time"`
}

// Message is what a webhook receives: one alert, or a roll-up of several.
// A generic webhook without a body template is sent this as JSON.
type Message struct {
	Title        string  `json:"title"`   // same as the email subject
	Summary      string  `json:"summary"` // "3 alert(s) rolled up over 5m0s"
	Server       string  `json:"server"`  // server.title
	Subscription string  `json:"subscription"`
	Worst        string  `json:"worst"` // most severe state in Alerts
	Count        int     `json:"count"`
	Alerts       []Alert `json:"alerts"`
	Link         string  `json:"link,omitempty"` // the IANN UI, when server.base_url is set
	Test         bool    `json:"test,omitempty"`
}

func buildMessage(m *config.Model, s *config.Subscription, list []item, changes map[string]int) Message {
	base := strings.TrimRight(m.Cfg.Server.BaseURL, "/")
	msg := Message{Title: buildSubject(m, list), Server: m.Cfg.Server.Title, Subscription: s.Name, Count: len(list), Link: base}
	msg.Summary = fmt.Sprintf("%d alert(s)", len(list))
	if s.Rollup > 0 {
		msg.Summary += fmt.Sprintf(" rolled up over %s", s.Rollup.D())
	}
	worst := -1
	for _, it := range list {
		a := Alert{Key: it.Ev.Key, Kind: it.St.Kind, Host: it.St.Host, Environment: it.Ev.Env, State: label(it), Previous: it.Ev.From.String(),
			Output: it.St.Output, Hint: it.St.Hint, ErrorKind: it.St.ErrorKind, NotesURL: it.St.NotesURL, Changes: changes[it.Ev.Key], Time: it.Ev.Time}
		if a.Changes == 0 {
			a.Changes = 1
		}
		a.Notification = max(it.N, 1)
		a.Escalation = it.Tier
		if it.Ev.Type == "ack" {
			a.By, a.Comment = it.Ev.User, it.St.AckComment
		}
		if isDowntime(it.Ev) {
			a.By, a.Comment = it.Ev.User, it.Ev.Message
		}
		if it.St.Kind == "service" {
			a.Service = it.St.Name
		}
		if base != "" {
			a.Link = base + "/#/object/" + it.Ev.Key
		}
		if a.Time.IsZero() {
			a.Time = time.Now()
		}
		if r := it.Ev.To.Rank(); r > worst {
			worst, msg.Worst = r, a.State
		}
		msg.Alerts = append(msg.Alerts, a)
	}
	return msg
}

func testMessage(m *config.Model, hook string) Message {
	base := strings.TrimRight(m.Cfg.Server.BaseURL, "/")
	return Message{Title: "[" + m.Cfg.Server.Title + "] Test notification", Summary: "Webhook " + hook + " works.", Server: m.Cfg.Server.Title,
		Subscription: "test", Worst: "OK", Count: 1, Link: base, Test: true,
		Alerts: []Alert{{Key: "iann/test", Kind: "service", Host: "iann", Service: "test", Environment: "test", State: "OK", Previous: "OK",
			Output: "This is a test notification from IANN. Webhook delivery works!", Changes: 1, Notification: 1, Time: time.Now(), Link: base}}}
}

// ─────────────────────────────────────────────────────────── payload formats

const maxItems = 10 // alerts shown individually in chat formats; the rest are counted

var colorInt = map[string]int{"CRITICAL": 0xef4444, "WARNING": 0xf59e0b, "UNKNOWN": 0xa855f7, "RECOVERY": 0x22c55e, "OK": 0x22c55e}

func hexColor(state string) string {
	if c, ok := colors[state]; ok {
		return c
	}
	return "#38bdf8"
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func head(a Alert) string { return a.State + " · " + a.Key }

func foot(a Alert) string {
	f := a.Environment
	if a.Changes > 1 {
		f += fmt.Sprintf(" · %d changes", a.Changes)
	}
	return f
}

func shown(msg Message) ([]Alert, int) {
	if len(msg.Alerts) > maxItems {
		return msg.Alerts[:maxItems], len(msg.Alerts) - maxItems
	}
	return msg.Alerts, 0
}

// Payload renders msg in the webhook's format and returns the body and its content type.
func Payload(w *config.Webhook, msg Message) ([]byte, string, error) {
	var v any
	alerts, more := shown(msg)
	switch w.Type {
	case "slack", "mattermost":
		esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
		if w.Type == "mattermost" {
			esc = func(s string) string { return s }
		}
		var att []map[string]any
		for _, a := range alerts {
			text := "```" + esc(trunc(a.Output, 1500)) + "```"
			if a.Hint != "" {
				text += "\n💡 " + esc(a.Hint)
			}
			x := map[string]any{"color": hexColor(a.State), "title": esc(head(a)), "text": text, "footer": esc(foot(a)), "ts": a.Time.Unix(), "mrkdwn_in": []string{"text"}}
			if a.Link != "" {
				x["title_link"] = a.Link
			}
			att = append(att, x)
		}
		if more > 0 {
			att = append(att, map[string]any{"text": fmt.Sprintf("…and %d more", more)})
		}
		v = map[string]any{"text": esc(msg.Title), "attachments": att}
	case "teams":
		style := map[string]string{"CRITICAL": "attention", "WARNING": "warning", "UNKNOWN": "accent", "RECOVERY": "good", "OK": "good"}
		body := []any{
			map[string]any{"type": "TextBlock", "size": "Medium", "weight": "Bolder", "text": msg.Title, "wrap": true},
			map[string]any{"type": "TextBlock", "text": msg.Summary, "isSubtle": true, "spacing": "None", "wrap": true},
		}
		for _, a := range alerts {
			items := []any{
				map[string]any{"type": "TextBlock", "weight": "Bolder", "text": head(a), "wrap": true},
				map[string]any{"type": "TextBlock", "text": trunc(a.Output, 1500), "fontType": "Monospace", "wrap": true, "spacing": "Small"},
			}
			if a.Hint != "" {
				items = append(items, map[string]any{"type": "TextBlock", "text": "💡 " + a.Hint, "wrap": true, "isSubtle": true, "spacing": "Small"})
			}
			items = append(items, map[string]any{"type": "TextBlock", "text": foot(a), "size": "Small", "isSubtle": true, "spacing": "Small"})
			c := map[string]any{"type": "Container", "style": style[a.State], "items": items, "spacing": "Medium"}
			if a.Link != "" {
				c["selectAction"] = map[string]any{"type": "Action.OpenUrl", "url": a.Link}
			}
			body = append(body, c)
		}
		if more > 0 {
			body = append(body, map[string]any{"type": "TextBlock", "text": fmt.Sprintf("…and %d more", more), "isSubtle": true})
		}
		card := map[string]any{"$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "type": "AdaptiveCard", "version": "1.4",
			"msteams": map[string]any{"width": "Full"}, "body": body}
		if msg.Link != "" {
			card["actions"] = []any{map[string]any{"type": "Action.OpenUrl", "title": "Open " + msg.Server, "url": msg.Link}}
		}
		v = map[string]any{"type": "message", "attachments": []any{map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "content": card}}}
	case "discord":
		var emb []map[string]any
		for _, a := range alerts {
			d := "```\n" + strings.ReplaceAll(trunc(a.Output, 1500), "```", "`\u200b``") + "\n```"
			if a.Hint != "" {
				d += "\n💡 " + a.Hint
			}
			e := map[string]any{"title": trunc(head(a), 250), "description": d, "color": colorIntFor(a.State), "footer": map[string]any{"text": foot(a)}, "timestamp": a.Time.UTC().Format(time.RFC3339)}
			if a.Link != "" {
				e["url"] = a.Link
			}
			emb = append(emb, e)
		}
		content := trunc(msg.Title, 1900)
		if more > 0 {
			content += fmt.Sprintf(" (showing %d, %d more)", len(alerts), more)
		}
		v = map[string]any{"content": content, "embeds": emb, "allowed_mentions": map[string]any{"parse": []string{}}}
	case "google_chat":
		var b strings.Builder
		b.WriteString("*" + msg.Title + "*\n")
		for _, a := range alerts {
			fmt.Fprintf(&b, "\n*%s* %s _(%s)_\n```%s```\n", a.State, a.Key, foot(a), trunc(a.Output, 800))
			if a.Hint != "" {
				b.WriteString("💡 " + a.Hint + "\n")
			}
			if a.Link != "" {
				fmt.Fprintf(&b, "<%s|Open in %s>\n", a.Link, msg.Server)
			}
		}
		if more > 0 {
			fmt.Fprintf(&b, "\n…and %d more", more)
		}
		v = map[string]any{"text": trunc(b.String(), 4000)}
	default: // generic
		ct := w.ContentType
		if ct == "" {
			ct = "application/json"
		}
		if w.Body == "" {
			b, err := marshal(msg)
			return b, ct, err
		}
		t, err := config.ParseWebhookBody(w.Name, w.Body)
		if err != nil {
			return nil, "", err
		}
		var buf bytes.Buffer
		if err := t.Execute(&buf, msg); err != nil {
			return nil, "", fmt.Errorf("body template: %w", err)
		}
		return buf.Bytes(), ct, nil
	}
	b, err := marshal(v)
	return b, "application/json", err
}

// marshal encodes JSON without escaping <, > and &, which chat services show literally.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func colorIntFor(state string) int {
	if c, ok := colorInt[state]; ok {
		return c
	}
	return 0x38bdf8
}

// ─────────────────────────────────────────────────────────── delivery

// retryDelays are the waits before the second and third attempt.
var retryDelays = []time.Duration{2 * time.Second, 8 * time.Second}

var httpClient = &http.Client{}

// Post sends msg to the webhook, retrying network errors, 429 and 5xx
// responses. Errors never contain the URL, which usually holds a secret.
func Post(ctx context.Context, w *config.Webhook, msg Message) error {
	target, err := w.TargetURL()
	if err != nil {
		return err
	}
	body, ct, err := Payload(w, msg)
	if err != nil {
		return err
	}
	method := w.Method
	if method == "" {
		method = http.MethodPost
	}
	timeout := w.Timeout.D()
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	var last error
	for attempt := 0; ; attempt++ {
		retry, wait, err := postOnce(ctx, w, method, target, ct, body, timeout)
		if err == nil {
			return nil
		}
		last = err
		if !retry || attempt >= len(retryDelays) {
			break
		}
		if wait == 0 {
			wait = retryDelays[attempt]
		}
		select {
		case <-ctx.Done():
			return last
		case <-time.After(wait):
		}
	}
	return last
}

func postOnce(ctx context.Context, w *config.Webhook, method, target, ct string, body []byte, timeout time.Duration) (retry bool, wait time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return false, 0, errors.New("invalid url")
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("User-Agent", "IANN-webhook")
	for k, v := range w.Headers {
		v, _ = config.ExpandEnvRefs(v)
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL
		}
		return true, 0, err
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return false, 0, nil
	}
	err = fmt.Errorf("HTTP %d", resp.StatusCode)
	if s := strings.TrimSpace(string(snippet)); s != "" {
		err = fmt.Errorf("HTTP %d: %s", resp.StatusCode, trunc(strings.Join(strings.Fields(s), " "), 200))
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		if secs, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil && secs > 0 {
			wait = min(time.Duration(secs)*time.Second, 30*time.Second)
		}
		return true, wait, err
	}
	return false, 0, err
}

func webhookByName(m *config.Model, name string) *config.Webhook {
	for _, w := range m.Cfg.Notifications.Webhooks {
		if w != nil && w.Name == name {
			return w
		}
	}
	return nil
}

// sendWebhooks posts msg to the subscription's webhooks in parallel.
func (n *Notifier) sendWebhooks(m *config.Model, s *config.Subscription, msg Message, list []item) {
	var wg sync.WaitGroup
	hook := func(name, outcome, text string) {
		n.record(engine.Event{Channel: "webhook", Recipients: []string{name}, Subscription: s.Name, Outcome: outcome, Message: text}, list)
	}
	for _, name := range s.Webhooks {
		w := webhookByName(m, name)
		if w == nil {
			hook(name, engine.OutcomeFailed, fmt.Sprintf("FAILED webhook %s (%s): not defined", name, s.Name))
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := Post(context.Background(), w, msg)
			n.delivered(err, "webhook "+w.Name)
			if err != nil {
				hook(w.Name, engine.OutcomeFailed, fmt.Sprintf("FAILED webhook %s (%s): %v", w.Name, s.Name, err))
				return
			}
			hook(w.Name, engine.OutcomeSent, fmt.Sprintf("sent to webhook %s (%s): %s", w.Name, s.Name, msg.Title))
		}()
	}
	wg.Wait()
}

// SendTestWebhook posts a test message to the named webhook.
func (n *Notifier) SendTestWebhook(name string) error {
	n.mu.Lock()
	m := n.model
	n.mu.Unlock()
	if m == nil {
		return fmt.Errorf("no configuration loaded")
	}
	w := webhookByName(m, name)
	if w == nil {
		return fmt.Errorf("no webhook named %q", name)
	}
	if err := Post(context.Background(), w, testMessage(m, name)); err != nil {
		n.event(fmt.Sprintf("FAILED test to webhook %s: %v", name, err))
		return err
	}
	n.event("sent test to webhook " + name)
	return nil
}
