// Package engine schedules checks, tracks state (Nagios-style SOFT/HARD
// states), records events and hot-reloads configuration.
package engine

import (
	"cmp"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iann/iann/internal/conn"
	"github.com/iann/iann/internal/datadir"
	"github.com/iann/iann/internal/downtime"
	"github.com/iann/iann/internal/history"

	"github.com/iann/iann/internal/checks"
	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/kube"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
)

// Point is one entry of an object's state history.
type Point struct {
	T int64         `json:"t"`
	S status.Status `json:"s"`
	D float64       `json:"d"`
}

// State is the live state of one host check or service.
type State struct {
	Key             string        `json:"key"`
	Kind            string        `json:"kind"`
	Name            string        `json:"name"`
	Host            string        `json:"host,omitempty"`
	Environment     string        `json:"environment"`
	Groups          []string      `json:"groups,omitempty"`
	Description     string        `json:"description,omitempty"`
	Notes           string        `json:"notes,omitempty"`
	NotesURL        string        `json:"notes_url,omitempty"`
	CheckName       string        `json:"check"`
	CommandName     string        `json:"command"`
	RunOn           string        `json:"run_on"`
	Interval        float64       `json:"interval"`
	Src             config.Source `json:"src"`
	Profile         string        `json:"profile,omitempty"`
	Status          status.Status `json:"status"`
	StateType       string        `json:"state_type"`
	Attempt         int           `json:"attempt"`
	MaxAttempts     int           `json:"max_attempts"`
	LastCheck       time.Time     `json:"last_check"`
	NextCheck       time.Time     `json:"next_check"`
	LastStateChange time.Time     `json:"last_state_change"`
	LastHardChange  time.Time     `json:"last_hard_change"`
	Output          string        `json:"output"`
	LongOutput      string        `json:"long_output,omitempty"`
	Perfdata        string        `json:"perfdata,omitempty"`
	Perf            []status.Perf `json:"perf,omitempty"`
	Stderr          string        `json:"stderr,omitempty"`
	ExitCode        int           `json:"exit_code"`
	DurationMs      float64       `json:"duration_ms"`
	ErrorKind       string        `json:"error_kind,omitempty"`
	Hint            string        `json:"hint,omitempty"`
	RanOn           string        `json:"ran_on,omitempty"`
	Command         string        `json:"command_line,omitempty"`
	Acked           bool          `json:"acked"`
	AckBy           string        `json:"ack_by,omitempty"`
	AckComment      string        `json:"ack_comment,omitempty"`
	AckTime         time.Time     `json:"ack_time,omitzero"`
	AckExpires      time.Time     `json:"ack_expires,omitzero"`     // zero: until the problem recovers
	AckNotSticky    bool          `json:"ack_not_sticky,omitempty"` // a change of severity removes the ack
	Comments        []Comment     `json:"comments,omitempty"`
	History         []Point       `json:"history,omitempty"`
	// spreadNext: the next check goes at a random point of its interval,
	// so checks started together (IANN starting) don't stay in step.
	spreadNext bool
	Running    bool     `json:"running"`
	HostDown   bool     `json:"host_down"`
	Cluster    string   `json:"cluster,omitempty"`
	Namespace  string   `json:"namespace,omitempty"`
	K8sKind    string   `json:"k8s_kind,omitempty"`
	Passive    bool     `json:"passive,omitempty"`
	Freshness  float64  `json:"freshness,omitempty"` // passive: seconds without a result before it is stale
	DependsOn  []string `json:"depends_on,omitempty"`
	// Downtime names the downtime covering the object now ("ad hoc" for one
	// scheduled at runtime); empty when none.
	Downtime        string    `json:"downtime,omitempty"`
	DowntimeComment string    `json:"downtime_comment,omitempty"`
	DowntimeEnd     time.Time `json:"downtime_end,omitzero"`
	// Notified: the current problem was notified. A recovery during a
	// downtime is sent only then, and a problem still there when a downtime
	// ends is notified only if it was not.
	Notified bool `json:"notified,omitempty"`
	// NotifiedAt: when the current problem was notified; repeats
	// (renotify) count from here.
	NotifiedAt time.Time `json:"notified_at,omitzero"`
	// Held is why the current problem was not notified (a Suppress*
	// reason, not acked). When that stops, it is notified (releaseHeldLocked).
	Held string `json:"held,omitempty"`
	// Unreachable: every parent of the host (or of the service's host) is
	// down. DependencyDown: something in depends_on is a HARD problem.
	// BlockedBy is the root cause: the down parent or dependency.
	// Flapping: its recent results keep changing state; alerts pause.
	Flapping       bool    `json:"flapping,omitempty"`
	FlapPercent    float64 `json:"flap_percent"`
	FlapNotified   bool    `json:"flap_notified,omitempty"` // "started flapping" was sent, so "stopped flapping" is too
	Unreachable    bool    `json:"unreachable,omitempty"`
	DependencyDown bool    `json:"dependency_down,omitempty"`
	BlockedBy      string  `json:"blocked_by,omitempty"`
}

// Event is an entry in the event log.
type Event struct {
	ID        int64         `json:"id"`
	Time      time.Time     `json:"time"`
	Type      string        `json:"type"` // state | ack | config | system | notification | ssh
	Key       string        `json:"key,omitempty"`
	Kind      string        `json:"kind,omitempty"`
	Host      string        `json:"host,omitempty"`
	Name      string        `json:"name,omitempty"`
	Env       string        `json:"environment,omitempty"`
	From      status.Status `json:"from"`
	To        status.Status `json:"to"`
	StateType string        `json:"state_type,omitempty"`
	Output    string        `json:"output,omitempty"`
	User      string        `json:"user,omitempty"`
	Message   string        `json:"message,omitempty"`
	// Suppressed is set on a HARD state event that was not notified, with the
	// reason (SuppressAcked, SuppressHostDown).
	Suppressed string `json:"suppressed,omitempty"`

	// A notification event says what it was about and where it went.
	Notified     []Notified `json:"notified,omitempty"`     // the objects in it, and what it said about each
	Channel      string     `json:"channel,omitempty"`      // email | webhook
	Recipients   []string   `json:"recipients,omitempty"`   // email addresses, or the webhook's name
	Subscription string     `json:"subscription,omitempty"` // the subscription that sent it
	Outcome      string     `json:"outcome,omitempty"`      // sent | failed | not_sent | outside_period
}

// Notified is one object a notification was about.
type Notified struct {
	Key  string `json:"key"`
	Host string `json:"host,omitempty"`
	Env  string `json:"environment,omitempty"`
	What string `json:"what"` // CRITICAL, RECOVERY, ACKNOWLEDGED, "CRITICAL #2 · unacknowledged for 30m"…
}

// About reports whether the event concerns key: the object itself, every
// object on a host (key is the host), or a notification that included it.
func (ev Event) About(key string) bool {
	if ev.Key == key || ev.Host == key {
		return true
	}
	for _, n := range ev.Notified {
		if n.Key == key || n.Host == key {
			return true
		}
	}
	return false
}

