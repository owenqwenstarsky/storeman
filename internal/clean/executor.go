package clean

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/disk"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/trash"
)

// Methods recorded on results.
const (
	MethodTrash   = "trash"
	MethodDelete  = "delete"
	MethodCommand = "command"
)

// Result is the outcome for one item.
type Result struct {
	Item   Item
	Method string
	Err    error
	DryRun bool
	Output string
}

// OK reports success.
func (r Result) OK() bool { return r.Err == nil }

// Summary aggregates a run.
type Summary struct {
	Results   []Result
	Estimated int64 // sum of estimates for successful items
	// Measured is the actual change in free space across affected volumes;
	// valid only when MeasuredOK.
	Measured   int64
	MeasuredOK bool
	Failed     int
}

// Executor performs deletions with safety checks.
type Executor struct {
	FS      fsys.FS
	Trash   trash.Trasher
	Guard   *safety.Guard
	Runner  Runner
	History History
	DryRun  bool
	// StatDisk measures free space before/after; nil disables measurement.
	StatDisk func(path string) (disk.Stats, error)
	Now      func() time.Time
}

// ErrNotInstalled is returned when a native command's binary is missing.
var ErrNotInstalled = errors.New("not installed")

// Run cleans items in order. onResult (optional) is called after each item.
func (e *Executor) Run(ctx context.Context, items []Item, mode Mode, onResult func(done, total int, r Result)) Summary {
	var sum Summary
	// Refuse protected paths before de-duplication so a refused ancestor
	// cannot swallow (and silently skip) items nested beneath it.
	var allowed []Item
	var refused []Result
	for _, it := range items {
		if !it.IsNative() && e.Guard != nil {
			if err := e.Guard.Check(it.Path); err != nil {
				refused = append(refused, Result{Item: it, Method: MethodDelete, Err: err, DryRun: e.DryRun})
				continue
			}
		}
		allowed = append(allowed, it)
	}
	items = Dedupe(allowed)
	total := len(items) + len(refused)
	for i, r := range refused {
		sum.Results = append(sum.Results, r)
		sum.Failed++
		if onResult != nil {
			onResult(i+1, total, r)
		}
	}
	offset := len(refused)
	before := e.measure(items)
	for i, it := range items {
		if ctx.Err() != nil {
			break
		}
		r := e.one(ctx, it, mode)
		sum.Results = append(sum.Results, r)
		if r.OK() {
			sum.Estimated += it.Estimate
		} else {
			sum.Failed++
		}
		e.log(r)
		if onResult != nil {
			onResult(offset+i+1, total, r)
		}
	}
	if before != nil && !e.DryRun {
		after := e.measure(items)
		var delta int64
		for id, b := range before {
			if a, ok := after[id]; ok {
				delta += a.Free - b.Free
			}
		}
		sum.Measured, sum.MeasuredOK = delta, true
	}
	return sum
}

func (e *Executor) one(ctx context.Context, it Item, mode Mode) Result {
	if it.IsNative() {
		// Let a running command finish even if the run is stopped: Stop
		// takes effect between items.
		return e.runNative(context.WithoutCancel(ctx), it)
	}
	method := MethodTrash
	if mode == ModePermanent || it.PermanentOnly {
		method = MethodDelete
	}
	r := Result{Item: it, Method: method, DryRun: e.DryRun}
	if e.Guard != nil {
		if err := e.Guard.Check(it.Path); err != nil {
			r.Err = err
			return r
		}
	}
	fi, err := safety.Verify(e.FS, it.Path, it.Expect)
	if err != nil {
		r.Err = err
		return r
	}
	if e.Guard != nil {
		// Catches the same protected folder reached by another spelling
		// (firmlinks, symlinked home, short names, ...).
		if err := e.Guard.CheckIdentity(e.FS, it.Path, fi); err != nil {
			r.Err = err
			return r
		}
	}
	if e.DryRun {
		return r
	}
	switch method {
	case MethodTrash:
		if e.Trash == nil {
			r.Err = trash.ErrUnavailable
		} else {
			r.Err = e.Trash.Trash(it.Path)
		}
	default:
		r.Err = RemoveAll(e.FS, it.Path)
	}
	return r
}

func (e *Executor) runNative(ctx context.Context, it Item) Result {
	c := it.Native
	r := Result{Item: it, Method: MethodCommand, DryRun: e.DryRun}
	if e.Runner == nil {
		r.Err = fmt.Errorf("no command runner configured")
		return r
	}
	if _, err := e.Runner.LookPath(c.Name); err != nil {
		r.Err = fmt.Errorf("%s: %w", c.Name, ErrNotInstalled)
		return r
	}
	if e.DryRun {
		return r
	}
	if len(c.Check) > 0 {
		if out, err := e.Runner.Run(ctx, c.Check[0], c.Check[1:], 30*time.Second); err != nil {
			hint := c.CheckHint
			if hint == "" {
				hint = strings.TrimSpace(lastLines(out, 3))
			}
			r.Err = fmt.Errorf("precondition failed (%s): %s", strings.Join(c.Check, " "), hint)
			return r
		}
	}
	out, err := e.Runner.Run(ctx, c.Name, c.Args, c.Timeout)
	r.Output = lastLines(out, 20)
	if err != nil {
		r.Err = fmt.Errorf("%s failed: %w", c.String(), err)
	}
	return r
}

// measure returns free-space stats per volume touched by path items.
func (e *Executor) measure(items []Item) map[string]disk.Stats {
	if e.StatDisk == nil {
		return nil
	}
	out := map[string]disk.Stats{}
	for _, it := range items {
		if it.IsNative() || it.Path == "" {
			continue
		}
		st, err := e.StatDisk(filepath.Dir(it.Path))
		if err != nil {
			continue
		}
		out[st.ID] = st
	}
	return out
}

func (e *Executor) log(r Result) {
	if e.History == nil || r.DryRun {
		return
	}
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	h := HistoryEntry{Time: now(), Method: r.Method, Label: r.Item.Label, Path: r.Item.Path, Bytes: r.Item.Estimate}
	if r.Item.IsNative() {
		h.Command = r.Item.Native.String()
		h.Path = ""
	}
	if r.Err != nil {
		h.Error = r.Err.Error()
	}
	_ = e.History.Append(h)
}

func lastLines(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
