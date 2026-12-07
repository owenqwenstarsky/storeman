package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/format"
)

func isTTY(f *os.File) bool { return term.IsTerminal(f.Fd()) }

// interactive reports whether both stdin and stdout are terminals.
func interactive() bool { return isTTY(os.Stdin) && isTTY(os.Stdout) }

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// progressLine prints a self-updating status line on stderr while fn runs,
// if stderr is a terminal.
func progressLine(status func() string, fn func()) {
	if !isTTY(os.Stderr) {
		fn()
		return
	}
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		i := 0
		for !stop.Load() {
			fmt.Fprintf(os.Stderr, "\r\033[K%s %s", frames[i%len(frames)], status())
			i++
			time.Sleep(100 * time.Millisecond)
		}
		fmt.Fprint(os.Stderr, "\r\033[K")
	}()
	fn()
	stop.Store(true)
	<-done
}

// deleteFlags are shared by commands that can delete.
type deleteFlags struct {
	delete    bool
	trash     bool
	permanent bool
	yes       bool
	dryRun    bool
}

func (d deleteFlags) wanted() bool { return d.delete || d.dryRun }

func (d deleteFlags) validate() error {
	if d.trash && d.permanent {
		return errors.New("--trash and --permanent are mutually exclusive")
	}
	if (d.trash || d.permanent || d.yes) && !d.wanted() {
		return errors.New("--trash/--permanent/--yes require --delete (or --dry-run)")
	}
	return nil
}

func prompt(question string) string {
	fmt.Fprint(os.Stderr, question)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line))
}

// runDelete resolves the mode (asking if needed), confirms, executes, and
// prints a summary.
func runDelete(ctx context.Context, w io.Writer, a *app.App, items []clean.Item, f deleteFlags) error {
	if len(items) == 0 {
		fmt.Fprintln(w, "Nothing to delete.")
		return nil
	}
	var total int64
	hasPaths, permOnly := false, 0
	for _, it := range items {
		total += it.Estimate
		if !it.IsNative() {
			hasPaths = true
			if it.PermanentOnly {
				permOnly++
			}
		}
	}
	tty := isTTY(os.Stdin) && isTTY(os.Stderr)
	// Say this before any prompt so the answer is an informed one.
	if permOnly > 0 && !f.permanent {
		fmt.Fprintf(w, "Note: %d item(s) are already in the trash; they are always deleted permanently.\n", permOnly)
	}

	mode := clean.ModeTrash
	switch {
	case f.permanent:
		mode = clean.ModePermanent
	case f.trash, !hasPaths:
		mode = clean.ModeTrash
	case f.dryRun:
		mode = clean.ModeTrash
	case tty:
		ans := prompt(fmt.Sprintf("Clean %d item(s), about %s. [t] move to %s, [p] delete permanently, [N] cancel: ",
			len(items), format.Bytes(total), a.Trash.Name()))
		switch ans {
		case "t", "trash":
			mode = clean.ModeTrash
		case "p", "permanent":
			mode = clean.ModePermanent
		default:
			fmt.Fprintln(w, "Cancelled.")
			return nil
		}
		f.yes = true // choosing a mode is the confirmation
	default:
		return errors.New("choose how to delete with --trash or --permanent (no terminal to ask)")
	}

	if !f.yes && !f.dryRun {
		if !tty {
			return errors.New("refusing to delete without --yes when there is no terminal to confirm")
		}
		verb := "Move to " + a.Trash.Name()
		if mode == clean.ModePermanent {
			verb = "PERMANENTLY delete"
		}
		if !hasPaths {
			verb = "Run cleanup commands for"
		}
		if ans := prompt(fmt.Sprintf("%s %d item(s), about %s? [y/N]: ", verb, len(items), format.Bytes(total))); ans != "y" && ans != "yes" {
			fmt.Fprintln(w, "Cancelled.")
			return nil
		}
	}

	exec := a.Executor(f.dryRun)
	sum := exec.Run(ctx, items, mode, func(done, total int, r clean.Result) {
		status := "ok"
		switch {
		case r.Err != nil:
			status = "FAILED: " + r.Err.Error()
		case r.DryRun:
			status = "would " + describe(r, mode)
		}
		label := r.Item.Label
		if r.Item.IsNative() {
			label += " (" + r.Item.Native.String() + ")"
		}
		fmt.Fprintf(w, "[%d/%d] %s  %s  %s\n", done, total, padRight(format.Bytes(r.Item.Estimate), 10), label, status)
	})

	ok := len(sum.Results) - sum.Failed
	if f.dryRun {
		fmt.Fprintf(w, "\nDry run: %d item(s), about %s would be cleaned (%s).\n", ok, format.Bytes(sum.Estimated), modeName(mode, a))
	} else {
		fmt.Fprintf(w, "\nCleaned %d item(s), about %s.", ok, format.Bytes(sum.Estimated))
		if sum.MeasuredOK && mode == clean.ModePermanent {
			fmt.Fprintf(w, " Free space changed by %s.", format.Bytes(sum.Measured))
		}
		fmt.Fprintln(w)
		if mode == clean.ModeTrash && hasPaths {
			fmt.Fprintf(w, "Items were moved to the %s; empty it to reclaim the space.\n", a.Trash.Name())
		}
	}
	if sum.Failed > 0 {
		return fmt.Errorf("%d item(s) failed", sum.Failed)
	}
	return nil
}

func describe(r clean.Result, mode clean.Mode) string {
	switch r.Method {
	case clean.MethodCommand:
		return "run"
	case clean.MethodDelete:
		return "delete permanently"
	}
	return "move to trash"
}

func modeName(m clean.Mode, a *app.App) string {
	if m == clean.ModePermanent {
		return "permanently"
	}
	return "to " + a.Trash.Name()
}

func padRight(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(s))
}
