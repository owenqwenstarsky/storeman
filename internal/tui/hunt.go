package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/hunt"
)

var thresholds = []time.Duration{
	0, 24 * time.Hour, 3 * 24 * time.Hour, 7 * 24 * time.Hour, 14 * 24 * time.Hour, 30 * 24 * time.Hour,
	60 * 24 * time.Hour, 90 * 24 * time.Hour, 180 * 24 * time.Hour, 365 * 24 * time.Hour,
}

type huntRow struct {
	project  int
	artifact int // -1 for the project row
}

type huntScreen struct {
	a      *app.App
	req    app.HuntRequest
	opts   hunt.Options
	h      *hunt.Hunter
	cancel context.CancelFunc

	filter   hunt.Filter
	projects []hunt.Project
	rows     []huntRow
	expanded map[string]bool
	selected map[string]bool // artifact paths
	list     listState
	height   int

	filtering bool
	input     textinput.Model
	status    string
	del       deleter
}

func newHuntScreen(a *app.App, req app.HuntRequest, olderThan *time.Duration, minSize *int64) (*huntScreen, error) {
	opts, err := a.HuntOptions(req)
	if err != nil {
		return nil, err
	}
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "filter by path or ecosystem"
	s := &huntScreen{
		a:        a,
		req:      req,
		opts:     opts,
		expanded: map[string]bool{},
		selected: map[string]bool{},
		input:    in,
		filter:   hunt.Filter{OlderThan: a.Cfg.OlderThan(), MinSize: a.Cfg.MinSize(), Apparent: a.Apparent},
		del:      deleter{a: a},
	}
	if olderThan != nil {
		s.filter.OlderThan = *olderThan
	}
	if minSize != nil {
		s.filter.MinSize = *minSize
	}
	return s, nil
}

func (s *huntScreen) Init() tea.Cmd {
	s.startScan()
	return nil
}

func (s *huntScreen) startScan() {
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.h = hunt.New(s.a.FS, s.opts)
	go s.h.Run(ctx)
	s.refresh()
}

func (s *huntScreen) Close() {
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *huntScreen) Capturing() bool { return s.filtering || s.del.active() }

func (s *huntScreen) refresh() {
	s.projects = s.filter.Apply(s.h.Snapshot(), time.Now())
	s.rows = s.rows[:0]
	for i, p := range s.projects {
		s.rows = append(s.rows, huntRow{project: i, artifact: -1})
		if s.expanded[p.Root] {
			for j := range p.Artifacts {
				s.rows = append(s.rows, huntRow{project: i, artifact: j})
			}
		}
	}
	s.list.clamp(len(s.rows), s.listHeight())
}

func (s *huntScreen) listHeight() int { return max(3, s.height-7) }

func (s *huntScreen) Update(msg tea.Msg) (screen, tea.Cmd) {
	if s.del.active() {
		cmd, sum := s.del.update(msg)
		if sum != nil {
			paths, _ := succeeded(*sum)
			s.h.MarkRemoved(paths...)
			for _, p := range paths {
				delete(s.selected, p)
			}
			s.refresh()
		}
		if _, ok := msg.(tickMsg); ok {
			s.refresh()
		}
		return s, cmd
	}
	switch msg := msg.(type) {
	case tickMsg:
		s.refresh()
		return s, nil
	case deleteProgressMsg, deleteDoneMsg:
		return s, nil
	case tea.KeyPressMsg:
		if s.filtering {
			return s, s.updateFilter(msg)
		}
		return s, s.handleKey(msg.String())
	}
	return s, nil
}

func (s *huntScreen) updateFilter(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		s.filtering = false
		s.input.Blur()
		return nil
	case "esc":
		s.filtering = false
		s.input.Blur()
		s.input.SetValue("")
		s.filter.Text = ""
		s.refresh()
		return nil
	}
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	s.filter.Text = strings.TrimSpace(s.input.Value())
	s.refresh()
	return cmd
}

func (s *huntScreen) current() (huntRow, bool) {
	if s.list.cursor < 0 || s.list.cursor >= len(s.rows) {
		return huntRow{}, false
	}
	return s.rows[s.list.cursor], true
}