// Outcomes of a notification event.
const (
	OutcomeSent          = "sent"
	OutcomeFailed        = "failed"
	OutcomeNotSent       = "not_sent"
	OutcomeOutsidePeriod = "outside_period"
)

// Update is pushed to live subscribers (the web UI).
type Update struct {
	Keys   []string
	Reload bool
	Events []Event
}

// Notifier receives hard state changes.
type Notifier interface {
	Notify(ev Event, st State, m *config.Model)
	Reload(m *config.Model)
}

// GroupNotifier is a Notifier that can send several objects' events as one
// message per subscription (a downtime starting or ending).
type GroupNotifier interface {
	NotifyGroup(evs []Event, sts []State, m *config.Model)
}

// Event types of a downtime starting and ending for one object. They go only
// to the notifier (the event log has one "downtime" event per downtime).
const (
	EventDowntimeStart = "downtime_start"
	EventDowntimeEnd   = "downtime_end"
)

const maxHistory = 120

// savedHistory is how many of those state.json keeps: enough for flap
// detection (flapWindow), small enough that saving 20,000 checks stays fast.
const savedHistory = 30
const maxEvents = 5000

// Engine is the IANN core.
type Engine struct {
	ConfigPath string
	DataDir    string
	Runner     *checks.Runner
	SSH        *sshx.Manager
	Conns      *conn.Manager // every connection type, ssh through SSH
	Notifier   Notifier
	Kube       *kube.Manager
	Downtimes  *downtime.Store // ad-hoc downtimes (data/downtimes.json)

	mu          sync.RWMutex
	model       *config.Model
	base        *config.Model               // the model from configuration files
	dynamic     map[string][]*config.Object // discovered objects, per Kubernetes cluster
	restored    map[string]*State           // saved states of discovered objects, until they reappear
	states      map[string]*State
	events      []Event
	nextEventID int64
	problems    config.Problems
	loadedAt    time.Time
	fingerprint uint64
	dirty       map[string]bool
	newEvents   []Event
	reloadFlag  bool
	saveDirty   bool
	started     time.Time
	activeDT    map[string]string // downtimes in effect: ID → name

	work chan string
	// Health: when the scheduler last ran, workers started and busy, and
	// the last state-save error.
	lastTick  counter
	checksRun counter // results processed, for /metrics and scale tests
	// History is the append-only event and downtime log (data/history).
	History    *history.Store
	historyErr bool
	// Reloads that loaded, and that failed (for /metrics).
	reloadsOK, reloadsFailed counter
	workers                  counter
	busy                     counter
	saveErr                  string
	// NotifyHealth reports failed deliveries in a row and the last error
	// (notify.Notifier.Failures).
	NotifyHealth func() (int, string)
	subsMu       sync.Mutex
	subs         map[chan Update]struct{}
}

// New creates an engine; call Load then Start.
func New(configPath, dataDir string, ssh *sshx.Manager) *Engine {
	cfgDir := configPath
	if fi, err := os.Stat(configPath); err != nil || !fi.IsDir() {
		cfgDir = filepath.Dir(configPath)
	}
	conns := conn.New(ssh)
	var hist *history.Store
	if dataDir != "" {
		var err error
		if hist, err = history.Open(dataDir); err != nil {
			log.Printf("history: %v (events are kept in memory only)", err)
		}
	}
	e := &Engine{History: hist, ConfigPath: configPath, DataDir: dataDir, SSH: ssh, Runner: &checks.Runner{Conns: conns}, Conns: conns, Kube: kube.NewManager(dataDir, cfgDir),
		states: map[string]*State{}, dirty: map[string]bool{}, subs: map[chan Update]struct{}{}, started: time.Now(),
		dynamic: map[string][]*config.Object{}, restored: map[string]*State{}, Downtimes: downtime.Open(dataDir)}
	if hist != nil {
		e.migrateEvents()
	}
	return e
}

// Model returns the current model.
func (e *Engine) Model() *config.Model {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.model
}

// ConfigStatus describes the last configuration load.
type ConfigStatus struct {
	Path     string          `json:"path"`
	Files    []string        `json:"files"`
	LoadedAt time.Time       `json:"loaded_at"`
	Problems config.Problems `json:"problems"`
	Errors   int             `json:"errors"`
	Warnings int             `json:"warnings"`
	Objects  int             `json:"objects"`
	Started  time.Time       `json:"started"`
	Stale    bool            `json:"stale"` // running an older config because the new one has errors
}

func (e *Engine) ConfigStatus() ConfigStatus {
	e.mu.RLock()
	defer e.mu.RUnlock()
	cs := ConfigStatus{Path: e.ConfigPath, LoadedAt: e.loadedAt, Problems: e.problems, Started: e.started}
	cs.Errors = e.problems.Errors()
	cs.Warnings = len(e.problems) - cs.Errors
	cs.Stale = cs.Errors > 0 && e.model != nil
	if e.model != nil {
		cs.Files = e.model.Files
		cs.Objects = len(e.model.Objects)
	}
	return cs
}

// LoadModel loads and resolves configuration from path (plus optional
// extra files, such as the clusters added through the UI) without applying it.
func LoadModel(path string, extra ...string) (*config.Model, config.Problems) {
	cfg, files, probs := config.LoadWith(path, extra...)
	if cfg == nil {
		return nil, probs
	}
	base := path
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		base = filepath.Dir(path)
	}
	probs = append(probs, kube.Prepare(cfg, base)...)
	m := config.Resolve(cfg, files)
	all := append(probs, m.Problems...)
	m.Problems = all
	return m, all
}

// Reload (re)loads configuration. On errors the running config is kept.
func (e *Engine) Reload(by string) config.Problems {
	m, probs := LoadModel(e.ConfigPath, e.ManagedFiles()...)
	e.mu.Lock()
	e.problems = probs
	e.fingerprint = e.computeFingerprint(m)
	if m == nil || probs.HasErrors() {
		e.addEventLocked(Event{Type: "config", User: by, Message: fmt.Sprintf("configuration has %d error(s); still running the previous configuration", probs.Errors())})
		e.reloadsFailed.Add(1)
		e.reloadFlag = true
		e.mu.Unlock()
		for _, p := range probs {
			if p.Severity == "error" {
				log.Printf("config: %s", p)
			}
		}
		return probs
	}
	first := e.model == nil
	e.base = m
	for name := range e.dynamic {
		if _, ok := m.Kube[name]; !ok {
			delete(e.dynamic, name)
		}
	}
	e.model = m.WithDynamic(e.dynamicObjectsLocked())
	e.loadedAt = time.Now()
	e.syncStatesLocked(first)
	msg := fmt.Sprintf("configuration loaded: %d hosts, %d checks", len(m.Hosts), len(m.Objects))
	if len(probs) > 0 {
		msg += fmt.Sprintf(", %d warning(s)", len(probs))
	}
	e.addEventLocked(Event{Type: "config", User: by, Message: msg})
	e.reloadsOK.Add(1)
	e.reloadFlag = true
	e.mu.Unlock()
	if e.SSH != nil {
		e.SSH.SetConfig(m.Cfg.SSH)
	}
	if e.Notifier != nil {
		e.Notifier.Reload(m)
	}
	if e.Kube != nil {
		keep := map[string]bool{}
		for n := range m.Kube {
			keep[n] = true
		}
		e.Kube.Retain(keep)
	}
	if !first {
		e.RefreshDowntimes(time.Now()) // a downtime may have been added, changed or removed
	}
	log.Print(msg)
	return probs
}

