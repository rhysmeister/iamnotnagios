package web

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/iann/iann/internal/auth"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/notify"
)

// routeOut is a notify.Route as a user may see it. Without view_config,
// the addresses of other people are counted, not shown.
type routeOut struct {
	notify.Route
	Hidden    int   `json:"hidden,omitempty"`     // recipients left out of to
	EscHidden []int `json:"esc_hidden,omitempty"` // the same, per escalation tier
}

// notifyRoutes answers "who gets notified about this check?": every subscription
// that matches it, for which kinds of notification, with what stands in
// the way of delivery (no SMTP server, a broken webhook).
func (s *Server) notifyRoutes(w http.ResponseWriter, r *http.Request, u *auth.User) {
	key := r.URL.Query().Get("key")
	sts := s.Engine.States([]string{key})
	if len(sts) == 0 || !u.CanSeeEnv(sts[0].Environment) {
		httpErr(w, http.StatusNotFound, "no such object")
		return
	}
	m := s.Engine.Model()
	full := u.Can(auth.ActViewConfig)
	userOf := func(sub *config.Subscription) string {
		if sub.Src.File != "" {
			return ""
		}
		name, _, _ := strings.Cut(sub.Name, ": ") // AllSubscriptions names them "user: name"
		return name
	}
	out := []routeOut{}
	for _, rt := range s.Notifier.Routes(sts[0], time.Now(), userOf) {
		o := routeOut{Route: rt}
		if !full {
			mine := func(to []string) []string {
				var out []string
				for _, a := range to {
					if u.Email != "" && strings.EqualFold(a, u.Email) {
						out = append(out, a)
					}
				}
				return out
			}
			o.To = mine(rt.To)
			o.Hidden = len(rt.To) - len(o.To)
			if rt.User != "" && rt.User != u.Username {
				o.Subscription, o.User = "another user's subscription", "another user"
			}
			var esc []*config.Escalation
			for _, t := range rt.Escalate {
				to := mine(t.To)
				esc = append(esc, &config.Escalation{After: t.After, To: to, Webhooks: t.Webhooks})
				o.EscHidden = append(o.EscHidden, len(t.To)-len(to))
			}
			o.Escalate = esc
			o.Src = config.Source{}
		}
		out = append(out, o)
	}
	doc := map[string]any{"key": key, "routes": out, "kinds": notify.RouteKinds, "details": full}
	if m != nil {
		doc["smtp_configured"] = m.Cfg.Notifications.SMTP.Host != ""
		broken := map[string]string{}
		for _, o := range out {
			hooks := slices.Clone(o.Webhooks)
			for _, t := range o.Escalate {
				hooks = append(hooks, t.Webhooks...)
			}
			for _, name := range hooks {
				wh := webhookNamed(m, name)
				if wh == nil {
					broken[name] = "not defined in notifications.webhooks"
				} else if _, err := wh.TargetURL(); err != nil {
					broken[name] = err.Error()
				}
			}
		}
		doc["webhook_errors"] = broken
	}
	writeJSON(w, doc)
}

func webhookNamed(m *config.Model, name string) *config.Webhook {
	for _, wh := range m.Cfg.Notifications.Webhooks {
		if wh != nil && wh.Name == name {
			return wh
		}
	}
	return nil
}