func (s *huntScreen) handleKey(key string) tea.Cmd {
	s.status = ""
	if s.list.navKey(key, len(s.rows), s.listHeight(), nil) {
		return nil
	}
	switch key {
	case "space", "x":
		if r, ok := s.current(); ok {
			p := s.projects[r.project]
			if r.artifact >= 0 {
				path := p.Artifacts[r.artifact].Path
				s.selected[path] = !s.selected[path]
			} else {
				all := s.allSelected(p)
				for _, a := range p.Artifacts {
					s.selected[a.Path] = !all
				}
			}
			s.list.move(1, len(s.rows), nil)
		}
	case "a":
		all := true
		for _, p := range s.projects {
			all = all && s.allSelected(p)
		}
		for _, p := range s.projects {
			for _, a := range p.Artifacts {
				s.selected[a.Path] = !all
			}
		}
	case "enter", "right", "l":
		if r, ok := s.current(); ok {
			root := s.projects[r.project].Root
			s.expanded[root] = !s.expanded[root] || key != "enter"
			s.refresh()
		}
	case "left", "h":
		if r, ok := s.current(); ok {
			root := s.projects[r.project].Root
			s.expanded[root] = false
			s.refresh()
			for i, row := range s.rows {
				if row.project == r.project && row.artifact < 0 {
					s.list.cursor = i
				}
			}
		}
	case "s":
		s.filter.Sort = (s.filter.Sort + 1) % 3
		s.refresh()
	case "+", "=":
		s.filter.OlderThan = stepThreshold(s.filter.OlderThan, 1)
		s.refresh()
	case "-", "_":
		s.filter.OlderThan = stepThreshold(s.filter.OlderThan, -1)
		s.refresh()
	case "/":
		s.filtering = true
		return s.input.Focus()
	case "o":
		if r, ok := s.current(); ok {
			p := s.projects[r.project]
			target := p.Root
			if r.artifact >= 0 {
				target = p.Artifacts[r.artifact].Path
			}
			if err := app.Reveal(s.a.GOOS, target); err != nil {
				s.status = sErr.Render(err.Error())
			}
		}
	case "r":
		s.startScan()
	case "d", "delete":
		items := s.selectionItems()
		if len(items) == 0 {
			s.status = sWarn.Render("Nothing selected. Use space to select.")
			return nil
		}
		s.del.begin(items)
	}
	return nil
}

func stepThreshold(cur time.Duration, dir int) time.Duration {
	idx := 0
	for i, t := range thresholds {
		if t <= cur {
			idx = i
		}
	}
	switch {
	case thresholds[idx] != cur && dir > 0:
		idx++ // cur sits between presets: step to the next one up
	case thresholds[idx] != cur:
		// stepping down lands on the preset just below cur
	default:
		idx += dir
	}
	return thresholds[max(0, min(idx, len(thresholds)-1))]
}

func (s *huntScreen) allSelected(p hunt.Project) bool {
	for _, a := range p.Artifacts {
		if !s.selected[a.Path] {
			return false
		}
	}
	return len(p.Artifacts) > 0
}

// selectionItems returns selected artifacts that are currently visible.
func (s *huntScreen) selectionItems() []pendingItem {
	var out []pendingItem
	for _, p := range s.projects {
		var arts []hunt.Artifact
		for _, a := range p.Artifacts {
			if s.selected[a.Path] {
				arts = append(arts, a)
			}
		}
		items := app.ArtifactItems(p, arts, s.a.Apparent, s.a.Tilde)
		for i, it := range items {
			out = append(out, pendingItem{item: it, risk: arts[i].Risk})
		}
	}
	return out
}

func (s *huntScreen) selectionTotal() (int, int64) {
	n := 0
	var bytes int64
	for _, p := range s.projects {
		for _, a := range p.Artifacts {
			if s.selected[a.Path] {
				n++
				bytes += a.Usage.Bytes(s.a.Apparent)
			}
		}
	}
	return n, bytes
}