func (e *Engine) syncStatesLocked(first bool) {
	now := time.Now()
	seen := map[string]bool{}
	for _, o := range e.model.Objects {
		seen[o.Key] = true
		st, ok := e.states[o.Key]
		if !ok {
			if r, was := e.restored[o.Key]; was {
				st, ok = r, true
				delete(e.restored, o.Key)
			} else {
				st = &State{Key: o.Key, Status: status.Pending, StateType: "HARD", Attempt: 1, Output: "Waiting for first check…"}
			}
			e.states[o.Key] = st
		}
		if st.NextCheck.IsZero() || st.NextCheck.Sub(now) > o.Interval || (ok && st.CommandName != o.CommandName) || st.Status == status.Pending {
			// Spread initial checks so we don't stampede on startup.
			spread := o.Interval
			if spread > 10*time.Second {
				spread = 10 * time.Second
			}
			st.NextCheck = now.Add(time.Duration(rand.Int63n(int64(spread) + 1)))
			st.spreadNext = true
		}
		st.Kind, st.Name, st.Host, st.Environment = o.Kind, o.Name, o.Host, o.Environment
		st.Groups, st.Description, st.Notes, st.NotesURL = o.Groups, o.Description, o.Notes, o.NotesURL
		st.CheckName, st.CommandName, st.RunOn, st.Src, st.Profile = o.CheckName, o.CommandName, o.RunOn, o.Src, o.Profile
		st.Interval = o.Interval.Seconds()
		st.MaxAttempts = o.MaxAttempts
		st.Cluster, st.Namespace, st.K8sKind, st.Passive = o.Cluster, o.Namespace, o.K8sKind, o.Passive && o.Kind != "host"
		st.Freshness = o.Freshness.Seconds()
		st.DependsOn = o.DependsOn
		st.Running = false
		e.dirty[o.Key] = true
	}
	for k := range e.states {
		if !seen[k] {
			delete(e.states, k)
		}
	}
	_ = first
}

// ManagedFileNames are the configuration files IANN maintains itself in its
// data directory: clusters added with "Add cluster" / `iann k8s add`, hosts
// added with the host wizard, and host groups, services and service groups
// added in the web UI.
var ManagedFileNames = []string{"kubernetes.yaml", "hosts.yaml", "objects.yaml"}

// ManagedFiles are extra configuration files maintained by IANN itself.
func (e *Engine) ManagedFiles() []string {
	var out []string
	if e.Kube != nil {
		out = append(out, e.Kube.ManagedFile())
	}
	return append(out, e.HostsFile(), e.ObjectsFile())
}

// ObjectsFile holds the host groups, services and service groups added in
// the web UI.
func (e *Engine) ObjectsFile() string { return filepath.Join(e.DataDir, "objects.yaml") }

// TryManaged loads the configuration as it would be if the managed file
// path contained b (nil: no such file), without changing anything on disk.
// Problems in that file are reported against path.
func (e *Engine) TryManaged(path string, b []byte) (config.Problems, error) {
	files := e.ManagedFiles()
	cand := path
	if b != nil {
		// Not *.yaml: a config directory or an include glob must never pick it up.
		f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".check-*")
		if err != nil {
			return nil, err
		}
		cand = f.Name()
		defer os.Remove(cand)
		if _, err := f.Write(b); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	} else {
		cand = filepath.Join(filepath.Dir(path), ".absent-"+filepath.Base(path)) // skipped: does not exist
	}
	for i, f := range files {
		if f == path {
			files[i] = cand
		}
	}
	_, probs := LoadModel(e.ConfigPath, files...)
	for i := range probs {
		if probs[i].File == cand {
			probs[i].File = path
		}
		probs[i].Message = strings.ReplaceAll(probs[i].Message, cand, path)
	}
	return probs, nil
}

// HostsFile is where hosts registered with the host wizard are kept.
func (e *Engine) HostsFile() string { return filepath.Join(e.DataDir, "hosts.yaml") }

func (e *Engine) dynamicObjectsLocked() []*config.Object {
	var names []string
	for n := range e.dynamic {
		names = append(names, n)
	}
	sort.Strings(names)
	var all []*config.Object
	for _, n := range names {
		all = append(all, e.dynamic[n]...)
	}
	return all
}

// setDynamicLocked replaces the discovered objects of one cluster.
func (e *Engine) setDynamicLocked(cluster string, objs []*config.Object) {
	old := map[string]bool{}
	for _, o := range e.dynamic[cluster] {
		old[o.Key] = true
	}
	added := false
	for _, o := range objs {
		if !old[o.Key] {
			added = true
		}
		delete(old, o.Key)
	}
	e.dynamic[cluster] = objs
	e.model = e.base.WithDynamic(e.dynamicObjectsLocked())
	now := time.Now()
	for _, o := range objs {
		if _, ok := e.states[o.Key]; ok {
			continue
		}
		st, was := e.restored[o.Key]
		if was {
			delete(e.restored, o.Key)
			st.Running = false
		} else {
			st = &State{Key: o.Key, Status: status.Pending, StateType: "HARD", Attempt: 1, Output: "Waiting for first check…", LastStateChange: now}
		}
		st.Kind, st.Name, st.Host, st.Environment = o.Kind, o.Name, o.Host, o.Environment
		st.Groups, st.Description, st.NotesURL = o.Groups, o.Description, o.NotesURL
		st.CheckName, st.CommandName, st.RunOn, st.Src, st.Profile = o.CheckName, o.CommandName, o.RunOn, o.Src, o.Profile
		st.Interval, st.MaxAttempts = o.Interval.Seconds(), o.MaxAttempts
		st.Cluster, st.Namespace, st.K8sKind, st.Passive = o.Cluster, o.Namespace, o.K8sKind, true
		e.states[o.Key] = st
		e.dirty[o.Key] = true
	}
	var gone []string
	for k := range old {
		gone = append(gone, k)
	}
	sort.Strings(gone)
	for _, k := range gone {
		if st := e.states[k]; st != nil {
			if st.Status != status.OK && st.Status != status.Pending {
				e.addEventLocked(Event{Type: "k8s", Key: k, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: st.Status, To: st.Status,
					Message: st.Name + " no longer exists in the cluster; its check was removed"})
			}
			delete(e.states, k)
		}
		e.dirty[k] = true
	}
	if added || len(gone) > 0 {
		e.reloadFlag = true // the UI refetches the object list
	}
}

