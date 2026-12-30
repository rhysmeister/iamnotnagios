// Package checks executes check commands locally, over SSH, or via
// IANN's built-in check implementations.
package checks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/iann/iann/internal/conn"
	"os/exec"
	"strings"
	"time"

	"github.com/iann/iann/internal/config"
	"github.com/iann/iann/internal/sshx"
	"github.com/iann/iann/internal/status"
)

// Runner executes checks.
type Runner struct {
	Conns *conn.Manager
}

// Exec runs a shell command on the object's execution target.
type Exec func(ctx context.Context, cmd string) (sshx.ExecResult, error)

// Env is what a builtin check receives.
type Env struct {
	Obj    *config.Object
	Model  *config.Model
	Args   map[string]string
	List   []string
	Exec   Exec
	Target string
	// Conn is the host's connection (nil for hosts without one), and Conns
	// runs commands through it: the connection builtin uses them.
	Conn  *config.ConnTarget
	Conns *conn.Manager
}

// Arg returns a named argument, falling back to a positional one and a default.
func (e *Env) Arg(name string, pos int, def string) string {
	if v, ok := e.Args[name]; ok && v != "" {
		return v
	}
	if pos > 0 && pos <= len(e.List) && e.List[pos-1] != "" {
		return e.List[pos-1]
	}
	return def
}

// Run executes the object's check and always returns a populated Result.
func (r *Runner) Run(ctx context.Context, m *config.Model, o *config.Object) (res status.Result) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			res = status.Fail(status.Unknown, status.ErrExec, fmt.Sprintf("internal error in check: %v", p), "this is a bug in IANN, please report it")
		}
		res.Duration = time.Since(start)
		if res.ErrorKind == status.ErrTimeout && res.Hint == "" {
			res.Hint = fmt.Sprintf("The check did not finish within %s. Increase 'timeout' or investigate why it is slow.", o.Timeout)
		}
		if len(res.Output) > 4096 {
			res.Output = res.Output[:4096] + "…"
		}
		if len(res.LongOutput) > 64<<10 {
			res.LongOutput = res.LongOutput[:64<<10] + "…"
		}
	}()

	var target *config.ConnTarget
	if o.Host != "" {
		target = m.HostConn[o.Host]
	}
	exe, where := r.executor(o, target)
	cmd := o.Command
	if cmd.Line != "" {
		line, _ := config.Expand(cmd.Line, o.Macros)
		res = runPlugin(ctx, exe, line)
		res.RanOn, res.Command = where, line
		return res
	}
	fn, ok := builtins[cmd.Builtin]
	if !ok {
		return status.Fail(status.Unknown, status.ErrConfig, "unknown builtin "+cmd.Builtin, "")
	}
	env := &Env{Obj: o, Model: m, Args: map[string]string{}, List: o.Args.List, Exec: exe, Target: where, Conn: target, Conns: r.Conns}
	for k, v := range o.Args.Map {
		env.Args[strings.ToLower(k)] = v
	}
	res = fn(ctx, env)
	if res.RanOn == "" {
		res.RanOn = where
		if config.NetworkBuiltins[cmd.Builtin] {
			res.RanOn = "iann (builtin " + cmd.Builtin + ")"
		}
	}
	if res.Command == "" {
		res.Command = "builtin:" + cmd.Builtin + formatArgs(env.Args, env.List)
	}
	return res
}

func formatArgs(m map[string]string, l []string) string {
	var parts []string
	parts = append(parts, l...)
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func (r *Runner) executor(o *config.Object, t *config.ConnTarget) (Exec, string) {
	if o.RunOn == "remote" && t != nil {
		return func(ctx context.Context, cmd string) (sshx.ExecResult, error) {
			return r.Conns.Run(ctx, t, cmd)
		}, t.String()
	}
	return runLocal, "local"
}

func runLocal(ctx context.Context, cmd string) (sshx.ExecResult, error) {
	c := shellCommand(ctx, cmd)
	c.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	err := c.Run()
	res := sshx.ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
	if ctx.Err() != nil {
		return res, &sshx.Error{Kind: status.ErrTimeout, Msg: "check timed out"}
	}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
			return res, nil
		}
		return res, &sshx.Error{Kind: status.ErrExec, Msg: err.Error()}
	}
	return res, nil
}

// runPlugin runs a Nagios-compatible plugin and classifies failures.
func runPlugin(ctx context.Context, exe Exec, line string) status.Result {
	er, err := exe(ctx, line)
	if err != nil {
		return fromErr(err)
	}
	short, long, perf := status.ParsePluginOutput(er.Stdout)
	res := status.Result{Status: status.FromExitCode(er.ExitCode), Output: short, LongOutput: long, Perfdata: perf,
		ExitCode: er.ExitCode, Stderr: strings.TrimSpace(er.Stderr)}
	bin := strings.Fields(line)
	first := ""
	if len(bin) > 0 {
		first = bin[0]
	}
	switch er.ExitCode {
	case 0, 1, 2:
	case 3:
	case 126:
		res.ErrorKind = status.ErrPerm
		res.Hint = fmt.Sprintf("%q exists but is not executable. Try: chmod +x %s", first, first)
	case 127:
		res.ErrorKind = status.ErrNotFound
		res.Hint = fmt.Sprintf("%q was not found. Is the plugin installed at that path on the target? (e.g. apt install monitoring-plugins)", first)
	default:
		res.ErrorKind = status.ErrExec
		res.Hint = fmt.Sprintf("Exit code %d is not a valid plugin status (0=OK 1=WARNING 2=CRITICAL 3=UNKNOWN); treated as UNKNOWN.", er.ExitCode)
		if er.ExitCode < 0 || er.ExitCode >= 128 {
			res.Hint = fmt.Sprintf("Process killed by signal %d.", er.ExitCode-128)
		}
	}
	if res.Output == "" {
		if res.Stderr != "" {
			res.Output = firstLine(res.Stderr)
		} else {
			res.Output = fmt.Sprintf("(no output, exit code %d)", er.ExitCode)
			if res.ErrorKind == "" {
				res.ErrorKind = status.ErrBadOutput
				res.Hint = "Plugins should print a status line to stdout."
			}
		}
	}
	return res
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func fromErr(err error) status.Result {
	var se *status.ExecError
	if errors.As(err, &se) {
		st := status.Unknown
		if se.Kind == status.ErrTimeout {
			st = status.Critical
		}
		return status.Result{Status: st, Output: se.Msg, ErrorKind: se.Kind, Hint: se.Hint, ExitCode: 3}
	}
	return status.Result{Status: status.Unknown, Output: err.Error(), ErrorKind: status.ErrExec, ExitCode: 3}
}
