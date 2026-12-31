// Package status defines the Nagios-style check states and plugin output parsing.
package status

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Status is a Nagios compatible state: OK, WARNING, CRITICAL, UNKNOWN.
type Status int

const (
	Pending  Status = -1
	OK       Status = 0
	Warning  Status = 1
	Critical Status = 2
	Unknown  Status = 3
)

func (s Status) String() string {
	switch s {
	case OK:
		return "OK"
	case Warning:
		return "WARNING"
	case Critical:
		return "CRITICAL"
	case Unknown:
		return "UNKNOWN"
	default:
		return "PENDING"
	}
}

// Rank orders states by severity for "worst of" aggregation and sorting.
// CRITICAL > UNKNOWN > WARNING > PENDING > OK
func (s Status) Rank() int {
	switch s {
	case Critical:
		return 4
	case Unknown:
		return 3
	case Warning:
		return 2
	case Pending:
		return 1
	default:
		return 0
	}
}

// Worst returns the most severe of a and b.
func Worst(a, b Status) Status {
	if b.Rank() > a.Rank() {
		return b
	}
	return a
}

// Parse converts a name ("ok", "WARNING", "crit") into a Status.
func Parse(s string) (Status, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "OK", "0", "UP", "RECOVERY":
		return OK, nil
	case "WARNING", "WARN", "1":
		return Warning, nil
	case "CRITICAL", "CRIT", "2", "DOWN":
		return Critical, nil
	case "UNKNOWN", "3":
		return Unknown, nil
	case "PENDING":
		return Pending, nil
	}
	return Unknown, fmt.Errorf("unknown state %q (use OK, WARNING, CRITICAL or UNKNOWN)", s)
}

// FromExitCode maps a plugin exit code to a Status (Nagios plugin API).
func FromExitCode(code int) Status {
	switch code {
	case 0:
		return OK
	case 1:
		return Warning
	case 2:
		return Critical
	default:
		return Unknown
	}
}

func (s Status) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

func (s *Status) UnmarshalJSON(b []byte) error {
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return err
	}
	v, err := Parse(str)
	*s = v
	return err
}

// Error kinds make failures easy to classify and explain in the UI.
const (
	ErrNone      = ""
	ErrTimeout   = "timeout"
	ErrNotFound  = "command_not_found"
	ErrPerm      = "permission_denied"
	ErrExec      = "exec_error"
	ErrSSHAuth   = "ssh_auth"
	ErrSSHKey    = "ssh_host_key"
	ErrSSHDial   = "ssh_connect"
	ErrConnAuth  = "conn_auth"    // docker, kubectl or winrm: credentials rejected
	ErrConnDial  = "conn_connect" // docker, kubectl or winrm: cannot reach the target
	ErrNetwork   = "network"
	ErrConfig    = "config"
	ErrBadOutput = "bad_output"
	ErrK8sAuth   = "k8s_auth"      // the API server rejected IANN's credentials
	ErrK8sRBAC   = "k8s_forbidden" // authenticated, but RBAC denies a read
	ErrK8sAPI    = "k8s_api"       // the API server answered with an error
	ErrK8s       = "k8s_workload"  // a Kubernetes object is unhealthy (reason in output)
	ErrStale     = "stale"         // a passive service received no result within its freshness
)

// Result is the outcome of one check execution.
type Result struct {
	Status     Status        `json:"status"`
	Output     string        `json:"output"`
	LongOutput string        `json:"long_output,omitempty"`
	Perfdata   string        `json:"perfdata,omitempty"`
	ExitCode   int           `json:"exit_code"`
	Duration   time.Duration `json:"duration"`
	Stderr     string        `json:"stderr,omitempty"`
	ErrorKind  string        `json:"error_kind,omitempty"`
	Hint       string        `json:"hint,omitempty"`
	RanOn      string        `json:"ran_on,omitempty"`
	Command    string        `json:"command,omitempty"`
}

// Fail builds an UNKNOWN/CRITICAL result describing an execution error.
func Fail(st Status, kind, output, hint string) Result {
	return Result{Status: st, Output: output, ErrorKind: kind, Hint: hint, ExitCode: int(st)}
}

// ParsePluginOutput splits Nagios plugin output into the short text, long
// text and performance data parts.
//
//	TEXT OUTPUT | OPTIONAL PERFDATA
//	LONG TEXT LINE 1
//	LONG TEXT LINE 2 | PERFDATA LINE 2
//	PERFDATA LINE 3
func ParsePluginOutput(out string) (short, long, perf string) {
	out = strings.TrimRight(strings.ReplaceAll(out, "\r\n", "\n"), "\n ")
	if out == "" {
		return "", "", ""
	}
	lines := strings.Split(out, "\n")
	first := lines[0]
	var perfParts []string
	if i := strings.Index(first, "|"); i >= 0 {
		perfParts = append(perfParts, strings.TrimSpace(first[i+1:]))
		first = first[:i]
	}
	short = strings.TrimSpace(first)
	var longLines []string
	inPerf := false
	for _, l := range lines[1:] {
		if inPerf {
			perfParts = append(perfParts, strings.TrimSpace(l))
			continue
		}
		if i := strings.Index(l, "|"); i >= 0 {
			longLines = append(longLines, l[:i])
			perfParts = append(perfParts, strings.TrimSpace(l[i+1:]))
			inPerf = true
			continue
		}
		longLines = append(longLines, l)
	}
	long = strings.TrimSpace(strings.Join(longLines, "\n"))
	perf = strings.TrimSpace(strings.Join(perfParts, " "))
	return
}

// Perf is a single parsed performance data metric.
type Perf struct {
	Label string   `json:"label"`
	Value float64  `json:"value"`
	UOM   string   `json:"uom,omitempty"`
	Warn  string   `json:"warn,omitempty"`
	Crit  string   `json:"crit,omitempty"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
}

// ParsePerfdata parses "label=value[UOM];[warn];[crit];[min];[max]" entries.
func ParsePerfdata(p string) []Perf {
	var res []Perf
	for _, tok := range splitPerf(p) {
		eq := strings.LastIndex(tok, "=")
		if eq <= 0 {
			continue
		}
		label := strings.Trim(tok[:eq], "'")
		fields := strings.Split(tok[eq+1:], ";")
		val, uom := splitUOM(fields[0])
		v, err := strconv.ParseFloat(val, 64)
		if err != nil {
			continue
		}
		pf := Perf{Label: label, Value: v, UOM: uom}
		if len(fields) > 1 {
			pf.Warn = fields[1]
		}
		if len(fields) > 2 {
			pf.Crit = fields[2]
		}
		if len(fields) > 3 {
			if f, err := strconv.ParseFloat(fields[3], 64); err == nil {
				pf.Min = &f
			}
		}
		if len(fields) > 4 {
			if f, err := strconv.ParseFloat(fields[4], 64); err == nil {
				pf.Max = &f
			}
		}
		res = append(res, pf)
	}
	return res
}

func splitPerf(p string) []string {
	var toks []string
	var cur strings.Builder
	inQuote := false
	for _, r := range p {
		switch {
		case r == '\'':
			inQuote = !inQuote
			cur.WriteRune(r)
		case r == ' ' && !inQuote:
			if cur.Len() > 0 {
				toks = append(toks, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		toks = append(toks, cur.String())
	}
	return toks
}

func splitUOM(s string) (string, string) {
	i := len(s)
	for i > 0 {
		c := s[i-1]
		if (c >= '0' && c <= '9') || c == '.' {
			break
		}
		i--
	}
	return s[:i], s[i:]
}