// collectCluster runs one Kubernetes collection and applies every result.
func (e *Engine) collectCluster(ctx context.Context, name string) {
	m := e.Model()
	if m == nil || e.Kube == nil {
		return
	}
	c := m.Kube[name]
	root := m.ObjByKey[name]
	if c == nil || root == nil {
		return
	}
	start := time.Now()
	ev := e.Kube.Collect(ctx, c)
	dur := time.Since(start)
	stamp := func(r status.Result) status.Result {
		r.Duration = dur
		r.RanOn = "iann → Kubernetes API"
		if ev.Inventory != nil && ev.Inventory.Server != "" {
			r.Command = "read-only collection from " + ev.Inventory.Server
		}
		return r
	}
	if _, collected := ev.Summary["nodes"]; !collected {
		// The API was unreachable. Keep the discovered objects (they show
		// as "cluster down" under the cluster) and report only the cluster.
		e.process(root, stamp(ev.Root))
		return
	}
	var objs []*config.Object
	for _, d := range ev.Dynamic {
		objs = append(objs, &config.Object{Key: d.Key, Kind: "service", Name: d.Name, Host: name, Environment: d.Environment,
			Groups: []string{d.Group}, Description: d.Description, CheckName: "kubernetes", CommandName: "kubernetes", Command: root.Command,
			Interval: root.Interval, RetryInterval: root.RetryInterval, Timeout: root.Timeout, MaxAttempts: root.MaxAttempts,
			RunOn: root.RunOn, Passive: true, Cluster: name, K8sKind: d.K8sKind, Namespace: d.Namespace, Src: root.Src,
			NotesURL: root.NotesURL, Macros: map[string]string{}})
	}
	e.mu.Lock()
	if e.base == nil || e.base.Kube[name] == nil {
		e.mu.Unlock()
		return // the configuration changed while collecting
	}
	e.setDynamicLocked(name, objs)
	m = e.model
	e.mu.Unlock()

	e.process(root, stamp(ev.Root))
	for _, sc := range config.KubeSummaryChecks {
		if o := m.ObjByKey[name+"/"+sc.Name]; o != nil {
			e.process(o, stamp(ev.Summary[sc.Name]))
		}
	}
	for _, d := range ev.Dynamic {
		if o := m.ObjByKey[d.Key]; o != nil {
			e.process(o, stamp(d.Result))
		}
	}
	// Confirm SOFT problems quickly: while any check of the cluster is
	// SOFT, the next collection comes at the retry interval.
	e.mu.Lock()
	soft := false
	for _, st := range e.states {
		if st.Host == name && st.StateType == "SOFT" && st.Status != status.OK {
			soft = true
			break
		}
	}
	if rs := e.states[name]; rs != nil && soft {
		if next := time.Now().Add(root.RetryInterval); next.Before(rs.NextCheck) {
			rs.NextCheck = next
		}
	}
	e.mu.Unlock()
}

// KubeInventory returns the latest inventory of a cluster.
func (e *Engine) KubeInventory(name string) *kube.Inventory {
	if e.Kube == nil {
		return nil
	}
	return e.Kube.Inventory(name)
}

func (e *Engine) computeFingerprint(m *config.Model) uint64 {
	h := fnv.New64a()
	files := []string{e.ConfigPath}
	if m != nil {
		files = append(files, m.Files...)
	}
	dirs := map[string]bool{}
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil {
			fmt.Fprintf(h, "%s|%d|%d;", f, fi.ModTime().UnixNano(), fi.Size())
			if fi.IsDir() {
				dirs[f] = true
			} else {
				dirs[filepath.Dir(f)] = true
			}
		} else {
			fmt.Fprintf(h, "%s|missing;", f)
		}
	}
	var ds []string
	for d := range dirs {
		ds = append(ds, d)
	}
	sort.Strings(ds)
	for _, d := range ds {
		// Detect added/removed files in config dirs.
		_ = filepath.WalkDir(d, func(p string, de os.DirEntry, err error) error {
			if err == nil && !de.IsDir() && (strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml")) {
				if fi, err := de.Info(); err == nil {
					fmt.Fprintf(h, "%s|%d;", p, fi.ModTime().UnixNano())
				}
			}
			return nil
		})
	}
	return h.Sum64()
}

// Start launches the scheduler, workers and background tasks.
func (e *Engine) Start(ctx context.Context) {
	e.loadState()
	workers := 32
	if m := e.Model(); m != nil {
		workers = m.Cfg.Server.Workers
	}
	e.work = make(chan string, workers*4)
	e.workers.Store(int64(workers))
	for i := 0; i < workers; i++ {
		go e.worker(ctx)
	}
	go e.scheduler(ctx)
	go e.broadcaster(ctx)
	go e.watcher(ctx)
	go e.saver(ctx)
	e.RefreshDowntimes(time.Now()) // before the first results, so a restart inside a downtime stays quiet
	go e.downtimer(ctx)
	go e.heartbeat(ctx)
	go e.pruner(ctx)
	e.mu.Lock()
	e.addEventLocked(Event{Type: "system", Message: fmt.Sprintf("IANN started with %d workers", workers)})
	e.mu.Unlock()
}

func (e *Engine) scheduler(ctx context.Context) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		e.lastTick.Store(now.UnixNano())
		var due []string
		e.mu.Lock()
		if e.model == nil {
			e.mu.Unlock()
			continue
		}
		for k, st := range e.states {
			if st.Passive {
				continue // results arrive with their cluster's collection
			}
			if !st.Running && !st.NextCheck.After(now) {
				due = append(due, k)
			}
		}
		sort.Slice(due, func(i, j int) bool { return e.states[due[i]].NextCheck.Before(e.states[due[j]].NextCheck) })
		var queued []string
		for _, k := range due {
			select {
			case e.work <- k:
				e.states[k].Running = true
				queued = append(queued, k)
			default:
			}
		}
		e.mu.Unlock()
		_ = queued
	}
}

func (e *Engine) worker(ctx context.Context) {
	for {
		var key string
		select {
		case <-ctx.Done():
			return
		case key = <-e.work:
		}
		e.mu.RLock()
		m := e.model
		o := m.ObjByKey[key]
		e.mu.RUnlock()
		if o == nil {
			continue
		}
		if o.Internal == "self" {
			e.process(o, e.selfResult())
			continue
		}
		if o.Passive {
			e.collectCluster(ctx, o.Cluster)
			e.mu.Lock()
			if st := e.states[key]; st != nil && st.Running {
				st.Running = false
				st.NextCheck = time.Now().Add(o.Interval)
			}
			e.mu.Unlock()
			continue
		}
		e.busy.Add(1)
		res := e.Runner.Run(ctx, m, o)
		e.busy.Add(-1)
		e.process(o, res)
	}
}

