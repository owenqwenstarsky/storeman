package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/catalog"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/safety"
)

type sweepRowKind int

const (
	rowHeader sweepRowKind = iota
	rowGroup
	rowEntry
)

type sweepRow struct {
	kind sweepRowKind
	cat  catalog.Category
	g, e int
}

type sweepScreen struct {
	a      *app.App
	sw     *catalog.Sweeper
	ctx    context.Context
	cancel context.CancelFunc

	groups   []catalog.Group
	rows     []sweepRow
	expanded map[string]bool
	selected map[string]bool // entry IDs
	list     listState
	height   int

	filtering bool
	input     textinput.Model
	text      string
	status    string
	del       deleter
	// itemEntries maps a clean item ID to the entry IDs it covers, so
	// command entries can be re-measured after running.
	itemEntries map[string][]string
}

func newSweepScreen(a *app.App) *sweepScreen {
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "filter by name"
	return &sweepScreen{a: a, expanded: map[string]bool{}, selected: map[string]bool{}, input: in, del: deleter{a: a}}
}

func (s *sweepScreen) Init() tea.Cmd {
	s.startScan()
	return nil
}

func (s *sweepScreen) startScan() {
	if s.cancel != nil {
		s.cancel()
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.sw = s.a.NewSweeper()
	go s.sw.Run(s.ctx)
	s.refresh()
}

func (s *sweepScreen) Close() {
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *sweepScreen) Capturing() bool { return s.filtering || s.del.active() }

func (s *sweepScreen) listHeight() int { return max(3, s.height-10) }

func (s *sweepScreen) refresh() {
	all := s.sw.Snapshot()
	s.groups = s.groups[:0]
	for _, g := range all {
		if s.text == "" || containsFold(g.Loc.Name, s.text) || containsFold(string(g.Loc.Category), s.text) || containsFold(g.Loc.ID, s.text) {
			s.groups = append(s.groups, g)
		}
	}
	s.rows = s.rows[:0]
	var cat catalog.Category
	for gi, g := range s.groups {
		if g.Loc.Category != cat {
			cat = g.Loc.Category
			s.rows = append(s.rows, sweepRow{kind: rowHeader, cat: cat})
		}
		s.rows = append(s.rows, sweepRow{kind: rowGroup, g: gi})
		if len(g.Entries) > 1 && s.expanded[g.Loc.ID] {
			for ei := range g.Entries {
				s.rows = append(s.rows, sweepRow{kind: rowEntry, g: gi, e: ei})
			}
		}
	}
	s.list.clamp(len(s.rows), s.listHeight())
	if len(s.rows) > 0 && s.rows[s.list.cursor].kind == rowHeader {
		s.list.move(1, len(s.rows), s.skip)
	}
}

func (s *sweepScreen) skip(i int) bool { return s.rows[i].kind == rowHeader }

func (s *sweepScreen) Update(msg tea.Msg) (screen, tea.Cmd) {
	if s.del.active() {
		cmd, sum := s.del.update(msg)
		if sum != nil {
			var removed, resize []string
			for _, r := range sum.Results {
				if r.Err != nil {
					continue
				}
				if r.Item.IsNative() {
					resize = append(resize, s.itemEntries[r.Item.ID]...)
				} else {
					removed = append(removed, s.itemEntries[r.Item.ID]...)
				}
			}
			s.sw.MarkRemoved(removed...)
			for _, id := range append(removed, resize...) {
				delete(s.selected, id)
			}
			if len(resize) > 0 {
				go s.sw.Resize(s.ctx, resize)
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
	case tea.KeyPressMsg:
		if s.filtering {
			return s, s.updateFilter(msg)
		}
		return s, s.handleKey(msg.String())
	}
	return s, nil
}

func (s *sweepScreen) updateFilter(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		s.filtering = false
		s.input.Blur()
		return nil
	case "esc":
		s.filtering = false
		s.input.Blur()
		s.input.SetValue("")
		s.text = ""
		s.refresh()
		return nil
	}
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(msg)
	s.text = strings.TrimSpace(s.input.Value())
	s.refresh()
	return cmd
}

func (s *sweepScreen) current() (sweepRow, bool) {
	if s.list.cursor < 0 || s.list.cursor >= len(s.rows) {
		return sweepRow{}, false
	}
	return s.rows[s.list.cursor], true
}

func selectable(e catalog.Entry) bool { return e.Method != catalog.MethodInfo }

func (s *sweepScreen) groupState(g catalog.Group) (all, any bool) {
	all = true
	n := 0
	for _, e := range g.Entries {
		if !selectable(e) {
			continue
		}
		n++
		if s.selected[e.ID] {
			any = true
		} else {
			all = false
		}
	}
	return all && n > 0, any
}

func (s *sweepScreen) setGroup(g catalog.Group, on bool) {
	for _, e := range g.Entries {
		if selectable(e) {
			s.selected[e.ID] = on
		}
	}
}

func (s *sweepScreen) handleKey(key string) tea.Cmd {
	s.status = ""
	if s.list.navKey(key, len(s.rows), s.listHeight(), s.skip) {
		return nil
	}
	switch key {
	case "space", "x":
		r, ok := s.current()
		if !ok {
			return nil
		}
		g := s.groups[r.g]
		switch r.kind {
		case rowGroup:
			if g.Method() == catalog.MethodInfo {
				s.status = sWarn.Render("Info only: Storeman can't clean this. See the hint below.")
				return nil
			}
			all, _ := s.groupState(g)
			s.setGroup(g, !all)
		case rowEntry:
			e := g.Entries[r.e]
			if !selectable(e) {
				s.status = sWarn.Render("Info only.")
				return nil
			}
			s.selected[e.ID] = !s.selected[e.ID]
		}
		s.list.move(1, len(s.rows), s.skip)
	case "S":
		for _, g := range s.groups {
			if g.Loc.Risk == safety.Safe && g.Method() != catalog.MethodInfo {
				s.setGroup(g, true)
			}
		}
		s.status = sDim.Render("Selected all safe items.")
	case "a":
		any := false
		for _, v := range s.selected {
			any = any || v
		}
		if any {
			s.selected = map[string]bool{}
		} else {
			s.status = sDim.Render("Use S to select all safe items, or space to pick individually.")
		}
	case "enter", "right", "l":
		if r, ok := s.current(); ok {
			g := s.groups[r.g]
			if len(g.Entries) > 1 {
				id := g.Loc.ID
				s.expanded[id] = !s.expanded[id] || key != "enter"
				s.refresh()
			}
		}
	case "left", "h":
		if r, ok := s.current(); ok {
			s.expanded[s.groups[r.g].Loc.ID] = false
			s.refresh()
			for i, row := range s.rows {
				if row.kind == rowGroup && row.g == r.g {
					s.list.cursor = i
				}
			}
		}
	case "/":
		s.filtering = true
		return s.input.Focus()
	case "o":
		if r, ok := s.current(); ok {
			g := s.groups[r.g]
			e := g.Entries[0]
			if r.kind == rowEntry {
				e = g.Entries[r.e]
			}
			if e.Path != "" {
				if err := app.Reveal(s.a.GOOS, e.Path); err != nil {
					s.status = sErr.Render(err.Error())
				}
			}
		}
	case "r":
		s.selected = map[string]bool{}
		s.startScan()
	case "d", "delete":
		items := s.selectionItems()
		if len(items) == 0 {
			s.status = sWarn.Render("Nothing selected. Use space to select, S for all safe.")
			return nil
		}
		s.del.begin(items)
	}
	return nil
}

func (s *sweepScreen) selectionItems() []pendingItem {
	s.itemEntries = map[string][]string{}
	var out []pendingItem
	for _, g := range s.groups {
		var picked []catalog.Entry
		for _, e := range g.Entries {
			if s.selected[e.ID] && selectable(e) {
				picked = append(picked, e)
			}
		}
		if len(picked) == 0 {
			continue
		}
		items := catalog.Items(g, picked, s.a.Apparent)
		for _, it := range items {
			if it.IsNative() {
				for _, e := range picked {
					if e.Native != nil && e.Native.String() == it.Native.String() {
						s.itemEntries[it.ID] = append(s.itemEntries[it.ID], e.ID)
					}
				}
			} else {
				s.itemEntries[it.ID] = []string{it.ID}
			}
			out = append(out, pendingItem{item: it, risk: g.Loc.Risk})
		}
	}
	return out
}

func (s *sweepScreen) selectionTotal() (int, int64) {
	n := 0
	var bytes int64
	for _, g := range s.groups {
		for _, e := range g.Entries {
			if s.selected[e.ID] && selectable(e) {
				n++
				bytes += e.Bytes(s.a.Apparent)
			}
		}
	}
	return n, bytes
}

func (s *sweepScreen) groupSize(g catalog.Group) string {
	if !g.Sized() {
		return "…"
	}
	if g.Bytes(s.a.Apparent) == 0 && g.Entries[0].Path == "" && !g.Entries[0].HasEstimate {
		return "—"
	}
	txt := format.Bytes(g.Bytes(s.a.Apparent))
	if g.Loc.UpTo {
		txt = "≤" + txt
	}
	return sizeStyle(txt, g.Bytes(s.a.Apparent))
}

func methodTag(m catalog.Method) string {
	switch m {
	case catalog.MethodCommand:
		return sAccent.Render("cmd ")
	case catalog.MethodInfo:
		return sDim.Render("info")
	default:
		return "    "
	}
}

func (s *sweepScreen) View(width, height int) string {
	s.height = height
	var b strings.Builder
	b.WriteString(sTitle.Render("storeman") + sDim.Render(" › ") + sBold.Render("Sweep") + sDim.Render("  known storage hogs on this "+osName(s.a.GOOS)) + "\n")
	var total int64
	for _, g := range s.groups {
		if g.Method() != catalog.MethodInfo {
			total += g.Bytes(s.a.Apparent)
		}
	}
	state := sOK.Render("✓ done") + sDim.Render(fmt.Sprintf(" in %s", s.sw.Elapsed().Round(100*time.Millisecond)))
	if !s.sw.Done() {
		state = sAccent.Render(spinner() + " measuring")
	}
	b.WriteString(fmt.Sprintf("%s  %s  %s\n", state, sBold.Render(fmt.Sprintf("%d locations", len(s.groups))), sAccent.Render(format.Bytes(total)+" cleanable")))
	if s.filtering || s.text != "" {
		s.input.SetWidth(width - 4)
		b.WriteString(s.input.View() + "\n")
	} else {
		b.WriteString("\n")
	}

	if s.del.active() {
		b.WriteString("\n" + s.del.view(width) + "\n")
		return b.String()
	}

	nameW := max(10, width-30)
	lh := s.listHeight()
	start, end := s.list.visible(len(s.rows), lh)
	for i := start; i < end; i++ {
		r := s.rows[i]
		cursor := "  "
		if i == s.list.cursor {
			cursor = sAccent.Render("▸ ")
		}
		switch r.kind {
		case rowHeader:
			b.WriteString("  " + sHeader.Render(string(r.cat)) + "\n")
			continue
		case rowGroup:
			g := s.groups[r.g]
			all, any := s.groupState(g)
			mark := checkbox(all)
			if !all && any {
				mark = sAccent.Render("[-]")
			}
			if g.Method() == catalog.MethodInfo {
				mark = sDim.Render(" · ")
			}
			name := g.Loc.Name
			if len(g.Entries) > 1 {
				arrow := "▸ "
				if s.expanded[g.Loc.ID] {
					arrow = "▾ "
				}
				name = sDim.Render(arrow) + format.Truncate(name, nameW-10) + sDim.Render(fmt.Sprintf(" (%d)", len(g.Entries)))
			} else {
				name = "  " + format.Truncate(name, nameW-2)
			}
			line := fmt.Sprintf("%s %s %s %s %s", mark, padLeft(s.groupSize(g), 10), riskLabel(g.Loc.Risk), methodTag(g.Method()), name)
			if i == s.list.cursor {
				line = sBold.Render(line)
			}
			b.WriteString(cursor + line + "\n")
		case rowEntry:
			g := s.groups[r.g]
			e := g.Entries[r.e]
			size := "…"
			if e.Sized {
				size = format.Bytes(e.Bytes(s.a.Apparent))
			}
			mark := checkbox(s.selected[e.ID])
			if !selectable(e) {
				mark = sDim.Render(" · ")
			}
			label := e.Label
			if label == e.Path {
				label = s.a.Tilde(e.Path)
			}
			line := fmt.Sprintf("%s %s %s %s     %s", mark, padLeft(size, 10), pad("", 7), "    ", format.Truncate(label, nameW-4))
			b.WriteString(cursor + line + "\n")
		}
	}
	if len(s.rows) == 0 {
		msg := "Looking for known locations…"
		if s.sw.Resolved() {
			msg = "Nothing found."
		}
		b.WriteString("\n  " + sDim.Render(msg) + "\n")
	}
	for i := end - start; i < lh; i++ {
		b.WriteString("\n")
	}

	b.WriteString(s.detail(width))

	n, bytes := s.selectionTotal()
	sel := sDim.Render("nothing selected")
	if n > 0 {
		sel = sBold.Render(fmt.Sprintf("%d selected · %s", n, format.Bytes(bytes)))
	}
	if s.status != "" {
		sel += "  " + s.status
	}
	b.WriteString(sel + "\n")
	b.WriteString(helpLine("space", "select", "S", "all safe", "enter", "expand", "d", "clean", "/", "filter", "o", "reveal", "r", "rescan", "q", "back"))
	return b.String()
}

// detail renders a 3-line description of the row under the cursor.
func (s *sweepScreen) detail(width int) string {
	lines := []string{"", "", ""}
	if r, ok := s.current(); ok && r.kind != rowHeader {
		g := s.groups[r.g]
		e := g.Entries[0]
		if r.kind == rowEntry {
			e = g.Entries[r.e]
		}
		lines[0] = format.Truncate(g.Loc.Description, width-2)
		switch {
		case e.Method == catalog.MethodCommand && e.Native != nil:
			lines[1] = sDim.Render("runs: ") + sAccent.Render(format.Truncate(e.Native.String(), width-8))
		case e.Path != "":
			p := s.a.Tilde(e.Path)
			if len(g.Entries) > 1 && r.kind == rowGroup {
				p += sDim.Render(fmt.Sprintf("  (+%d more)", len(g.Entries)-1))
			}
			lines[1] = sDim.Render("path: ") + format.Truncate(p, width-8)
		}
		switch {
		case e.Method == catalog.MethodInfo && g.Loc.Hint != "":
			lines[2] = sWarn.Render("manual: ") + format.Truncate(g.Loc.Hint, width-10)
		case e.Note != "":
			lines[2] = sWarn.Render(format.Truncate(e.Note, width-2))
		case g.Loc.PermanentOnly:
			lines[2] = sWarn.Render("Already in the trash: cleaning deletes permanently.")
		}
	}
	return sDim.Render(strings.Repeat("─", max(0, width-1))) + "\n" + strings.Join(lines, "\n") + "\n"
}

func osName(goos string) string {
	switch goos {
	case "darwin":
		return "Mac"
	case "windows":
		return "PC"
	default:
		return "system"
	}
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
