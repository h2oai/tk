package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/h2oai/tk/internal/store"
)

func coloredTicket(t *store.Ticket) (string, string) {
	const yellow = 33
	kind := map[store.Type]int{store.TypeBug: 31, store.TypeFeature: 32, store.TypeTask: yellow, store.TypeChore: yellow}
	effort := map[store.Effort]int{store.EffortEasy: 32, store.EffortNormal: yellow, store.EffortHard: 31}
	status := map[string]int{"[ ]": 36, "[~]": 33, "[x]": 32, "[a]": 90}
	paint := func(code int, s string) string { return fmt.Sprintf("\x1b[%dm%s\x1b[39m", code, s) }
	return paint(status[t.Marker()], t.Marker()), "[" + paint(kind[t.Type], string(t.Type)) + "/" + paint(effort[t.Effort], string(t.Effort)) + "] " + cleanText(t.Title)
}

func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

type snapshot struct {
	rows    []string
	warning string
	updated time.Time
	err     error
}

type watchModel struct {
	snapshot
	load                  func() snapshot
	width, height, offset int
}

func watchOutline(in io.Reader, out io.Writer, render func(io.Writer, io.Writer, bool) error) error {
	stdin, okIn := in.(*os.File)
	stdout, okOut := out.(*os.File)
	if !okIn || !okOut || !term.IsTerminal(stdin.Fd()) || !term.IsTerminal(stdout.Fd()) || os.Getenv("TERM") == "dumb" {
		return fmt.Errorf("ls --watch requires an interactive terminal")
	}
	color := os.Getenv("NO_COLOR") == ""
	load := func() snapshot {
		var body, warnings strings.Builder
		err := render(&body, &warnings, color)
		var rows []string
		if body.Len() > 0 {
			rows = strings.Split(strings.TrimSuffix(body.String(), "\n"), "\n")
		}
		if !color {
			for i, row := range rows {
				rows[i] = cleanText(row)
			}
		}
		return snapshot{rows: rows, warning: cleanText(strings.TrimSpace(warnings.String())), updated: time.Now(), err: err}
	}
	m := watchModel{snapshot: load(), load: load}
	if m.err != nil {
		return m.err
	}
	_, err := tea.NewProgram(m, tea.WithInput(stdin), tea.WithOutput(stdout), tea.WithAltScreen()).Run()
	return err
}

func (m watchModel) Init() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return m.load() })
}

func (m watchModel) capacity() int {
	if m.err != nil || m.warning != "" {
		return max(0, m.height-2)
	}
	return max(0, m.height-1)
}

func (m watchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case snapshot:
		if v.err != nil {
			m.err = v.err
		} else {
			m.snapshot = v
		}
		cmd = m.Init()
	case tea.KeyMsg:
		switch v.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up":
			m.offset--
		case "down":
			m.offset++
		case "pgup":
			m.offset -= m.capacity()
		case "pgdown":
			m.offset += m.capacity()
		}
	}
	m.offset = max(0, min(m.offset, len(m.rows)-m.capacity()))
	return m, cmd
}

func (m watchModel) View() string {
	if m.width < 1 || m.height < 1 {
		return ""
	}
	var lines []string
	for i := 0; i < m.capacity(); i++ {
		row := ""
		if m.offset+i < len(m.rows) {
			row = m.rows[m.offset+i]
		}
		lines = append(lines, ansi.Truncate(row, m.width, "…"))
	}
	notice := m.warning
	if m.err != nil {
		notice = "Refresh failed, retrying: " + cleanText(m.err.Error())
	}
	if notice != "" && m.height > 1 {
		lines = append(lines, ansi.Truncate(notice, m.width, "…"))
	}
	footer := "Updated " + m.updated.Format("15:04:05") + "  •  q/Ctrl+C quit  •  ↑↓ PgUp/PgDn scroll  •  every 5s"
	return strings.Join(append(lines, ansi.Truncate(footer, m.width, "…")), "\n")
}
