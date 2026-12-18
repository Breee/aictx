// Package tui is the interactive context picker.
package tui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Breee/aictx/internal/cfg"
)

var (
	accent  = lipgloss.Color("#7D56F4")
	muted   = lipgloss.Color("#767676")
	okColor = lipgloss.Color("#04B575")
	badC    = lipgloss.Color("#FF5F87")

	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	selStyle   = lipgloss.NewStyle().Bold(true).Foreground(accent)
	mutedStyle = lipgloss.NewStyle().Foreground(muted)
	okStyle    = lipgloss.NewStyle().Foreground(okColor)
	badStyle   = lipgloss.NewStyle().Foreground(badC)
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Padding(0, 1)
	helpStyle  = lipgloss.NewStyle().Foreground(muted)
)

type model struct {
	ws        *cfg.Workspace
	cursor    int
	active    string
	issues    map[string][]string
	status    string
	tokenErr  map[string]error
	width     int
	confirm   bool // waiting for y/n before the one-time takeover
	pending   bool // takeOver to reuse when retrying after login
	loginName string
	result    string // success message, printed after the picker closes
	quitting  bool
}

// tokenChecked reports whether the server accepts a context's current token.
type tokenChecked struct {
	name string
	err  error
}

// loginDone is sent when the `aictx login` subprocess exits.
type loginDone struct {
	name string
	err  error
}

// loginCmd suspends the TUI and runs `aictx login <name>` in the terminal.
func loginCmd(name string) tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		exe = "aictx"
	}
	c := exec.Command(exe, "login", name)
	return tea.ExecProcess(c, func(err error) tea.Msg { return loginDone{name: name, err: err} })
}

// Run opens the picker. Enter applies the selected context; q quits.
func Run(ws *cfg.Workspace) error {
	m := newModel(ws)
	final, err := tea.NewProgram(m).Run()
	if fm, ok := final.(model); ok && fm.result != "" {
		fmt.Println(fm.result)
	}
	return err
}

func newModel(ws *cfg.Workspace) model {
	m := model{ws: ws, active: cfg.ReadActive(), issues: map[string][]string{}, tokenErr: map[string]error{}}
	for _, n := range ws.Names {
		m.issues[n] = ws.Validate(n)
	}
	for i, n := range ws.Names {
		if n == m.active {
			m.cursor = i
		}
	}
	return m
}

func (m model) selected() string {
	if len(m.ws.Names) == 0 {
		return ""
	}
	return m.ws.Names[m.cursor]
}

func (m model) Init() tea.Cmd {
	var checks []tea.Cmd
	for _, name := range m.ws.Names {
		if m.ws.Contexts[name].NeedsLiteToken() {
			checks = append(checks, checkTokenCmd(m.ws, name))
		}
	}
	return tea.Batch(checks...)
}

func checkTokenCmd(ws *cfg.Workspace, name string) tea.Cmd {
	return func() tea.Msg {
		var err error
		for _, p := range ws.Contexts[name].Provider {
			if p.Auth == "lite" {
				err = cfg.CheckToken(name, p.BaseURL, cfg.TokenPath(name))
				break
			}
		}
		return tokenChecked{name: name, err: err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tokenChecked:
		m.tokenErr[msg.name] = msg.err
		return m, nil
	case loginDone:
		m.loginName = ""
		if msg.err != nil {
			m.status = badStyle.Render("Login to " + msg.name + " failed or was cancelled. Nothing was changed.")
			return m, nil
		}
		// Login succeeded: retry the switch with the token that was just written.
		m.loginName = ""
		return m.applyCmd(m.pending)
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyPressMsg:
		if m.confirm {
			m.confirm = false
			if msg.String() == "y" {
				return m.applyCmd(true)
			}
			m.status = mutedStyle.Render("Not switched. Nothing was changed.")
			return m, nil
		}
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.ws.Names)-1 {
				m.cursor++
			}
		case "enter":
			n := m.selected()
			if len(m.issues[n]) > 0 {
				m.status = badStyle.Render("Cannot switch to " + n + ": " + strings.Join(m.issues[n], "; "))
				return m, nil
			}
			if !m.ws.Managed() {
				m.confirm = true
				m.status = m.ws.TakeOverPrompt() + "\n" + selStyle.Render("Take it over? [y/N]")
				return m, nil
			}
			return m.applyCmd(false)
		}
	}
	return m, nil
}

