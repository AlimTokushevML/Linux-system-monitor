package ui

import (
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"linux-system-monitor/api"
)

// matches reports whether any field contains the query, ignoring case.
func (m Model) matches(fields ...string) bool {
	query := strings.ToLower(m.query)
	return slices.ContainsFunc(fields, func(f string) bool {
		return strings.Contains(strings.ToLower(f), query)
	})
}

// processes is the process table: filtered by name or PID, then sorted.
func (m Model) processes() []api.ProcInfo {
	return slices.DeleteFunc(m.snap.Sorted(m.sortBy, m.desc), func(p api.ProcInfo) bool {
		return !m.matches(p.Name, strconv.Itoa(p.PID))
	})
}

// connections is the connections table: filtered by process, PID, protocol or
// remote address, then sorted.
func (m Model) connections() []api.Connection {
	return slices.DeleteFunc(m.snap.SortedConnections(m.connSort, m.connDesc), func(c api.Connection) bool {
		return !m.matches(c.Process, strconv.Itoa(c.PID), c.Proto, c.Remote)
	})
}

// searchKey edits the query while the search box has focus, so letters like q
// or n are typed instead of running their commands. Arrows still scroll.
func (m Model) searchKey(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	case tea.KeyEnter: // keep the filter, go back to commands
		m.searching = false
	case tea.KeyEsc:
		m.searching, m.query, m.offset = false, "", 0
	case tea.KeyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query, m.offset = string(r[:len(r)-1]), 0
		}
	case tea.KeyCtrlU:
		m.query, m.offset = "", 0
	case tea.KeyRunes, tea.KeySpace:
		m.query, m.offset = m.query+string(msg.Runes), 0
	case tea.KeyUp:
		m = m.scrollTo(m.offset - 1)
	case tea.KeyDown:
		m = m.scrollTo(m.offset + 1)
	case tea.KeyPgUp:
		m = m.scrollTo(m.offset - m.visibleRows())
	case tea.KeyPgDown:
		m = m.scrollTo(m.offset + m.visibleRows())
	}
	return m, nil
}