// process applies a check result to the state machine.
func (e *Engine) process(o *config.Object, r status.Result) {
	e.checksRun.Add(1)
	e.mu.Lock()
	st, ok := e.states[o.Key]
	if !ok {
		e.mu.Unlock()
		return
	}
	now := time.Now()
	st.Running = false
	prev, prevType := st.Status, st.StateType
	before := prev
	st.LastCheck = now
	st.Output, st.LongOutput, st.Perfdata, st.Stderr = r.Output, r.LongOutput, r.Perfdata, r.Stderr
	st.Perf = status.ParsePerfdata(r.Perfdata)
	st.ExitCode, st.DurationMs = r.ExitCode, float64(r.Duration.Microseconds())/1000
	st.ErrorKind, st.Hint, st.RanOn, st.Command = r.ErrorKind, r.Hint, r.RanOn, r.Command
	st.MaxAttempts = o.MaxAttempts

	var ev *Event
	newSt := r.Status
	switch {
	case newSt == status.OK:
		if prev != status.OK {
			st.LastStateChange = now
			if prev != status.Pending {
				ev = &Event{Type: "state", StateType: "HARD"}
				if prevType == "SOFT" {
					ev.StateType = "SOFT"
				}
			}
			if prevType == "HARD" || prev == status.Pending {
				st.LastHardChange = now
			}
		}
		st.Status, st.StateType, st.Attempt = status.OK, "HARD", 1
		st.Acked, st.AckBy, st.AckComment, st.AckExpires, st.AckNotSticky = false, "", "", time.Time{}, false
	case prev == status.OK || prev == status.Pending:
		st.LastStateChange = now
		st.Status, st.Attempt = newSt, 1
		if o.MaxAttempts <= 1 {
			st.StateType, st.LastHardChange = "HARD", now
			ev = &Event{Type: "state", StateType: "HARD"}
		} else {
			st.StateType = "SOFT"
			ev = &Event{Type: "state", StateType: "SOFT"}
		}
	case prevType == "SOFT":
		st.Attempt++
		if newSt != prev {
			st.LastStateChange = now
		}
		st.Status = newSt
		if st.Attempt >= o.MaxAttempts {
			st.StateType, st.LastHardChange = "HARD", now
			ev = &Event{Type: "state", StateType: "HARD"}
			prev = status.OK // notify as a new problem
			if e.lastHardStatusLocked(o.Key) != status.OK {
				prev = e.lastHardStatusLocked(o.Key)
			}
		} else if newSt != prev {
			ev = &Event{Type: "state", StateType: "SOFT"}
		}
	default: // HARD problem continues
		st.Attempt = o.MaxAttempts
		if newSt != prev {
			st.Status, st.LastStateChange, st.LastHardChange = newSt, now, now
			ev = &Event{Type: "state", StateType: "HARD"}
		}
	}

	if st.Acked && st.AckNotSticky && isProblem(st.Status) && st.Status != before {
		// A non-sticky ack covers one severity only.
		st.Acked, st.AckBy, st.AckComment, st.AckExpires, st.AckNotSticky = false, "", "", time.Time{}, false
		e.addEventLocked(Event{Type: "ack", Key: o.Key, Kind: o.Kind, Host: o.Host, Name: o.Name, Env: o.Environment, From: before, To: st.Status, Time: now,
			Message: fmt.Sprintf("acknowledgement removed: now %s (it was not sticky)", st.Status)})
	}
	interval := o.Interval
	if st.StateType == "SOFT" && st.Status != status.OK {
		interval = o.RetryInterval
	}
	// small jitter keeps checks from synchronising
	st.NextCheck = now.Add(interval + time.Duration(rand.Int63n(int64(interval)/20+1)))
	if st.spreadNext {
		// After the quick first round: anywhere in the interval, so the
		// load is even from the second round on.
		st.NextCheck = now.Add(interval/10 + time.Duration(rand.Int63n(int64(interval)*9/10+1)))
		st.spreadNext = false
	}
	st.History = append(st.History, Point{T: now.Unix(), S: st.Status, D: st.DurationMs})
	if len(st.History) > maxHistory {
		st.History = st.History[len(st.History)-maxHistory:]
	}
	e.dirty[o.Key] = true
	e.saveDirty = true
	startFlap, stopFlap := updateFlapping(st, o.FlapDetection, o.FlapHigh, o.FlapLow)
	if startFlap || stopFlap {
		msg := fmt.Sprintf("started flapping: %.0f%% of its recent results changed state; alerts pause until it settles", st.FlapPercent)
		if stopFlap {
			msg = fmt.Sprintf("stopped flapping (%.0f%% state changes)", st.FlapPercent)
		}
		e.addEventLocked(Event{Type: "flapping", Key: o.Key, Kind: o.Kind, Host: o.Host, Name: o.Name, Env: o.Environment, From: st.Status, To: st.Status, Time: now, Message: msg})
	}

	var send []pendingNotification
	if ev != nil {
		ev.Key, ev.Kind, ev.Host, ev.Name, ev.Env = o.Key, o.Kind, o.Host, o.Name, o.Environment
		ev.From, ev.To, ev.Output = prev, st.Status, st.Output
		ev.Time = now
		snapshot := *st
		e.flagsLocked(o, &snapshot)
		if startFlap {
			// The change that starts flapping is sent, saying alerts now pause.
			snapshot.Flapping = false
			ev.Message = "started flapping: alerts pause until it settles"
		}
		notify, reason := notifyDecision(*ev, snapshot)
		ev.Suppressed = reason
		e.addEventLocked(*ev)
		switch {
		case notify:
			markNotified(st, now)
		case st.Status == status.OK && reason == SuppressFlapping:
			st.Held = "" // a recovery held while flapping: still Notified, so the end of flapping sends it
		case st.Status == status.OK:
			st.Notified, st.Held = false, ""
		case reason != "" && reason != SuppressAcked:
			st.Held = reason
		}
		if st.Status == status.OK && ev.StateType == "HARD" {
			e.recheckAfterRecoveryLocked(o.Key, now)
		}
		if notify && startFlap {
			st.FlapNotified = true
		}
		if notify && e.Notifier != nil {
			send = append(send, pendingNotification{e.events[len(e.events)-1], snapshot})
		}
		// A host state change affects how its services are displayed.
		if o.Kind == "host" {
			for k, s := range e.states {
				if s.Host == o.Key && s.Kind == "service" {
					e.dirty[k] = true
				}
			}
		}
	}
	if stopFlap {
		send = append(send, e.flapStoppedLocked(o, st, now)...)
	}
	m := e.model
	e.mu.Unlock()
	for _, p := range send {
		e.Notifier.Notify(p.ev, p.st, m)
	}
}

