package cmd

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/h2oai/tk/internal/store"
)

func TestWatchRequiresTerminal(t *testing.T) {
	e := newEnv(t)
	e.newT("one")
	out, errs, _ := e.fail("ls", "--watch")
	contains(t, errs, "interactive terminal")
	if out != "" || strings.Contains(e.run("ls"), "\x1b") {
		t.Fatal("unexpected terminal output")
	}
}

func TestWatchColors(t *testing.T) {
	for _, kind := range []store.Type{store.TypeTask, store.TypeChore} {
		_, title := coloredTicket(&store.Ticket{Type: kind, Effort: store.EffortNormal})
		contains(t, title, "\x1b[33m"+string(kind))
		contains(t, title, "\x1b[33mnormal")
	}
	for effort, code := range map[store.Effort]string{"easy": "32", "normal": "33", "hard": "31"} {
		tk := &store.Ticket{Type: store.TypeBug, Effort: effort, Status: store.StatusInProgress, Title: "Fix"}
		marker, title := coloredTicket(tk)
		contains(t, marker, "\x1b[33m[~]")
		contains(t, title, "\x1b[31mbug")
		contains(t, title, "\x1b["+code+"m"+string(effort))
		if ansi.Strip(title) != titleWithType(tk) {
			t.Fatal(title)
		}
	}
}

func TestWatchScrollAndRecovery(t *testing.T) {
	m := watchModel{width: 40, height: 4, snapshot: snapshot{rows: []string{"one", "two", "three", "four", "five"}}}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	m = next.(watchModel)
	if m.offset != 2 {
		t.Fatal(m.offset)
	}
	next, retry := m.Update(snapshot{err: errors.New("busy")})
	m = next.(watchModel)
	contains(t, m.View(), "three")
	contains(t, m.View(), "busy")
	if retry == nil {
		t.Fatal("missing retry")
	}
	next, _ = m.Update(snapshot{rows: []string{strings.Repeat("界", 40)}})
	m = next.(watchModel)
	if m.offset != 0 || m.err != nil {
		t.Fatal("failed recovery")
	}
	contains(t, m.View(), "…")
	for _, line := range strings.Split(m.View(), "\n") {
		if ansi.StringWidth(line) > m.width {
			t.Fatal(line)
		}
	}
}
