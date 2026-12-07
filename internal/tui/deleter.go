package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/safety"
)

type deleteProgressMsg struct {
	done, total int
	result      clean.Result
}

type deleteDoneMsg struct{ summary clean.Summary }

type delPhase int

const (
	delIdle delPhase = iota
	delConfirm
	delRunning
	delSummary
)

// pendingItem pairs a clean item with display metadata for the dialog.
type pendingItem struct {
	item clean.Item
	risk safety.Risk
}

// deleter runs the confirm → delete → summary flow shared by all screens.
type deleter struct {
	a     *app.App
	phase delPhase
	items []pendingItem
	armed bool // first 'p' pressed on a selection with caution items

	mode    clean.Mode
	done    int
	total   int
	current string
	ch      chan tea.Msg
	cancel  context.CancelFunc
	summary clean.Summary
}

func (d *deleter) active() bool { return d.phase != delIdle }

// begin opens the confirmation dialog for items.
func (d *deleter) begin(items []pendingItem) {
	if len(items) == 0 {
		return
	}
	d.items = items
	d.armed = false
	d.phase = delConfirm
}

func (d *deleter) hasPaths() bool {
	for _, it := range d.items {
		if !it.item.IsNative() {
			return true
		}
	}
	return false
}

func (d *deleter) hasCaution() bool {
	for _, it := range d.items {
		if it.risk >= safety.Caution {
			return true
		}
	}
	return false
}

func (d *deleter) start(mode clean.Mode) tea.Cmd {
	d.mode = mode
	d.phase = delRunning
	d.done, d.total, d.current = 0, len(d.items), ""
	ch := make(chan tea.Msg, 16)
	d.ch = ch
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	items := make([]clean.Item, len(d.items))
	for i, it := range d.items {
		items[i] = it.item
	}
	exec := d.a.Executor(false)
	go func() {
		sum := exec.Run(ctx, items, mode, func(done, total int, r clean.Result) {
			ch <- deleteProgressMsg{done: done, total: total, result: r}
		})
		ch <- deleteDoneMsg{summary: sum}
		close(ch)
	}()
	return d.wait()
}

func (d *deleter) wait() tea.Cmd {
	ch := d.ch
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// update handles messages while active. It returns a command and, exactly
// once per run, the finished summary so the screen can update its data.
func (d *deleter) update(msg tea.Msg) (tea.Cmd, *clean.Summary) {
	switch msg := msg.(type) {
	case deleteProgressMsg:
		d.done, d.total = msg.done, msg.total
		d.current = msg.result.Item.Label
		return d.wait(), nil
	case deleteDoneMsg:
		d.summary = msg.summary
		d.phase = delSummary
		if d.cancel != nil {
			d.cancel()
		}
		s := msg.summary
		return nil, &s
	case tea.KeyPressMsg:
		key := msg.String()
		switch d.phase {
		case delConfirm:
			switch key {
			case "esc", "c", "n", "q":
				d.phase = delIdle
			case "t":
				if d.hasPaths() {
					return d.start(clean.ModeTrash), nil
				}
			case "p", "P":
				if !d.hasPaths() {
					return nil, nil
				}
				if d.hasCaution() && !d.armed {
					d.armed = true
					return nil, nil
				}
				return d.start(clean.ModePermanent), nil
			case "enter", "y":
				if !d.hasPaths() {
					return d.start(clean.ModeTrash), nil
				}
			}
		case delRunning:
			if key == "ctrl+c" || key == "esc" {
				if d.cancel != nil {
					d.cancel()
				}
			}
		case delSummary:
			if key == "enter" || key == "esc" || key == "q" || key == "space" {
				d.phase = delIdle
			}
		}
	}
	return nil, nil
}

func (d *deleter) view(width int) string {
	w := min(max(width-4, 40), 90)
	switch d.phase {
	case delConfirm:
		return d.confirmView(w)
	case delRunning:
		frac := 0.0
		if d.total > 0 {
			frac = float64(d.done) / float64(d.total)
		}
		var b strings.Builder
		verb := "Moving to " + d.a.Trash.Name()
		if d.mode == clean.ModePermanent {
			verb = "Deleting"
		}
		fmt.Fprintf(&b, "%s  %d/%d\n\n", sBold.Render(verb), d.done, d.total)
		b.WriteString(bar(frac, w-6) + "\n\n")
		b.WriteString(sDim.Render(format.Truncate(d.current, w-6)) + "\n\n")
		b.WriteString(helpLine("esc", "stop after the current item"))
		return sBox.Width(w).Render(b.String())
	case delSummary:
		return d.summaryView(w)
	}
	return ""
}

func (d *deleter) confirmView(w int) string {
	var b strings.Builder
	var total int64
	var cmds []string
	var paths []pendingItem
	permOnly := 0
	for _, it := range d.items {
		total += it.item.Estimate
		if it.item.IsNative() {
			cmds = append(cmds, it.item.Native.String())
		} else {
			paths = append(paths, it)
			if it.item.PermanentOnly {
				permOnly++
			}
		}
	}
	fmt.Fprintf(&b, "%s\n\n", sBold.Render(fmt.Sprintf("Clean %d item(s) · %s", len(d.items), format.Bytes(total))))
	const maxList = 6
	inner := w - 4
	for i, it := range paths {
		if i == maxList {
			b.WriteString(sDim.Render(fmt.Sprintf("  + %d more", len(paths)-maxList)) + "\n")
			break
		}
		size := format.Bytes(it.item.Estimate)
		label := format.Truncate(it.item.Label, inner-12)
		mark := " "
		if it.risk >= safety.Caution {
			mark = sWarn.Render("!")
		}
		b.WriteString(mark + " " + pad(label, inner-12) + padLeft(size, 10) + "\n")
	}
	if len(cmds) > 0 {
		if len(paths) > 0 {
			b.WriteString("\n")
		}
		b.WriteString(sBold.Render("Commands to run:") + "\n")
		for _, c := range cmds {
			b.WriteString("  " + sAccent.Render(format.Truncate(c, inner-2)) + "\n")
		}
	}
	b.WriteString("\n")
	if d.hasCaution() {
		b.WriteString(sWarn.Render("! Includes caution items (re-download needed or may hold data you want).") + "\n")
	}
	if permOnly > 0 {
		b.WriteString(sWarn.Render(fmt.Sprintf("! %d item(s) are already in the Trash and will be deleted permanently.", permOnly)) + "\n")
	}
	if len(paths) > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf("Moving to the %s does not free space until you empty it.", d.a.Trash.Name())) + "\n")
	}
	b.WriteString("\n")
	switch {
	case len(paths) == 0:
		b.WriteString(helpLine("enter", "run", "esc", "cancel"))
	case d.armed:
		b.WriteString(sErr.Render("Press p again to permanently delete, including caution items.") + "\n")
		b.WriteString(helpLine("p", "confirm permanent delete", "t", "trash instead", "esc", "cancel"))
	default:
		b.WriteString(helpLine("t", "move to "+d.a.Trash.Name(), "p", "delete permanently", "esc", "cancel"))
	}
	style := sBox
	if d.hasCaution() {
		style = sWarnBox
	}
	return style.Width(w).Render(b.String())
}