func (s *huntScreen) View(width, height int) string {
	s.height = height
	var b strings.Builder

	// Header.
	roots := make([]string, len(s.opts.Roots))
	for i, r := range s.opts.Roots {
		roots[i] = s.a.Tilde(r)
	}
	age := "any age"
	if s.filter.OlderThan > 0 {
		age = "idle ≥ " + format.AgeFlag(s.filter.OlderThan)
	}
	b.WriteString(sTitle.Render("storeman") + sDim.Render(" › ") + sBold.Render("Hunt") + sDim.Render("  "+strings.Join(roots, ", ")) + "\n")
	var total int64
	for _, p := range s.projects {
		total += p.Bytes(s.a.Apparent)
	}
	state := sOK.Render("✓ done") + sDim.Render(fmt.Sprintf(" in %s", s.h.Elapsed().Round(100*time.Millisecond)))
	if !s.h.Done() {
		state = sAccent.Render(spinner()+" scanning") + sDim.Render(fmt.Sprintf(" %s dirs", compact(s.h.Progress.Dirs.Load())))
	}
	if n := s.h.Progress.Errors.Load(); n > 0 {
		state += sDim.Render(fmt.Sprintf(" · %d unreadable", n))
	}
	b.WriteString(fmt.Sprintf("%s  %s  %s  %s  %s\n",
		state,
		sBold.Render(fmt.Sprintf("%d projects", len(s.projects))),
		sAccent.Render(format.Bytes(total)),
		sDim.Render(age+" · ≥ "+format.Bytes(s.filter.MinSize)),
		sDim.Render("sort: "+s.filter.Sort.String())))
	if s.filtering || s.filter.Text != "" {
		s.input.SetWidth(width - 4)
		b.WriteString(s.input.View() + "\n")
	} else {
		b.WriteString("\n")
	}

	if s.del.active() {
		b.WriteString("\n" + s.del.view(width) + "\n")
		return b.String()
	}

	// Column header.
	pathW := max(10, width-41)
	b.WriteString(sDim.Render(fmt.Sprintf("     %s %s  %s  %s", padLeft("SIZE", 10), padLeft("IDLE", 5), pad("TYPE", 14), "PATH")) + "\n")

	lh := s.listHeight()
	start, end := s.list.visible(len(s.rows), lh)
	now := time.Now()
	for i := start; i < end; i++ {
		r := s.rows[i]
		p := s.projects[r.project]
		cursor := "  "
		if i == s.list.cursor {
			cursor = sAccent.Render("▸ ")
		}
		var line string
		if r.artifact < 0 {
			size := "…"
			if p.Sized() {
				size = format.Bytes(p.Bytes(s.a.Apparent))
			}
			idle := "…"
			if p.ActivityDone {
				if p.LastActivity.IsZero() {
					idle = "?"
				} else {
					idle = format.Age(now.Sub(p.LastActivity))
					if p.ActivityApprox {
						idle = "≤" + idle
					}
				}
			}
			arrow := "▸"
			if s.expanded[p.Root] {
				arrow = "▾"
			}
			mark := checkbox(s.allSelected(p))
			if !s.allSelected(p) && s.anySelected(p) {
				mark = sAccent.Render("[-]")
			}
			types := format.Truncate(strings.Join(p.Ecosystems(), ","), 14)
			path := sDim.Render(arrow+" ") + format.Truncate(s.a.Tilde(p.Root), pathW-2)
			line = fmt.Sprintf("%s %s %s  %s  %s", mark, padLeft(sizeStyle(size, p.Bytes(s.a.Apparent)), 10), padLeft(idle, 5), pad(types, 14), path)
			if i == s.list.cursor {
				line = sBold.Render(line)
			}
		} else {
			a := p.Artifacts[r.artifact]
			size := "…"
			if a.Sized {
				size = format.Bytes(a.Usage.Bytes(s.a.Apparent))
			}
			rel := strings.TrimPrefix(a.Path, p.Root)
			rel = strings.TrimLeft(rel, `/\`)
			rule := format.Truncate(a.RuleID, max(4, pathW/3))
			label := "  " + format.Truncate(rel, max(4, pathW-3-len([]rune(rule)))) + " " + riskStyle(a.Risk).Render(rule)
			line = fmt.Sprintf("%s %s %s  %s  %s", checkbox(s.selected[a.Path]), padLeft(size, 10), padLeft("", 5), pad("", 14), label)
		}
		b.WriteString(cursor + line + "\n")
	}
	if len(s.rows) == 0 {
		msg := "No matching projects yet…"
		if s.h.Done() {
			msg = "No matching projects. Try lowering the idle threshold with - or check your roots."
		}
		b.WriteString("\n  " + sDim.Render(msg) + "\n")
	}
	for i := end - start; i < lh; i++ {
		b.WriteString("\n")
	}

	// Footer.
	n, bytes := s.selectionTotal()
	sel := sDim.Render("nothing selected")
	if n > 0 {
		sel = sBold.Render(fmt.Sprintf("%d selected · %s", n, format.Bytes(bytes)))
	}
	if s.status != "" {
		sel += "  " + s.status
	}
	b.WriteString(sel + "\n")
	b.WriteString(helpLine("space", "select", "a", "all", "enter", "expand", "d", "delete", "+/-", "idle", "s", "sort", "/", "filter", "o", "reveal", "r", "rescan", "q", "back"))
	return b.String()
}

func (s *huntScreen) anySelected(p hunt.Project) bool {
	for _, a := range p.Artifacts {
		if s.selected[a.Path] {
			return true
		}
	}
	return false
}

// sizeStyle colors large sizes.
func sizeStyle(text string, n int64) string {
	switch {
	case n >= 1<<30:
		return sErr.Render(text)
	case n >= 100<<20:
		return sWarn.Render(text)
	default:
		return text
	}
}

func compact(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