// flapStoppedLocked settles an object that stopped flapping. If "started
// flapping" was sent, "stopped flapping" is sent with the current state;
// otherwise a problem held back while it flapped is released.
func (e *Engine) flapStoppedLocked(o *config.Object, st *State, now time.Time) []pendingNotification {
	if !st.FlapNotified || st.StateType != "HARD" {
		st.FlapNotified = false
		return e.releaseHeldLocked(now)
	}
	st.FlapNotified = false
	ev := Event{Type: "state", StateType: "HARD", Key: o.Key, Kind: o.Kind, Host: o.Host, Name: o.Name, Env: o.Environment,
		From: e.lastNotifiedStatusLocked(o.Key), To: st.Status, Output: st.Output, Time: now, Message: "stopped flapping"}
	snap := *st
	e.flagsLocked(o, &snap)
	snap.Notified = true // the "started flapping" notification is what this closes
	notify, reason := notifyDecision(ev, snap)
	ev.Suppressed = reason
	e.addEventLocked(ev)
	if notify {
		markNotified(st, now)
	} else if reason != "" && reason != SuppressAcked && st.Status != status.OK {
		st.Held = reason
	}
	if notify && e.Notifier != nil {
		return []pendingNotification{{e.events[len(e.events)-1], snap}}
	}
	return nil
}

// markNotified records that the object's current state was notified.
func markNotified(st *State, now time.Time) {
	st.Notified, st.Held = st.Status != status.OK, ""
	if st.Notified {
		st.NotifiedAt = now
	} else {
		st.NotifiedAt = time.Time{}
	}
}

// NotifiedProblems returns the HARD problems that were notified and haven't
// recovered, with their flags (acked, downtime, unreachable…) worked out:
// the notifier repeats and escalates those that Repeatable says may be.
func (e *Engine) NotifiedProblems() []State {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []State
	for k, st := range e.states {
		if !st.Notified || !hardProblem(st) {
			continue
		}
		o := e.model.ObjByKey[k]
		if o == nil {
			continue
		}
		c := *st
		e.flagsLocked(o, &c)
		c.History = nil
		out = append(out, c)
	}
	return out
}

// Repeatable reports whether a notified problem may be notified again
// (renotify, escalation): it is not acknowledged, in a downtime, flapping,
// unreachable or waiting for a dependency or its host.
func Repeatable(st State) bool {
	return !st.Acked && st.Downtime == "" && !st.Flapping && !st.Unreachable && !st.DependencyDown && !st.HostDown
}

// lastNotifiedStatusLocked is the state last notified for key.
func (e *Engine) lastNotifiedStatusLocked(key string) status.Status {
	for i := len(e.events) - 1; i >= 0; i-- {
		ev := e.events[i]
		if ev.Key == key && ev.Type == "state" && ev.StateType == "HARD" && ev.Suppressed == "" {
			return ev.To
		}
	}
	return status.OK
}

// lastHardStatusLocked finds the last hard state recorded for key.
func (e *Engine) lastHardStatusLocked(key string) status.Status {
	for i := len(e.events) - 1; i >= 0; i-- {
		ev := e.events[i]
		if ev.Key == key && ev.Type == "state" && ev.StateType == "HARD" {
			return ev.To
		}
	}
	return status.OK
}

func (e *Engine) hostDownLocked(o *config.Object) bool {
	if o.Kind != "service" || o.Host == "" {
		return false
	}
	h, ok := e.states[o.Host]
	return ok && h.Status == status.Critical && h.StateType == "HARD"
}

func (e *Engine) addEventLocked(ev Event) {
	e.nextEventID++
	ev.ID = e.nextEventID
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	e.appendHistory(history.Events, ev.Time, ev)
	e.events = append(e.events, ev)
	if len(e.events) > maxEvents {
		e.events = e.events[len(e.events)-maxEvents:]
	}
	e.newEvents = append(e.newEvents, ev)
	e.saveDirty = true
}

// ChecksRun is how many check results IANN has processed since it started.
func (e *Engine) ChecksRun() int64 { return e.checksRun.Load() }

// AddEvent records an event (used by notifier and web actions).
func (e *Engine) AddEvent(ev Event) {
	e.mu.Lock()
	e.addEventLocked(ev)
	e.mu.Unlock()
}

// Recheck schedules immediate checks for the given keys.
func (e *Engine) Recheck(keys ...string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	now := time.Now()
	for _, k := range keys {
		if st, ok := e.states[k]; ok {
			if st.Passive && st.Cluster == "" {
				continue // nothing to run: results are submitted
			}
			if st.Passive && st.Cluster != "" {
				if rs := e.states[st.Cluster]; rs != nil {
					rs.NextCheck = now
				}
			} else {
				st.NextCheck = now
			}
			e.dirty[k] = true
			n++
		}
	}
	return n
}

// RecheckHostPort rechecks every remote object on hosts using hostPort.
func (e *Engine) RecheckHostPort(hostPort string) {
	m := e.Model()
	if m == nil {
		return
	}
	var keys []string
	for _, o := range m.Objects {
		if t := m.HostSSH[o.Host]; t != nil && t.HostPort() == hostPort {
			keys = append(keys, o.Key)
		}
	}
	e.Recheck(keys...)
}

// AckOptions are the choices made when acknowledging a problem.
type AckOptions struct {
	Comment string
	Expires time.Time // zero: until the problem recovers
	Sticky  bool      // keep the ack when the severity changes (WARNING ↔ CRITICAL)
}

// Ack acknowledges a problem (sticky, until it recovers) or removes the
// acknowledgement.
func (e *Engine) Ack(key, user, comment string, ack bool) error {
	if !ack {
		return e.Unack(key, user)
	}
	return e.AckWith(key, user, AckOptions{Comment: comment, Sticky: true})
}

// AckWith acknowledges a problem: its notifications stop until it recovers,
// the ack expires or (not sticky) its severity changes. Subscriptions with
// states: [ACK] are told.
func (e *Engine) AckWith(key, user string, opt AckOptions) error {
	e.mu.Lock()
	st, ok := e.states[key]
	if !ok {
		e.mu.Unlock()
		return fmt.Errorf("unknown object %q", key)
	}
	if st.Status == status.OK || st.Status == status.Pending {
		e.mu.Unlock()
		return fmt.Errorf("%s is not in a problem state", key)
	}
	if !opt.Expires.IsZero() && !opt.Expires.After(time.Now()) {
		e.mu.Unlock()
		return fmt.Errorf("the acknowledgement would already have expired")
	}
	now := time.Now()
	st.Acked, st.AckBy, st.AckComment, st.AckTime = true, user, opt.Comment, now
	st.AckExpires, st.AckNotSticky = opt.Expires, !opt.Sticky
	msg := "acknowledged"
	if opt.Comment != "" {
		msg += ": " + opt.Comment
	}
	if !opt.Expires.IsZero() {
		msg += fmt.Sprintf(" (until %s)", opt.Expires.Local().Format("Mon 15:04"))
	}
	e.dirty[key] = true
	ev := Event{Type: "ack", Key: key, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: st.Status, To: st.Status, User: user, Message: msg, Time: now, Output: st.Output}
	e.addEventLocked(ev)
	snap := *st
	if e.model != nil {
		if o := e.model.ObjByKey[key]; o != nil {
			e.flagsLocked(o, &snap)
		}
	}
	m, n := e.model, e.Notifier
	e.mu.Unlock()
	if n != nil {
		n.Notify(ev, snap, m)
	}
	return nil
}

