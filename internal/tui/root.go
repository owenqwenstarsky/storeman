package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/owenqwenstarsky/storeman/internal/app"
)

// screen is one view in the navigation stack.
type screen interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (screen, tea.Cmd)
	View(width, height int) string
	// Capturing reports that the screen is consuming keys (text input,
	// dialogs), so global keys like q/esc must not navigate.
	Capturing() bool
	// Close releases resources (cancels scans) when popped.
	Close()
}

type pushMsg struct{ s screen }
type popMsg struct{}
type tickMsg time.Time

func push(s screen) tea.Cmd { return func() tea.Msg { return pushMsg{s} } }
func pop() tea.Msg          { return popMsg{} }

const tickEvery = 120 * time.Millisecond

func tick() tea.Cmd {
	return tea.Tick(tickEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// root owns the screen stack and global key handling.
type root struct {
	a      *app.App
	stack  []screen
	width  int
	height int
}

func (m *root) top() screen { return m.stack[len(m.stack)-1] }

func (m *root) Init() tea.Cmd {
	return tea.Batch(tick(), m.top().Init())
}

func (m *root) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		s, cmd := m.top().Update(msg)
		m.stack[len(m.stack)-1] = s
		return m, tea.Batch(cmd, tick())
	case pushMsg:
		m.stack = append(m.stack, msg.s)
		return m, msg.s.Init()
	case popMsg:
		return m.popScreen()
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			for _, s := range m.stack {
				s.Close()
			}
			return m, tea.Quit
		}
		if !m.top().Capturing() {
			switch key {
			case "q":
				if len(m.stack) == 1 {
					m.top().Close()
					return m, tea.Quit
				}
				return m.popScreen()
			case "esc":
				if len(m.stack) > 1 {
					return m.popScreen()
				}
			}
		}
	}
	s, cmd := m.top().Update(msg)
	m.stack[len(m.stack)-1] = s
	return m, cmd
}

func (m *root) popScreen() (tea.Model, tea.Cmd) {
	if len(m.stack) <= 1 {
		m.top().Close()
		return m, tea.Quit
	}
	m.top().Close()
	m.stack = m.stack[:len(m.stack)-1]
	return m, nil
}

func (m *root) View() tea.View {
	content := ""
	if m.width > 0 {
		// Clamp to the terminal so an over-long line can never wrap and
		// shift the layout.
		content = lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).
			Render(m.top().View(m.width, m.height))
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "storeman"
	return v
}

// Start describes which screen to open first.
type Start struct {
	Screen string // "home", "hunt", "sweep", "explore"
	Hunt   app.HuntRequest
	// Hunt filter overrides (zero = config defaults).
	OlderThan *time.Duration
	MinSize   *int64
	Path      string // explore root
}

// Run starts the interactive UI.
func Run(a *app.App, start Start) error {
	var first screen
	switch start.Screen {
	case "hunt":
		s, err := newHuntScreen(a, start.Hunt, start.OlderThan, start.MinSize)
		if err != nil {
			return err
		}
		first = s
	case "sweep":
		first = newSweepScreen(a)
	case "explore":
		first = newExploreScreen(a, start.Path)
	default:
		first = newHomeScreen(a)
	}
	m := &root{a: a, stack: []screen{first}}
	_, err := tea.NewProgram(m).Run()
	return err
}

// spinner picks a frame from wall-clock time so every screen animates
// without owning a ticker.
func spinner() string {
	return spinnerFrames[int(time.Now().UnixMilli()/100)%len(spinnerFrames)]
}
