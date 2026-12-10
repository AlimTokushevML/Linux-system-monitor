package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"linux-system-monitor/api"
)

const (
	pidWidth     = 7
	numWidth     = 11
	protoWidth   = 5
	maxRemote    = 47 // fits "[full IPv6]:port"
	compactBelow = 66 // narrower terminals get one-line stats instead of cards
)

// adaptive colors stay readable on light and dark terminals.
func adaptive(light, dark string) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: light, Dark: dark}
}

var (
	accent = adaptive("#6D28D9", "#A78BFA")
	muted  = adaptive("#6B7280", "#6B7280")
	faint  = adaptive("#D1D5DB", "#374151")
	stripe = adaptive("#F3F4F6", "#1F2430")
	green  = adaptive("#047857", "#34D399")
	yellow = adaptive("#B45309", "#FBBF24")
	red    = adaptive("#B91C1C", "#F87171")
	cyan   = adaptive("#0E7490", "#22D3EE")
	pink   = adaptive("#BE185D", "#F472B6")

	plain      = lipgloss.NewStyle()
	bold       = lipgloss.NewStyle().Bold(true)
	mutedStyle = lipgloss.NewStyle().Foreground(muted)
	badge      = lipgloss.NewStyle().Bold(true).Padding(0, 1).
			Foreground(adaptive("#FFFFFF", "#111827")).Background(accent)
	box = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(faint).Padding(0, 1)
)

func color(c lipgloss.TerminalColor) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func loadColor(percent float64) lipgloss.AdaptiveColor {
	switch {
	case percent >= 85:
		return red
	case percent >= 60:
		return yellow
	}
	return green
}

func (m Model) View() string {
	if !m.ready {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			badge.Render("Linux System Monitor")+"\n\n"+mutedStyle.Render("collecting data…"))
	}
	parts := []string{m.header(), m.stats()}
	if w := m.snap.NetWarning; w != "" {
		parts = append(parts, color(yellow).Render(" ▲ "+truncate(w, m.width-3)))
	}
	parts = append(parts, m.tabs(), m.panel(), m.footer())
	return strings.Join(parts, "\n")
}

// visibleRows is how many table rows fit below everything else.
func (m Model) visibleRows() int {
	used := 1 + 5 + 1 + 3 + 1 // header, cards, tabs, panel border + column titles, footer
	if m.width < compactBelow {
		used -= 2 // three stat lines instead of five card lines
	}
	if m.snap != nil && m.snap.NetWarning != "" {
		used++
	}
	return max(1, m.height-used)
}