// Unack removes an acknowledgement.
func (e *Engine) Unack(key, user string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.states[key]
	if !ok {
		return fmt.Errorf("unknown object %q", key)
	}
	st.Acked, st.AckBy, st.AckComment, st.AckExpires, st.AckNotSticky = false, "", "", time.Time{}, false
	e.dirty[key] = true
	e.addEventLocked(Event{Type: "ack", Key: key, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: st.Status, To: st.Status, User: user, Message: "removed acknowledgement"})
	return nil
}

// expireAcksLocked removes acknowledgements whose time is up. A problem
// nobody was told about is then held as "acked", so releaseHeldLocked
// notifies it.
func (e *Engine) expireAcksLocked(now time.Time) {
	for k, st := range e.states {
		if !st.Acked || st.AckExpires.IsZero() || now.Before(st.AckExpires) {
			continue
		}
		st.Acked, st.AckBy, st.AckComment, st.AckExpires, st.AckNotSticky = false, "", "", time.Time{}, false
		if hardProblem(st) && !st.Notified {
			st.Held = SuppressAcked
		}
		e.dirty[k] = true
		e.addEventLocked(Event{Type: "ack", Key: k, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: st.Status, To: st.Status, Time: now, Message: "acknowledgement expired"})
	}
}

// Comment is a note on a host or service, kept with its state and logged.
type Comment struct {
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
	User string    `json:"user"`
	Text string    `json:"text"`
}

const maxComments = 50

// AddComment adds a comment to an object.
func (e *Engine) AddComment(key, user, text string) (Comment, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Comment{}, fmt.Errorf("the comment is empty")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.states[key]
	if !ok {
		return Comment{}, fmt.Errorf("unknown object %q", key)
	}
	b := make([]byte, 6)
	_, _ = crand.Read(b)
	c := Comment{ID: hex.EncodeToString(b), Time: time.Now(), User: user, Text: text}
	st.Comments = append(st.Comments, c)
	if len(st.Comments) > maxComments {
		st.Comments = st.Comments[len(st.Comments)-maxComments:]
	}
	e.dirty[key] = true
	e.addEventLocked(Event{Type: "comment", Key: key, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: st.Status, To: st.Status, User: user, Message: text})
	return c, nil
}

// DeleteComment removes a comment from an object.
func (e *Engine) DeleteComment(key, id, user string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	st, ok := e.states[key]
	if !ok {
		return fmt.Errorf("unknown object %q", key)
	}
	for i, c := range st.Comments {
		if c.ID == id {
			st.Comments = slices.Delete(st.Comments, i, i+1)
			e.dirty[key] = true
			e.addEventLocked(Event{Type: "comment", Key: key, Kind: st.Kind, Host: st.Host, Name: st.Name, Env: st.Environment, From: st.Status, To: st.Status, User: user, Message: "deleted comment: " + c.Text})
			return nil
		}
	}
	return fmt.Errorf("no comment %q on %s", id, key)
}

// Snapshot is a consistent copy of the model and states.
type Snapshot struct {
	Model  *config.Model
	States map[string]State
	Events []Event
}

// Snapshot returns copies of all states and recent events.
func (e *Engine) Snapshot(withEvents int) Snapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()
	s := Snapshot{Model: e.model, States: make(map[string]State, len(e.states))}
	for k, st := range e.states {
		c := *st
		if e.model != nil {
			if o := e.model.ObjByKey[k]; o != nil {
				e.flagsLocked(o, &c)
			}
		}
		s.States[k] = c
	}
	if withEvents > 0 {
		start := len(e.events) - withEvents
		if start < 0 {
			start = 0
		}
		s.Events = append([]Event{}, e.events[start:]...)
	}
	return s
}

// States returns copies of the requested states.
func (e *Engine) States(keys []string) []State {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]State, 0, len(keys))
	for _, k := range keys {
		if st, ok := e.states[k]; ok {
			c := *st
			if o := e.model.ObjByKey[k]; o != nil {
				e.flagsLocked(o, &c)
			}
			out = append(out, c)
		}
	}
	return out
}

// Events returns events, newest last, optionally filtered by key.
func (e *Engine) Events(limit int, key string) []Event {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var out []Event
	for i := len(e.events) - 1; i >= 0 && len(out) < limit; i-- {
		ev := e.events[i]
		if key == "" || ev.Key == key || (ev.Host == key && key != "") {
			out = append(out, ev)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// Subscribe registers a live update channel.
func (e *Engine) Subscribe() chan Update {
	ch := make(chan Update, 16)
	e.subsMu.Lock()
	e.subs[ch] = struct{}{}
	e.subsMu.Unlock()
	return ch
}

// Unsubscribe removes a live update channel.
func (e *Engine) Unsubscribe(ch chan Update) {
	e.subsMu.Lock()
	delete(e.subs, ch)
	e.subsMu.Unlock()
}

func (e *Engine) broadcaster(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		e.mu.Lock()
		if len(e.dirty) == 0 && len(e.newEvents) == 0 && !e.reloadFlag {
			e.mu.Unlock()
			continue
		}
		u := Update{Reload: e.reloadFlag, Events: e.newEvents}
		for k := range e.dirty {
			u.Keys = append(u.Keys, k)
		}
		e.dirty = map[string]bool{}
		e.newEvents = nil
		e.reloadFlag = false
		e.mu.Unlock()
		e.subsMu.Lock()
		for ch := range e.subs {
			select {
			case ch <- u:
			default: // slow client; it will resync on reconnect
			}
		}
		e.subsMu.Unlock()
	}
}

func (e *Engine) watcher(ctx context.Context) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		e.mu.RLock()
		fp, m := e.fingerprint, e.model
		e.mu.RUnlock()
		if e.computeFingerprint(m) != fp {
			log.Printf("config: change detected, reloading")
			e.Reload("auto-reload")
		}
	}
}

type persisted struct {
	// Version 1 tracks State.Notified and State.Held. Version 2 keeps the
	// events in the history (data/history), not here.
	Version int               `json:"version"`
	States  map[string]*State `json:"states"`
	Events  []Event           `json:"events,omitempty"` // read from version 1 and older, to move them
	NextID  int64             `json:"next_id"`
}

func (e *Engine) statePath() string { return filepath.Join(e.DataDir, datadir.State.Name) }