// applyCmd is apply for key handlers: it may return a login command.
func (m model) applyCmd(takeOver bool) (tea.Model, tea.Cmd) {
	next := m.apply(takeOver)
	if next.loginName != "" {
		return next, next.loginCmdIfNeeded()
	}
	if next.quitting {
		return next, tea.Quit
	}
	return next, nil
}

func (m model) loginCmdIfNeeded() tea.Cmd {
	if m.loginName == "" {
		return nil
	}
	return loginCmd(m.loginName)
}

// apply switches to the selected context and reports the result in the status line.
func (m model) apply(takeOver bool) model {
	n := m.selected()
	res, err := cfg.Apply(m.ws, n, cfg.ApplyOpts{TakeOver: takeOver})
	if err != nil {
		if cfg.NotLoggedIn(err) {
			// Hand the terminal to `aictx login` (browser flow), then retry the switch.
			m.pending = takeOver
			m.loginName = n
			m.status = mutedStyle.Render("Login needed for " + n + ". Opening the login in this terminal...")
			return m
		}
		m.status = badStyle.Render(err.Error())
		return m
	}
	m.tokenErr[n] = nil
	if err := cfg.WriteActive(n); err != nil {
		m.status = badStyle.Render(err.Error())
		return m
	}
	m.active = n
	msg := fmt.Sprintf("Switched to %s. Restart opencode to pick it up.", n)
	if res.Backup != "" {
		msg += " Backup: " + res.Backup
	}
	m.status = okStyle.Render(msg)
	m.result = msg
	m.quitting = true
	return m
}

func (m model) View() tea.View {
	var b strings.Builder
	b.WriteString(titleStyle.Render("aictx") + mutedStyle.Render("  switch opencode's LiteLLM context") + "\n\n")

	current := m.active
	if current == "" {
		current = "none yet"
	}
	fmt.Fprintf(&b, "Current context: %s\n", okStyle.Render(current))
	b.WriteString(mutedStyle.Render("Pick one and press enter to make opencode use it.") + "\n\n")

	for i, n := range m.ws.Names {
		// Fixed 4-column prefix: cursor (2) + active marker (2), so every row aligns with the header.
		cursor := "  "
		name := fmt.Sprintf("%-12s", n)
		if i == m.cursor {
			cursor = selStyle.Render("> ")
			name = selStyle.Render(fmt.Sprintf("%-12s", n))
		}
		mark := "  "
		if n == m.active {
			mark = okStyle.Render("* ")
		}
		flag := ""
		if len(m.issues[n]) > 0 {
			flag = badStyle.Render("  ! cannot switch")
		}
		if err, checked := m.tokenErr[n]; checked {
			if err == nil {
				flag += okStyle.Render("  ✓ token valid")
			} else if cfg.NotLoggedIn(err) {
				flag += badStyle.Render("  ! token invalid; enter to log in")
			} else {
				flag += badStyle.Render("  ! " + err.Error())
			}
		} else if c := m.ws.Contexts[n]; c.NeedsLiteToken() {
			flag += mutedStyle.Render("  checking token…")
		}
		c := m.ws.Contexts[n]
		fmt.Fprintf(&b, "%s%s%s %s%s\n", cursor, mark, name, mutedStyle.Render(c.BaseURL()), flag)
	}

	b.WriteString("\n")
	if m.status != "" {
		b.WriteString(m.status + "\n")
	}
	fmt.Fprintf(&b, "%s\n", helpStyle.Render(fmt.Sprintf("↑/↓ choose • enter switch to %s • q quit", m.selected())))

	v := tea.NewView(b.String())
	// Full-screen: old frames can't stay in the scrollback when the list height changes.
	v.AltScreen = true
	return v
}

func readTarget(ws *cfg.Workspace) (string, error) {
	b, err := readFile(cfg.Expand(ws.Root.Target))
	return string(b), err
}