// spread puts left and right at the two ends of a line of the given width.
func spread(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return clip(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func clip(s string, width int) string { return plain.MaxWidth(width).Render(s) }

func (m Model) header() string {
	info := fmt.Sprintf("%d processes · %s ", len(m.snap.Processes), m.snap.Taken.Format("15:04:05"))
	return spread(badge.Render("◉ Linux System Monitor"), mutedStyle.Render(info), m.width)
}

func (m Model) stats() string {
	s := m.snap
	used := s.RAMTotal * s.RAMUsedPercent / 100
	down, up, netOK := netTotals(s)
	downText, upText := "n/a", "n/a"
	if netOK {
		downText, upText = api.FormatRate(down), api.FormatRate(up)
	}
	percent := func(p float64) string {
		return color(loadColor(p)).Bold(true).Render(fmt.Sprintf("%.1f%%", p))
	}

	if m.width < compactBelow {
		line := func(name string, p float64) string {
			return clip(bold.Render(name)+" "+bar(p, max(5, m.width-14))+" "+percent(p), m.width)
		}
		net := bold.Render("NET") + " " + color(cyan).Render("↓ "+downText) + "  " + color(pink).Render("↑ "+upText)
		return strings.Join([]string{line("CPU", s.CPUPercent), line("RAM", s.RAMUsedPercent), clip(net, m.width)}, "\n")
	}

	third := m.width / 3
	card := func(outer int, lines ...string) string {
		return box.Width(outer - 2).Render(strings.Join(lines, "\n"))
	}
	gauge := func(outer int, name string, p float64, hist []float64, detail string) string {
		inner := outer - 4
		last := color(accent).Render(sparkline(hist, inner, 100))
		if detail != "" {
			last = mutedStyle.Render(truncate(detail, inner))
		}
		return card(outer, spread(bold.Render(name), percent(p), inner), bar(p, inner), last)
	}

	netWidth := m.width - 2*third
	inner := netWidth - 4
	netLine := func(arrow, text string, hist []float64, c lipgloss.AdaptiveColor) string {
		label := fmt.Sprintf("%s %-11s ", arrow, text)
		// scale to the recent peak, but don't blow idle chatter up to full height
		peak := 10.0 * 1024
		for _, v := range hist {
			peak = max(peak, v)
		}
		return color(c).Render(clip(label, inner)) + color(c).Render(sparkline(hist, inner-lipgloss.Width(label), peak))
	}

	return lipgloss.JoinHorizontal(lipgloss.Top,
		gauge(third, "CPU", s.CPUPercent, m.hist.cpu, ""),
		gauge(third, "RAM", s.RAMUsedPercent, m.hist.ram,
			api.FormatRAM(used)+" of "+api.FormatRAM(s.RAMTotal)),
		card(netWidth, bold.Render("NETWORK"),
			netLine("↓", downText, m.hist.down, cyan),
			netLine("↑", upText, m.hist.up, pink)),
	)
}

func bar(percent float64, width int) string {
	percent = min(max(percent, 0), 100)
	filled := int(percent/100*float64(width) + 0.5)
	return color(loadColor(percent)).Render(strings.Repeat("━", filled)) +
		color(faint).Render(strings.Repeat("━", width-filled))
}

// sparkline draws the newest width values, right-aligned, scaled to peak.
func sparkline(values []float64, width int, peak float64) string {
	if width <= 0 {
		return ""
	}
	levels := []rune("▁▂▃▄▅▆▇█")
	values = values[max(0, len(values)-width):]
	out := []rune(strings.Repeat(" ", width-len(values)))
	for _, v := range values {
		i := int(v / peak * float64(len(levels)-1))
		out = append(out, levels[max(0, min(i, len(levels)-1))])
	}
	return string(out)
}

func (m Model) tabs() string {
	tab := func(title string, active bool) string {
		if active {
			return badge.Render(title)
		}
		return mutedStyle.Padding(0, 1).Render(title)
	}
	left := tab("Processes", !m.netView) + " " + tab("Connections", m.netView)
	switch {
	case m.searching:
		left += color(accent).Bold(true).Render("  / ") + truncate(m.query, 24) + color(accent).Render("█")
	case m.query != "":
		left += mutedStyle.Render("  / ") + truncate(m.query, 24)
	}

	total, right := m.rowCount(), ""
	if total > 0 {
		right = fmt.Sprintf("%d–%d of %d ", m.offset+1, min(total, m.offset+m.visibleRows()), total)
	}
	return spread(left, mutedStyle.Render(right), m.width)
}

type cell struct {
	text  string
	width int
	right bool
	style lipgloss.Style
}

// row lays the cells out on one line, with an optional background.
func row(cells []cell, inner int, background lipgloss.TerminalColor) string {
	var b strings.Builder
	space := plain
	if background != nil {
		space = space.Background(background)
	}
	used := 0
	for i, c := range cells {
		if i > 0 {
			b.WriteString(space.Render(" "))
			used++
		}
		text := truncate(c.text, c.width)
		pad := strings.Repeat(" ", max(0, c.width-lipgloss.Width(text)))
		if c.right {
			text = pad + text
		} else {
			text += pad
		}
		style := c.style
		if background != nil {
			style = style.Background(background)
		}
		b.WriteString(style.Render(text))
		used += c.width
	}
	b.WriteString(space.Render(strings.Repeat(" ", max(0, inner-used))))
	return clip(b.String(), inner)
}

// title is a column heading; the sorted one is highlighted with an arrow.
func title(name string, width int, right, active, desc bool) cell {
	if !active {
		return cell{name, width, right, mutedStyle.Bold(true)}
	}
	arrow := " ▲"
	if desc {
		arrow = " ▼"
	}
	return cell{name + arrow, width, right, color(accent).Bold(true)}
}

// value dims idle numbers so the busy ones stand out.
func value(text string, amount float64, busy lipgloss.Style) cell {
	if amount <= 0 {
		busy = color(muted)
	}
	return cell{text, numWidth, true, busy}
}

func (m Model) panel() string {
	inner := m.width - 4
	var lines []string
	if m.netView {
		lines = m.connLines(inner)
	} else {
		lines = m.processLines(inner)
	}
	// keep the panel the same height however few rows there are
	for len(lines) < m.visibleRows()+1 {
		lines = append(lines, "")
	}
	return box.Width(m.width - 2).Render(strings.Join(lines, "\n"))
}

func window[T any](items []T, offset, rows int) []T {
	start := max(0, min(offset, len(items)))
	return items[start:min(len(items), start+rows)]
}

func (m Model) processLines(inner int) []string {
	nameW := max(10, inner-pidWidth-len(sortColumns)*(numWidth+1)-1)

	head := []cell{title("PID", pidWidth, false, false, false), title("NAME", nameW, false, false, false)}
	for _, c := range sortColumns {
		head = append(head, title(c.title, numWidth, true, c.rt == m.sortBy, m.desc))
	}
	lines := []string{row(head, inner, nil)}

	procs := m.processes()
	styles := map[api.ResourceType]lipgloss.Style{
		api.CPU: plain, api.RAM: plain, api.NETDown: color(cyan), api.NETUp: color(pink),
	}
	for i, p := range window(procs, m.offset, m.visibleRows()) {
		cells := []cell{
			{strconv.Itoa(p.PID), pidWidth, false, mutedStyle},
			{p.Name, nameW, false, plain},
		}
		for _, c := range sortColumns {
			style := styles[c.rt]
			if c.rt == api.CPU && p.Consumption[api.CPU] >= 60 {
				style = color(loadColor(p.Consumption[api.CPU]))
			}
			if c.rt == m.sortBy {
				style = style.Bold(true)
			}
			cells = append(cells, value(p.FormatConsumption(c.rt), p.Consumption[c.rt], style))
		}
		lines = append(lines, row(cells, inner, background(m.offset+i)))
	}
	if len(procs) == 0 {
		lines = append(lines, mutedStyle.Render("nothing matches"))
	}
	return lines
}

func background(index int) lipgloss.TerminalColor {
	if index%2 == 1 {
		return stripe
	}
	return nil
}

// connLines lists who downloads from / uploads to where.
func (m Model) connLines(inner int) []string {
	flex := inner - pidWidth - protoWidth - 2*numWidth - 5 // 5 separators
	remoteW := min(maxRemote, max(21, flex*2/3))
	nameW := max(10, flex-remoteW)

	lines := []string{row([]cell{
		title("PID", pidWidth, false, false, false),
		title("NAME", nameW, false, false, false),
		title("PROTO", protoWidth, false, false, false),
		title("REMOTE", remoteW, false, false, false),
		title("DOWN", numWidth, true, m.connSort == api.NETDown, m.connDesc),
		title("UP", numWidth, true, m.connSort == api.NETUp, m.connDesc),
	}, inner, nil)}

	conns := m.connections()
	for i, c := range window(conns, m.offset, m.visibleRows()) {
		remote := c.Remote
		if remote == "" {
			remote = "(various)"
		}
		proto := color(green)
		if c.Proto == "udp" {
			proto = color(yellow)
		}
		lines = append(lines, row([]cell{
			{strconv.Itoa(c.PID), pidWidth, false, mutedStyle},
			{c.Process, nameW, false, plain},
			{c.Proto, protoWidth, false, proto},
			{truncateMiddle(remote, remoteW), remoteW, false, plain},
			value(api.FormatRate(c.Down), c.Down, color(cyan)),
			value(api.FormatRate(c.Up), c.Up, color(pink)),
		}, inner, background(m.offset+i)))
	}
	if len(conns) == 0 {
		empty := "no connections visible"
		if m.query != "" {
			empty = "nothing matches"
		}
		lines = append(lines, mutedStyle.Render(empty))
	}
	return lines
}

func (m Model) footer() string {
	hint := func(key, what string) string {
		return color(accent).Bold(true).Render(key) + " " + mutedStyle.Render(what)
	}
	view, sorts := "connections", "c m d u"
	if m.netView {
		view, sorts = "processes", "d u"
	}
	hints := []string{
		hint("q", "quit"), hint("/", "search"), hint("n", view),
		hint(sorts, "sort"), hint("r", "reverse"), hint("↑↓", "scroll"),
	}
	switch {
	case m.searching:
		hints = []string{hint("enter", "keep filter"), hint("esc", "clear"), hint("↑↓", "scroll")}
	case m.query != "":
		hints = append([]string{hint("esc", "clear filter")}, hints...)
	}
	return clip(" "+strings.Join(hints, mutedStyle.Render(" · ")), m.width)
}

// truncate shortens s to n terminal cells. Control characters are dropped, as
// process names are not under our control.
func truncate(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if lipgloss.Width(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > n {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// truncateMiddle keeps both ends, so an address doesn't lose its port.
func truncateMiddle(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	head := (n - 1) / 2
	return string(r[:head]) + "…" + string(r[len(r)-(n-1-head):])
}
