// Package ui is the terminal interface: CPU/RAM/network cards with history, a
// process table and a connections view showing which process talks to which
// address. It only reads data through the api package.
//
// ui.go holds the state and key handling, view.go does the drawing and
// search.go the filtering.
package ui

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"linux-system-monitor/api"
)

const (
	refreshEvery = time.Second
	historyLen   = 120 // samples kept for the sparklines
)

type column struct {
	rt    api.ResourceType
	title string
}

// sortColumns are the sortable columns, left to right (also the tab order).
var sortColumns = []column{
	{api.CPU, "CPU"},
	{api.RAM, "RAM"},
	{api.NETDown, "DOWN"},
	{api.NETUp, "UP"},
}

type startedMsg struct{}
type tickMsg struct{}

type history struct{ cpu, ram, down, up []float64 }

// Model is the Bubble Tea model.
type Model struct {
	snap          *api.Snapshot
	hist          history
	sortBy        api.ResourceType
	desc          bool // true: highest first
	netView       bool // connections table instead of processes
	connSort      api.ResourceType
	connDesc      bool
	offset        int    // first visible table row
	query         string // table filter, "" shows everything
	searching     bool   // keys are typed into query
	width, height int
	ready         bool
}

func New() Model {
	return Model{sortBy: api.CPU, desc: true, connSort: api.NETDown, connDesc: true, width: 100, height: 30}
}

// connKey handles the sort keys of the connections view.
func (m Model) connKey(key string) Model {
	rt := m.connSort
	switch key {
	case "d":
		rt = api.NETDown
	case "u":
		rt = api.NETUp
	case "tab", "shift+tab":
		if rt == api.NETDown {
			rt = api.NETUp
		} else {
			rt = api.NETDown
		}
	case "r":
		m.connDesc, m.offset = !m.connDesc, 0
		return m
	default:
		return m
	}
	if rt == m.connSort {
		m.connDesc = !m.connDesc
	} else {
		m.connSort, m.connDesc = rt, true
	}
	m.offset = 0
	return m
}

// sortOn sorts by rt. Choosing the column that is already active flips the
// direction instead.
func (m Model) sortOn(rt api.ResourceType) Model {
	if m.sortBy == rt {
		m.desc = !m.desc
	} else {
		m.sortBy, m.desc = rt, true
	}
	m.offset = 0
	return m
}

// cycleSort moves the sort column step places along sortColumns (wrapping),
// starting with the highest values first.
func (m Model) cycleSort(step int) Model {
	i := slices.IndexFunc(sortColumns, func(c column) bool { return c.rt == m.sortBy })
	n := len(sortColumns)
	m.sortBy, m.desc, m.offset = sortColumns[(i+step+n)%n].rt, true, 0
	return m
}

// Init starts the api's background collector. Its first update blocks for
// ~1s, so it runs as a Cmd. The monitor runs until the program exits.
func (m Model) Init() tea.Cmd {
	return func() tea.Msg {
		api.Start(time.Second)
		return startedMsg{}
	}
}

// tick schedules the next read of the latest snapshot.
func tick() tea.Cmd {
	return tea.Tick(refreshEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

// refresh takes the latest snapshot and, if it is new, records it in history.
func (m Model) refresh() Model {
	s := api.GetSnapshot()
	if m.snap != nil && s.Taken.Equal(m.snap.Taken) {
		return m
	}
	m.snap = s
	down, up, _ := netTotals(s)
	push := func(h []float64, v float64) []float64 {
		h = append(h, v)
		return h[max(0, len(h)-historyLen):]
	}
	m.hist.cpu = push(m.hist.cpu, s.CPUPercent)
	m.hist.ram = push(m.hist.ram, s.RAMUsedPercent)
	m.hist.down = push(m.hist.down, down)
	m.hist.up = push(m.hist.up, up)
	return m
}

// netTotals sums all processes; ok is false when the platform reports nothing.
func netTotals(s *api.Snapshot) (down, up float64, ok bool) {
	for _, p := range s.Processes {
		down += p.Net.Down
		up += p.Net.Up
		ok = ok || p.Net.Available
	}
	return down, up, ok
}

func (m Model) rowCount() int {
	switch {
	case m.snap == nil:
		return 0
	case m.netView:
		return len(m.connections())
	}
	return len(m.processes())
}

func (m Model) scrollTo(offset int) Model {
	m.offset = max(0, min(offset, m.rowCount()-m.visibleRows()))
	return m
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case startedMsg:
		m = m.refresh()
		m.ready = true
		return m, tick()
	case tickMsg:
		m = m.refresh()
		return m.scrollTo(m.offset), tick()
	case tea.KeyMsg:
		if m.searching {
			return m.searchKey(msg)
		}
		switch key := msg.String(); key {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "/":
			m.searching = true
		case "esc":
			m.query, m.offset = "", 0
		case "n":
			m.netView, m.offset = !m.netView, 0
		case "up", "k":
			m = m.scrollTo(m.offset - 1)
		case "down", "j":
			m = m.scrollTo(m.offset + 1)
		case "pgup":
			m = m.scrollTo(m.offset - m.visibleRows())
		case "pgdown", " ":
			m = m.scrollTo(m.offset + m.visibleRows())
		case "home", "g":
			m.offset = 0
		case "end", "G":
			m = m.scrollTo(m.rowCount())
		default:
			if m.netView {
				return m.connKey(key), nil
			}
			switch key {
			case "tab":
				m = m.cycleSort(1)
			case "shift+tab":
				m = m.cycleSort(-1)
			case "c":
				m = m.sortOn(api.CPU)
			case "m":
				m = m.sortOn(api.RAM)
			case "d":
				m = m.sortOn(api.NETDown)
			case "u":
				m = m.sortOn(api.NETUp)
			case "r":
				m.desc, m.offset = !m.desc, 0
			}
		}
	}
	return m, nil
}
