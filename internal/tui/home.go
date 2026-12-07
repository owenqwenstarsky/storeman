package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
	"github.com/owenqwenstarsky/storeman/internal/disk"
	"github.com/owenqwenstarsky/storeman/internal/format"
)

type homeItem struct {
	key, title, desc string
}

var homeItems = []homeItem{
	{"h", "Hunt", "Find node_modules, target/, .venv and other build folders in projects you haven't touched lately."},
	{"s", "Sweep", "Check known storage hogs: package caches, Xcode, Docker, app caches, old installers, the Trash…"},
	{"e", "Explore", "Browse your home folder by size and delete what you don't need."},
}

type homeScreen struct {
	a      *app.App
	cursor int
	stats  disk.Stats
	statOK bool
	status string
}

func newHomeScreen(a *app.App) *homeScreen {
	s := &homeScreen{a: a}
	if st, err := disk.Stat(a.Home); err == nil {
		s.stats, s.statOK = st, true
	}
	return s
}

func (s *homeScreen) Init() tea.Cmd   { return nil }
func (s *homeScreen) Capturing() bool { return false }
func (s *homeScreen) Close()          {}

func (s *homeScreen) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "up", "k":
			s.cursor = (s.cursor + len(homeItems) - 1) % len(homeItems)
		case "down", "j", "tab":
			s.cursor = (s.cursor + 1) % len(homeItems)
		case "enter", "right", "l":
			return s, s.open(homeItems[s.cursor].key)
		case "h", "s", "e":
			return s, s.open(msg.String())
		}
	case tickMsg:
		// Refresh free space occasionally (e.g. after returning from a clean).
		if st, err := disk.Stat(s.a.Home); err == nil {
			s.stats, s.statOK = st, true
		}
	}
	return s, nil
}

func (s *homeScreen) open(key string) tea.Cmd {
	switch key {
	case "h":
		hs, err := newHuntScreen(s.a, app.HuntRequest{}, nil, nil)
		if err != nil {
			s.status = sErr.Render(err.Error())
			return nil
		}
		return push(hs)
	case "s":
		return push(newSweepScreen(s.a))
	case "e":
		return push(newExploreScreen(s.a, ""))
	}
	return nil
}

const logo = `     _
 ___| |_ ___  _ __ ___ _ __ ___   __ _ _ __
/ __| __/ _ \| '__/ _ \ '_ ` + "`" + ` _ \ / _` + "`" + ` | '_ \
\__ \ || (_) | | |  __/ | | | | | (_| | | | |
|___/\__\___/|_|  \___|_| |_| |_|\__,_|_| |_|`

func (s *homeScreen) View(width, height int) string {
	var b strings.Builder
	if width >= 50 {
		b.WriteString(sTitle.Render(logo) + "\n\n")
	} else {
		b.WriteString(sTitle.Render("storeman") + "\n\n")
	}
	b.WriteString(sDim.Render("Find and reclaim disk space.") + "\n\n")
	if s.statOK && s.stats.Total > 0 {
		used := float64(s.stats.Used()) / float64(s.stats.Total)
		bw := min(40, max(10, width-40))
		b.WriteString(fmt.Sprintf("%s %s  %s free of %s\n\n",
			sBold.Render("Disk"), bar(used, bw), sAccent.Render(format.Bytes(s.stats.Free)), format.Bytes(s.stats.Total)))
	}
	for i, it := range homeItems {
		cursor := "  "
		title := sBold.Render(it.title)
		if i == s.cursor {
			cursor = sAccent.Render("▸ ")
			title = sTitle.Render(it.title)
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", cursor, sKey.Render("["+it.key+"]"), title))
		b.WriteString("      " + sDim.Render(format.Truncate(it.desc, max(20, width-8))) + "\n\n")
	}
	if s.status != "" {
		b.WriteString(s.status + "\n")
	}
	b.WriteString(helpLine("↑/↓", "move", "enter", "open", "q", "quit"))
	return b.String()
}
