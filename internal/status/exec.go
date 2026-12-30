package status

// ExecResult is the raw outcome of a command run on a check's target,
// whatever the connection (local, ssh, docker, kubectl, winrm).
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// ExecError is a classified failure to run a command (could not connect,
// authentication failed, timed out…) with an operator-friendly hint. A
// command that ran and exited non-zero is not an ExecError.
type ExecError struct {
	Kind string
	Msg  string
	Hint string
}

func (e *ExecError) Error() string { return e.Msg }

// DiagStep is one step of a connection diagnosis (Diagnose in the UI).
type DiagStep struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	Hint   string `json:"hint,omitempty"`
}