func (e *Engine) loadState() {
	b, err := datadir.Read(e.DataDir, datadir.State)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("state: %v (starting fresh)", err)
		}
		return
	}
	var p persisted
	if err := json.Unmarshal(b, &p); err != nil {
		log.Printf("state: cannot parse %s: %v (starting fresh)", e.statePath(), err)
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, st := range p.States {
		if p.Version == 0 && hardProblem(st) && st.Held == "" {
			st.Notified, st.NotifiedAt = true, st.LastStateChange // saved before IANN tracked it: assume the problem was notified, so its recovery is sent
		}
		if cur, ok := e.states[k]; ok {
			st.Running = false
			// keep metadata from current config
			st.Kind, st.Name, st.Host, st.Environment, st.Groups = cur.Kind, cur.Name, cur.Host, cur.Environment, cur.Groups
			st.Description, st.Notes, st.NotesURL, st.CheckName, st.CommandName = cur.Description, cur.Notes, cur.NotesURL, cur.CheckName, cur.CommandName
			st.RunOn, st.Interval, st.Src, st.MaxAttempts, st.Profile = cur.RunOn, cur.Interval, cur.Src, cur.MaxAttempts, cur.Profile
			st.Cluster, st.Namespace, st.K8sKind, st.Passive = cur.Cluster, cur.Namespace, cur.K8sKind, cur.Passive
			st.Freshness = cur.Freshness
			st.DependsOn = cur.DependsOn
			if st.NextCheck.Before(time.Now()) || st.NextCheck.Sub(time.Now()) > time.Duration(st.Interval*float64(time.Second)) {
				st.NextCheck, st.spreadNext = cur.NextCheck, true // overdue after a stop: the quick first round, then spread out
			}
			e.states[k] = st
		} else if st.Passive && st.Cluster != "" {
			// A discovered Kubernetes object: keep its history until the
			// first collection rediscovers it.
			st.Running = false
			e.restored[k] = st
		}
	}
	e.nextEventID = max(e.nextEventID, p.NextID) // events may have been recorded since New
	if e.History == nil {
		e.events = append(p.Events, e.events...)
		return
	}
	e.loadRecentEventsLocked() // events in an older state.json were moved by New (migrateEvents)
}

// migrateEvents runs in New, before any event is recorded: it moves the
// events of a state.json written before the history existed into the
// history (skipping those already there, if a start was interrupted), and
// sets the next event id past every id in use.
func (e *Engine) migrateEvents() {
	var newest Event
	_ = e.History.Scan(history.Events, time.Time{}, time.Time{}, true, func(l []byte) bool {
		_ = json.Unmarshal(l, &newest)
		return false
	})
	e.nextEventID = newest.ID
	b, err := datadir.Read(e.DataDir, datadir.State)
	if err != nil {
		return
	}
	var p persisted
	if json.Unmarshal(b, &p) != nil {
		return
	}
	e.nextEventID = max(e.nextEventID, p.NextID)
	if len(p.Events) == 0 {
		return
	}
	have := map[int64]bool{}
	_ = e.History.Scan(history.Events, p.Events[0].Time, time.Time{}, false, func(l []byte) bool {
		var ev Event
		if json.Unmarshal(l, &ev) == nil {
			have[ev.ID] = true
		}
		return true
	})
	n := 0
	for _, ev := range p.Events {
		e.nextEventID = max(e.nextEventID, ev.ID)
		if !have[ev.ID] {
			e.appendHistory(history.Events, ev.Time, ev)
			n++
		}
	}
	if n > 0 {
		log.Printf("state: moved %d events to %s", n, filepath.Join(e.DataDir, history.Dir))
	}
}

// loadRecentEventsLocked fills the in-memory event log (the newest
// maxEvents) from the history.
func (e *Engine) loadRecentEventsLocked() {
	var evs []Event
	_ = e.History.Scan(history.Events, time.Time{}, time.Time{}, true, func(l []byte) bool {
		var ev Event
		if json.Unmarshal(l, &ev) == nil {
			evs = append(evs, ev)
		}
		return len(evs) < maxEvents
	})
	slices.Reverse(evs)
	slices.SortStableFunc(evs, func(a, b Event) int { return cmp.Compare(a.ID, b.ID) }) // a migrated day has older ids after newer ones
	e.events = evs
	for _, ev := range evs {
		e.nextEventID = max(e.nextEventID, ev.ID) // state.json may be older than the history
	}
}

// appendHistory writes v to a history stream, logging the first failure.
func (e *Engine) appendHistory(stream string, t time.Time, v any) {
	b, err := json.Marshal(v)
	if err == nil {
		err = e.History.Append(stream, t, b)
	}
	if err != nil && !e.historyErr {
		log.Printf("history: %v", err)
		e.historyErr = true
	}
}

// Save persists state and events to disk.
func (e *Engine) Save() {
	e.mu.Lock()
	p := persisted{Version: 2, States: map[string]*State{}, NextID: e.nextEventID}
	for k, st := range e.states {
		c := *st
		if len(c.History) > savedHistory {
			c.History = c.History[len(c.History)-savedHistory:]
		}
		p.States[k] = &c
	}
	e.saveDirty = false
	b, err := json.Marshal(p)
	e.mu.Unlock()
	if err != nil {
		log.Printf("state: %v", err)
		return
	}
	err = datadir.Write(e.DataDir, datadir.State, json.RawMessage(b))
	e.mu.Lock()
	e.saveErr = ""
	if err != nil {
		e.saveErr = err.Error()
	}
	e.mu.Unlock()
	if err != nil {
		log.Printf("state: write: %v", err)
	}
}

func (e *Engine) saver(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.Save()
			return
		case <-t.C:
			e.mu.RLock()
			d := e.saveDirty
			e.mu.RUnlock()
			if d {
				e.Save()
			}
		}
	}
}

// RunOnce executes a single object's check synchronously (CLI / "test" button).
func (e *Engine) RunOnce(ctx context.Context, key string) (status.Result, *config.Object, error) {
	m := e.Model()
	if m == nil {
		return status.Result{}, nil, fmt.Errorf("no configuration loaded")
	}
	o := m.ObjByKey[key]
	if o == nil {
		return status.Result{}, nil, fmt.Errorf("unknown object %q", key)
	}
	if o.Internal == "self" {
		return e.selfResult(), o, nil
	}
	if o.Passive && o.Cluster == "" {
		return status.Result{}, o, fmt.Errorf("%s is passive: IANN runs nothing for it; results are submitted (POST /api/v1/results or iann submit)", key)
	}
	if o.Passive {
		c := m.Kube[o.Cluster]
		if c == nil || e.Kube == nil {
			return status.Result{}, o, fmt.Errorf("cluster %q is not configured", o.Cluster)
		}
		start := time.Now()
		ev := e.Kube.Collect(ctx, c)
		r, found := ev.Root, key == o.Cluster
		if s, ok := ev.Summary[strings.TrimPrefix(key, o.Cluster+"/")]; ok && !found {
			r, found = s, true
		}
		for _, d := range ev.Dynamic {
			if !found && d.Key == key {
				r, found = d.Result, true
			}
		}
		if !found && r.Status == status.OK {
			r = status.Fail(status.Unknown, status.ErrK8s, "the object no longer exists in the cluster", "")
		}
		r.Duration, r.RanOn = time.Since(start), "iann → Kubernetes API"
		return r, o, nil
	}
	return e.Runner.Run(ctx, m, o), o, nil

}

// SetModel installs a model directly (used by the CLI test command).
func (e *Engine) SetModel(m *config.Model) {
	e.mu.Lock()
	e.model, e.base = m, m
	e.mu.Unlock()
}
