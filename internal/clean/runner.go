package clean

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"time"
)

// Runner runs external commands. It is an interface so tests never execute
// real programs.
type Runner interface {
	LookPath(name string) (string, error)
	// Run returns combined stdout and stderr, for showing to the user.
	Run(ctx context.Context, name string, args []string, timeout time.Duration) (string, error)
	// Output returns stdout only, for commands whose output is parsed
	// (path lookups), so warnings on stderr cannot corrupt the result.
	Output(ctx context.Context, name string, args []string, timeout time.Duration) (string, error)
}

// ExecRunner runs commands with os/exec (no shell).
type ExecRunner struct{}

// LookPath implements Runner.
func (ExecRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, name string, args []string, timeout time.Duration) (string, error) {
	var buf bytes.Buffer
	err := execute(ctx, name, args, timeout, &buf, &buf)
	return buf.String(), err
}

// Output implements Runner.
func (ExecRunner) Output(ctx context.Context, name string, args []string, timeout time.Duration) (string, error) {
	var out, errOut bytes.Buffer
	err := execute(ctx, name, args, timeout, &out, &errOut)
	return out.String(), err
}

func execute(ctx context.Context, name string, args []string, timeout time.Duration, stdout, stderr *bytes.Buffer) error {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// Run from a neutral directory so project-local config (.npmrc,
	// go.work, pyproject.toml, ...) in the current directory cannot
	// redirect what a cleanup command acts on.
	cmd.Dir = os.TempDir()
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = nil
	return cmd.Run()
}
