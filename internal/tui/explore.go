package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/fsys"
	"github.com/owenqwenstarsky/storeman/internal/safety"
	"github.com/owenqwenstarsky/storeman/internal/scan"
)

type exploreScreen struct {
	a      *app.App
	root   string
	tree   *scan.Tree
	cancel context.CancelFunc

	cur      *scan.Node
	children []*scan.Node
	byName   bool
	list     listState
	cursors  map[*scan.Node]int // remembered cursor per directory
	selected map[*scan.Node]bool
	height   int
	status   string
	del      deleter
	pending  map[string]*scan.Node // item ID -> node being deleted
}

func newExploreScreen(a *app.App, path string) *exploreScreen {
	if path == "" {
		path = a.Home
	}
	return &exploreScreen{
		a:        a,
		root:     a.Expand(path),
		cursors:  map[*scan.Node]int{},
		selected: map[*scan.Node]bool{},
		del:      deleter{a: a},
	}
}

func (s *exploreScreen) Init() tea.Cmd {
	s.startScan()
	return nil
}

func (s *exploreScreen) startScan() {
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.tree = scan.NewTree(s.root, s.a.Cfg.SmallFileThreshold())
	s.cur = s.tree.Root
	s.selected = map[*scan.Node]bool{}
	s.cursors = map[*scan.Node]int{}
	s.list = listState{}
	go s.tree.Scan(ctx, s.a.FS, s.a.ScanOptions())
	s.refresh()
}

func (s *exploreScreen) Close() {
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *exploreScreen) Capturing() bool { return s.del.active() }

func (s *exploreScreen) listHeight() int { return max(3, s.height-8) }

func (s *exploreScreen) refresh() {
	if s.byName {
		s.children = s.cur.Children()
		sort.Slice(s.children, func(i, j int) bool {
			return strings.ToLower(s.children[i].Name) < strings.ToLower(s.children[j].Name)
		})
	} else {
		s.children = s.cur.SortedChildren(s.a.Apparent)
	}
	s.list.clamp(len(s.children), s.listHeight())
}

func (s *exploreScreen) Update(msg tea.Msg) (screen, tea.Cmd) {
	if s.del.active() {
		cmd, sum := s.del.update(msg)
		if sum != nil {
			for _, r := range sum.Results {
				if r.Err != nil {
					continue
				}
				if n := s.pending[r.Item.ID]; n != nil && n.Parent != nil {
					n.Parent.Detach(n)
					delete(s.selected, n)
				}
			}
			s.refresh()
		}
		return s, cmd
	}
	switch msg := msg.(type) {
	case tickMsg:
		s.refresh()
	case tea.KeyPressMsg:
		return s, s.handleKey(msg.String())
	}
	return s, nil
}

func (s *exploreScreen) currentNode() *scan.Node {
	if s.list.cursor < 0 || s.list.cursor >= len(s.children) {
		return nil
	}
	return s.children[s.list.cursor]
}

func (s *exploreScreen) handleKey(key string) tea.Cmd {
	s.status = ""
	if s.list.navKey(key, len(s.children), s.listHeight(), nil) {
		return nil
	}
	switch key {
	case "enter", "right", "l":
		if n := s.currentNode(); n != nil && n.IsDir {
			s.cursors[s.cur] = s.list.cursor
			s.cur = n
			s.list = listState{cursor: s.cursors[n]}
			s.refresh()
		}
	case "left", "h", "backspace":
		if s.cur.Parent != nil {
			s.cur = s.cur.Parent
			s.list = listState{cursor: s.cursors[s.cur]}
			s.refresh()
		}
	case "space", "x":
		if n := s.currentNode(); n != nil {
			s.selected[n] = !s.selected[n]
			if !s.selected[n] {
				delete(s.selected, n)
			}
			s.list.move(1, len(s.children), nil)
		}
	case "s":
		s.byName = !s.byName
		s.refresh()
	case "o":
		target := s.cur.Path()
		if n := s.currentNode(); n != nil {
			target = n.Path()
		}
		if err := app.Reveal(s.a.GOOS, target); err != nil {
			s.status = sErr.Render(err.Error())
		}
	case "r":
		s.startScan()
	case "d", "delete":
		if !s.tree.Done() {
			s.status = sWarn.Render("Wait for the scan to finish before deleting.")
			return nil
		}
		nodes := s.selectedNodes()
		if len(nodes) == 0 {
			if n := s.currentNode(); n != nil {
				nodes = []*scan.Node{n}
			}
		}
		var items []pendingItem
		s.pending = map[string]*scan.Node{}
		for _, n := range nodes {
			p := n.Path()
			if err := s.a.Guard.Check(p); err != nil {
				s.status = sErr.Render("Refusing: " + err.Error())
				return nil
			}
			info := n.Info
			if info.Ino == 0 && info.Mode != 0 {
				// The tree skips per-file ids on Windows for speed; capture
				// one now so the delete can still detect a swapped path.
				if fi, err := fsys.Identity(s.a.FS, p); err == nil && fi.IsDir() == info.IsDir() && fi.Link == info.Link {
					info.Dev, info.Ino = fi.Dev, fi.Ino
				}
			}
			it := clean.Item{ID: p, Label: s.a.Tilde(p), Path: p, Estimate: n.Bytes(s.a.Apparent)}
			if info.Ino != 0 || info.Mode != 0 {
				it.Expect = &info
			}
			s.pending[p] = n
			// Arbitrary user data: always treat explorer deletions as caution.
			items = append(items, pendingItem{item: it, risk: safety.Caution})
		}
		s.del.begin(items)
	}
	return nil
}