func (d *deleter) summaryView(w int) string {
	s := d.summary
	var b strings.Builder
	ok := len(s.Results) - s.Failed
	title := sOK.Render(fmt.Sprintf("✓ Cleaned %d item(s)", ok))
	if s.Failed > 0 {
		title += "  " + sErr.Render(fmt.Sprintf("✗ %d failed", s.Failed))
	}
	b.WriteString(title + "\n\n")
	b.WriteString(fmt.Sprintf("Estimated: %s\n", format.Bytes(s.Estimated)))
	if s.MeasuredOK && d.mode == clean.ModePermanent {
		b.WriteString(fmt.Sprintf("Free space change on disk: %s\n", signed(s.Measured)))
	}
	if d.mode == clean.ModeTrash && d.hasPaths() {
		b.WriteString(sDim.Render(fmt.Sprintf("Items are in the %s. Empty it to reclaim the space.", d.a.Trash.Name())) + "\n")
	}
	shown := 0
	for _, r := range s.Results {
		if r.Err == nil {
			continue
		}
		if shown == 0 {
			b.WriteString("\n" + sErr.Render("Failures:") + "\n")
		}
		if shown == 6 {
			b.WriteString(sDim.Render(fmt.Sprintf("  + %d more (see storeman history)", s.Failed-shown)) + "\n")
			break
		}
		b.WriteString("  " + format.Truncate(r.Item.Label, w-8) + "\n")
		b.WriteString("    " + sErr.Render(format.Truncate(r.Err.Error(), w-10)) + "\n")
		shown++
	}
	for _, r := range s.Results {
		if r.Item.IsNative() && r.Err == nil && r.Output != "" {
			b.WriteString("\n" + sDim.Render(format.Truncate(lastLine(r.Output), w-6)) + "\n")
		}
	}
	b.WriteString("\n" + helpLine("enter", "continue"))
	return sBox.Width(w).Render(b.String())
}

func signed(n int64) string {
	if n >= 0 {
		return "+" + format.Bytes(n)
	}
	return format.Bytes(n)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// succeeded returns the IDs of items that were cleaned successfully.
func succeeded(s clean.Summary) (paths []string, ids []string) {
	for _, r := range s.Results {
		if r.Err == nil {
			ids = append(ids, r.Item.ID)
			if r.Item.Path != "" {
				paths = append(paths, r.Item.Path)
			}
		}
	}
	return
}