// selectedNodes returns selected nodes that still exist in the tree.
func (s *exploreScreen) selectedNodes() []*scan.Node {
	var out []*scan.Node
	for n, on := range s.selected {
		if on {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path() < out[j].Path() })
	return out
}

func (s *exploreScreen) View(width, height int) string {
	s.height = height
	var b strings.Builder
	b.WriteString(sTitle.Render("storeman") + sDim.Render(" › ") + sBold.Render("Explore") + sDim.Render("  "+s.a.Tilde(s.cur.Path())) + "\n")
	prog := s.tree.Progress
	state := sOK.Render("✓ done") + sDim.Render(fmt.Sprintf(" in %s", s.tree.Elapsed().Round(100*time.Millisecond)))
	if !s.tree.Done() {
		state = sAccent.Render(spinner()+" scanning") + sDim.Render(fmt.Sprintf(" %s files", compact(prog.Files.Load())))
	}
	if n := prog.Errors.Load(); n > 0 {
		state += sDim.Render(fmt.Sprintf(" · %d unreadable", n))
	}
	sizeMode := "disk usage"
	if s.a.Apparent {
		sizeMode = "apparent size"
	}
	b.WriteString(fmt.Sprintf("%s  %s  %s\n\n", state,
		sAccent.Render(format.Bytes(s.cur.Bytes(s.a.Apparent))),
		sDim.Render(fmt.Sprintf("%s files · %s", compact(s.cur.FileCount()), sizeMode))))

	if s.del.active() {
		b.WriteString(s.del.view(width) + "\n")
		return b.String()
	}

	total := s.cur.Bytes(s.a.Apparent)
	nameW := max(10, width-40)
	lh := s.listHeight()
	rows := len(s.children)
	start, end := s.list.visible(rows, lh)
	for i := start; i < end; i++ {
		n := s.children[i]
		cursor := "  "
		if i == s.list.cursor {
			cursor = sAccent.Render("▸ ")
		}
		size := n.Bytes(s.a.Apparent)
		frac := 0.0
		if total > 0 {
			frac = float64(size) / float64(total)
		}
		name := n.Name
		if n.IsDir {
			name = sAccent.Render(format.Truncate(name, nameW-1) + string(filepath.Separator))
		} else {
			name = format.Truncate(name, nameW)
		}
		line := fmt.Sprintf("%s %s %s %s  %s", checkbox(s.selected[n]), padLeft(sizeStyle(format.Bytes(size), size), 10),
			bar(frac, 12), padLeft(fmt.Sprintf("%.1f%%", frac*100), 6), name)
		if i == s.list.cursor {
			line = sBold.Render(line)
		}
		b.WriteString(cursor + line + "\n")
	}
	drawn := end - start
	if count, diskSz, appSz := s.cur.Small(); count > 0 && drawn < lh {
		sz := diskSz
		if s.a.Apparent {
			sz = appSz
		}
		b.WriteString(sDim.Render(fmt.Sprintf("      %s  %d smaller files", padLeft(format.Bytes(sz), 10), count)) + "\n")
		drawn++
	}
	if rows == 0 && drawn == 0 {
		msg := "Empty."
		if !s.cur.Scanned() {
			msg = "Reading…"
		}
		if err := s.cur.Err(); err != nil {
			msg = "Can't read this folder: " + err.Error()
		}
		b.WriteString("  " + sDim.Render(msg) + "\n")
		drawn++
	}
	for i := drawn; i < lh; i++ {
		b.WriteString("\n")
	}

	sel := s.selectedNodes()
	var selBytes int64
	for _, n := range sel {
		selBytes += n.Bytes(s.a.Apparent)
	}
	line := sDim.Render("nothing selected")
	if len(sel) > 0 {
		line = sBold.Render(fmt.Sprintf("%d selected · %s", len(sel), format.Bytes(selBytes)))
	}
	if s.status != "" {
		line += "  " + s.status
	}
	b.WriteString(line + "\n")
	sortLabel := "by name"
	if s.byName {
		sortLabel = "by size"
	}
	b.WriteString(helpLine("enter", "open", "⌫", "up", "space", "select", "d", "delete", "s", "sort "+sortLabel, "o", "reveal", "r", "rescan", "q", "back"))
	return b.String()
}
