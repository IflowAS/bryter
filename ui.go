package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type screen int

const (
	screenProcs screen = iota
	screenSQL
)

type pane int

const (
	paneList pane = iota
	paneLog
)

type (
	tickMsg     time.Time
	refreshMsg  struct{}
	quitDoneMsg struct{}
	flashMsg    string
	sqlDoneMsg  struct {
		query string
		res   QueryResult
	}
)

const (
	listWidth   = 38 // content width of the process list pane
	narrowWidth = 96 // below this, show one pane at a time
	stopTimeout = 5 * time.Second
)

// Keys shown in the status bar, narrowed to whatever is actually in reach: the
// bar is the only place these are documented in the app, so each list covers
// the keys that work in that context, most useful first — the tail is what gets
// truncated on a narrow terminal.
var listHints = [][2]string{
	{"↑↓", "select"}, {"→", "output"},
	{"s", "start"}, {"x", "stop"}, {"r", "restart"}, {"S/X", "all"},
	{"c", "url"}, {"o", "hide output"}, {"tab", "sql"}, {"Q", "quit+stop"}, {"q", "quit"},
}

// listOnlyHints replaces listHints once the output pane is hidden: there is no
// second pane to move to, and "o" is the only way back, so it moves up front.
var listOnlyHints = [][2]string{
	{"↑↓", "select"}, {"o", "show output"},
	{"s", "start"}, {"x", "stop"}, {"r", "restart"}, {"S/X", "all"},
	{"c", "url"}, {"tab", "sql"}, {"Q", "quit+stop"}, {"q", "quit"},
}

var logHints = [][2]string{
	{"↑↓", "scroll"}, {"pgup/pgdn", "page"}, {"g/G", "top/end"},
	{"f", "follow"}, {"ctrl+l", "clear"}, {"←", "list"},
	{"o", "hide output"}, {"tab", "sql"}, {"Q", "quit+stop"}, {"q", "quit"},
}

var sqlHints = [][2]string{
	{"enter", "run"}, {"↑↓", "history"}, {"pgup/pgdn", "scroll"},
	{"ctrl+u", "clear"}, {"ctrl+w", "del word"}, {"esc", "back"}, {"ctrl+c", "quit"},
}

// sqlDBHints replaces sqlHints when there is more than one database to cycle.
// The bar is the only place these keys are written down, so nothing is dropped
// to make room for ctrl+n: the tail is simply the first to be truncated away.
var sqlDBHints = [][2]string{
	{"enter", "run"}, {"ctrl+n", "db"}, {"↑↓", "history"}, {"pgup/pgdn", "scroll"},
	{"ctrl+u", "clear"}, {"ctrl+w", "del word"}, {"esc", "back"}, {"ctrl+c", "quit"},
}

type model struct {
	cfg   *Config
	mgr   *Manager
	dbs   []*DB
	dbIdx int
	procs []*Process
	// headers maps the index of the first process of a section to its title.
	headers map[int]string

	width, height int
	screen        screen
	pane          pane
	cursor        int

	follow    bool
	logScroll int // visual rows scrolled up from the bottom

	// hideLog drops the output pane entirely, leaving the process list the
	// whole screen; "o" toggles it and hide_output sets how it starts.
	hideLog bool

	flash      string
	flashUntil time.Time

	// quitting: Q is stopping everything before the program exits.
	quitting bool

	// SQL screen
	input    []rune
	inputPos int
	history  []string
	histIdx  int
	draft    string

	sqlRunning bool
	sqlQuery   string
	sqlRes     *QueryResult
	sqlScroll  int
}

func newModel(cfg *Config, mgr *Manager, dbs []*DB) model {
	return model{
		cfg:     cfg,
		mgr:     mgr,
		dbs:     dbs,
		procs:   mgr.Ordered(),
		headers: sectionHeaders(mgr),
		follow:  true,
		hideLog: cfg.HideOutput,
	}
}

// sectionHeaders places a heading above the first entry of each section: one
// per group once the config uses groups, otherwise the original SERVERS and
// TUNNELS split. An empty section gets no heading, since it has no first entry.
func sectionHeaders(mgr *Manager) map[int]string {
	h := map[int]string{}
	if mgr.Grouped() {
		i := 0
		for _, g := range mgr.Groups {
			if len(g.Procs) > 0 {
				h[i] = strings.ToUpper(g.Name)
				i += len(g.Procs)
			}
		}
		return h
	}
	if len(mgr.Servers) > 0 {
		h[0] = "SERVERS"
	}
	if len(mgr.Tunnels) > 0 {
		h[len(mgr.Servers)] = "TUNNELS"
	}
	return h
}

func tick() tea.Cmd {
	return tea.Tick(300*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// refreshCmd re-reads the state and log files the supervisors maintain. It
// touches the disk, so it runs off the UI goroutine.
func refreshCmd(mgr *Manager) tea.Cmd {
	return func() tea.Msg {
		mgr.Refresh()
		return refreshMsg{}
	}
}

func flash(s string) tea.Cmd {
	return func() tea.Msg { return flashMsg(s) }
}

func startCmd(p *Process) tea.Cmd {
	return func() tea.Msg {
		if err := p.Start(); err != nil {
			return flashMsg(err.Error())
		}
		return refreshMsg{}
	}
}

func stopCmd(p *Process) tea.Cmd {
	return func() tea.Msg {
		p.Stop(stopTimeout)
		return refreshMsg{}
	}
}

// stopAllAndQuitCmd backs the Q key: nothing stops on its own any more, so this
// is the one place the TUI shuts the whole dev setup down.
func stopAllAndQuitCmd(mgr *Manager) tea.Cmd {
	return func() tea.Msg {
		mgr.stopAll(stopTimeout)
		return quitDoneMsg{}
	}
}

func restartCmd(p *Process) tea.Cmd {
	return func() tea.Msg {
		if err := p.Restart(stopTimeout); err != nil {
			return flashMsg(err.Error())
		}
		return refreshMsg{}
	}
}

func (m model) Init() tea.Cmd { return tea.Batch(tick(), refreshCmd(m.mgr)) }

func (m model) selected() *Process { return m.procs[m.cursor] }

// ── layout helpers ─────────────────────────────────────────────────────────

func (m model) splitView() bool    { return m.width >= narrowWidth && !m.hideLog }
func (m model) bodyHeight() int    { return max(0, m.height-2) }          // minus header + footer
func (m model) panelContentH() int { return max(0, m.bodyHeight()-2) }    // minus borders
func (m model) logHeight() int     { return max(0, m.panelContentH()-1) } // minus pane title
func (m model) sqlResultsH() int   { return max(0, m.bodyHeight()-6) }    // input panel is 4 rows
func (m model) sqlPageSize() int   { return max(1, m.sqlResultsH()-3) }   // title + header + separator
func (m model) logWidth() int {
	if m.splitView() {
		return max(10, m.width-(listWidth+2)-2)
	}
	return max(10, m.width-2)
}

// ── update ─────────────────────────────────────────────────────────────────

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m.clampLog(), nil
	case tickMsg:
		if m.flash != "" && time.Now().After(m.flashUntil) {
			m.flash = ""
		}
		return m, tea.Batch(tick(), refreshCmd(m.mgr))
	case refreshMsg:
		return m, nil
	case flashMsg:
		m.flash = string(msg)
		m.flashUntil = time.Now().Add(4 * time.Second)
		return m, nil
	case sqlDoneMsg:
		m.sqlRunning = false
		res := msg.res
		m.sqlRes = &res
		m.sqlScroll = 0
		return m, nil
	case tea.PasteMsg:
		if m.screen == screenSQL {
			text := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(msg.Content)
			m.insertText(text)
		}
		return m, nil
	case quitDoneMsg:
		return m, tea.Quit
	case tea.KeyPressMsg:
		// While Q is shutting things down the only key left is a hard exit.
		if m.quitting {
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		}
		if m.screen == screenSQL {
			return m.updateSQL(msg)
		}
		return m.updateProcs(msg)
	}
	return m, nil
}

// keyName normalises a key press so plain characters (including shifted ones
// like "S") match the same way regardless of terminal keyboard protocol.
func keyName(msg tea.KeyPressMsg) string {
	if msg.Text != "" && isPrintable(msg.Text) {
		return msg.Text
	}
	return msg.String()
}

func isPrintable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (m model) updateProcs(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.selected()
	key := keyName(msg)

	switch key {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "Q":
		m.quitting = true
		return m, stopAllAndQuitCmd(m.mgr)
	case "tab":
		m.screen = screenSQL
		return m, nil
	case "right", "l", "enter":
		// Asking for the output is also a way to get it back on screen.
		m.hideLog = false
		m.pane = paneLog
		return m.clampLog(), nil
	case "o":
		m.hideLog = !m.hideLog
		if m.hideLog {
			m.pane = paneList
		}
		return m.clampLog(), nil
	case "left", "h", "esc":
		m.pane = paneList
		return m, nil
	case "s":
		return m, startCmd(p)
	case "x":
		return m, stopCmd(p)
	case "r":
		return m, restartCmd(p)
	case "S":
		var cmds []tea.Cmd
		var picked []*Process
		for _, sp := range m.mgr.Servers {
			if st := sp.State().Status; st != StatusRunning && st != StatusExternal && sp.twinSkip(picked, false) == "" {
				picked = append(picked, sp)
				cmds = append(cmds, startCmd(sp))
			}
		}
		return m, tea.Batch(cmds...)
	case "X":
		var cmds []tea.Cmd
		for _, sp := range m.procs {
			if sp.State().Status == StatusRunning {
				cmds = append(cmds, stopCmd(sp))
			}
		}
		return m, tea.Batch(cmds...)
	case "f":
		m.follow = !m.follow
		if m.follow {
			m.logScroll = 0
		}
		return m, nil
	case "c":
		u := p.State().URL
		if u == "" {
			return m, flash("no URL to copy for " + p.Cfg.Name)
		}
		if err := copyToClipboard(u); err != nil {
			return m, flash("copy failed: " + err.Error())
		}
		return m, flash("copied " + u)
	case "ctrl+l":
		p.ClearLog()
		m.follow = true
		m.logScroll = 0
		return m, nil
	case "g":
		m.follow = false
		m.logScroll = 1 << 30
		return m.clampLog(), nil
	case "G":
		m.follow = true
		m.logScroll = 0
		return m, nil
	}

	up := key == "up" || key == "k"
	down := key == "down" || key == "j"
	pgup := key == "pgup"
	pgdown := key == "pgdown"

	if m.pane == paneList {
		switch {
		case up && m.cursor > 0:
			m.cursor--
		case down && m.cursor < len(m.procs)-1:
			m.cursor++
		default:
			return m, nil
		}
		m.follow = true
		m.logScroll = 0
		return m, nil
	}

	step := 1
	if pgup || pgdown {
		step = max(1, m.logHeight()/2)
	}
	switch {
	case up || pgup:
		m.follow = false
		m.logScroll += step
	case down || pgdown:
		m.logScroll -= step
		if m.logScroll <= 0 {
			m.logScroll = 0
			m.follow = true
		}
	}
	return m.clampLog(), nil
}

func (m model) clampLog() model {
	if m.width == 0 || len(m.procs) == 0 {
		return m
	}
	rows := logRows(m.selected(), m.logWidth())
	maxScroll := max(0, len(rows)-m.logHeight())
	if m.logScroll > maxScroll {
		m.logScroll = maxScroll
	}
	if m.logScroll < 0 {
		m.logScroll = 0
	}
	return m
}

// db is the database the SQL screen is pointed at. There is always at least
// one: loadConfig keeps an unconfigured entry rather than none.
func (m model) db() *DB {
	if len(m.dbs) == 0 {
		return newDB(DBConfig{})
	}
	return m.dbs[m.dbIdx%len(m.dbs)]
}

// cycleDB moves to the next database, wrapping. The results on screen belong to
// the one that ran them, so they are cleared rather than left to mislead.
func (m model) cycleDB() (tea.Model, tea.Cmd) {
	if len(m.dbs) < 2 || m.sqlRunning {
		return m, nil
	}
	m.dbIdx = (m.dbIdx + 1) % len(m.dbs)
	m.sqlRes = nil
	m.sqlQuery = ""
	m.sqlScroll = 0
	return m, flash("db: " + m.db().Name())
}

func (m model) updateSQL(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "tab":
		m.screen = screenProcs
		return m, nil
	case "enter":
		return m.runQuery()
	case "ctrl+n":
		return m.cycleDB()
	case "backspace":
		if m.inputPos > 0 {
			m.input = append(m.input[:m.inputPos-1], m.input[m.inputPos:]...)
			m.inputPos--
		}
	case "delete":
		if m.inputPos < len(m.input) {
			m.input = append(m.input[:m.inputPos], m.input[m.inputPos+1:]...)
		}
	case "left":
		if m.inputPos > 0 {
			m.inputPos--
		}
	case "right":
		if m.inputPos < len(m.input) {
			m.inputPos++
		}
	case "home", "ctrl+a":
		m.inputPos = 0
	case "end", "ctrl+e":
		m.inputPos = len(m.input)
	case "ctrl+u":
		m.input = nil
		m.inputPos = 0
	case "ctrl+w":
		i := m.inputPos
		for i > 0 && m.input[i-1] == ' ' {
			i--
		}
		for i > 0 && m.input[i-1] != ' ' {
			i--
		}
		m.input = append(m.input[:i], m.input[m.inputPos:]...)
		m.inputPos = i
	case "up":
		m.historyMove(-1)
	case "down":
		m.historyMove(1)
	case "pgup":
		m.sqlScroll -= m.sqlPageSize()
		m.clampSQL()
	case "pgdown":
		m.sqlScroll += m.sqlPageSize()
		m.clampSQL()
	default:
		if msg.Text != "" && isPrintable(msg.Text) {
			m.insertText(msg.Text)
		}
	}
	return m, nil
}

func (m *model) insertText(s string) {
	r := []rune(s)
	out := make([]rune, 0, len(m.input)+len(r))
	out = append(out, m.input[:m.inputPos]...)
	out = append(out, r...)
	out = append(out, m.input[m.inputPos:]...)
	m.input = out
	m.inputPos += len(r)
}

func (m *model) historyMove(d int) {
	if len(m.history) == 0 {
		return
	}
	if m.histIdx == len(m.history) && d < 0 {
		m.draft = string(m.input)
	}
	idx := m.histIdx + d
	if idx < 0 || idx > len(m.history) {
		return
	}
	m.histIdx = idx
	if idx == len(m.history) {
		m.input = []rune(m.draft)
	} else {
		m.input = []rune(m.history[idx])
	}
	m.inputPos = len(m.input)
}

func (m *model) clampSQL() {
	if m.sqlRes == nil {
		m.sqlScroll = 0
		return
	}
	maxScroll := max(0, len(m.sqlRes.Rows)-m.sqlPageSize())
	if m.sqlScroll > maxScroll {
		m.sqlScroll = maxScroll
	}
	if m.sqlScroll < 0 {
		m.sqlScroll = 0
	}
}

func (m model) runQuery() (tea.Model, tea.Cmd) {
	q := strings.TrimSpace(string(m.input))
	if q == "" || m.sqlRunning {
		return m, nil
	}
	if len(m.history) == 0 || m.history[len(m.history)-1] != q {
		m.history = append(m.history, q)
	}
	m.histIdx = len(m.history)
	m.draft = ""
	m.sqlRunning = true
	m.sqlQuery = q

	db := m.db()
	maxRows := db.Cfg().MaxRows
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		return sqlDoneMsg{query: q, res: db.Query(ctx, q, maxRows)}
	}
}

// ── view ───────────────────────────────────────────────────────────────────

func (m model) View() tea.View {
	var s string
	switch {
	case m.width == 0:
		s = "loading…"
	case m.width < 40 || m.height < 10:
		s = "terminal too small"
	case m.screen == screenSQL:
		s = m.viewSQL()
	default:
		s = m.viewProcs()
	}
	v := tea.NewView(s)
	v.AltScreen = true
	return v
}

func (m model) viewProcs() string {
	p := m.selected()
	h := m.panelContentH()

	var body string
	switch {
	case m.hideLog:
		body = m.renderList(m.width-2, h, true)
	case m.splitView():
		left := m.renderList(listWidth, h, m.pane == paneList)
		right := m.renderLog(p, m.logWidth(), h, m.pane == paneLog)
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	case m.pane == paneLog:
		body = m.renderLog(p, m.width-2, h, true)
	default:
		body = m.renderList(m.width-2, h, true)
	}
	return m.header() + "\n" + body + "\n" + m.statusBar()
}

func (m model) header() string {
	servers, tunnels := 0, 0
	for _, p := range m.procs {
		if st := p.State().Status; st != StatusRunning && st != StatusExternal {
			continue
		}
		if p.Kind == "tunnel" {
			tunnels++
		} else {
			servers++
		}
	}
	left := stTitle.Render(" bryter")
	if m.cfg.Root != "" {
		// Several projects can be open in neighbouring tabs; say which this is.
		left += stDim.Render(" · " + filepath.Base(m.cfg.Root))
	}
	right := stDim.Render(fmt.Sprintf("%d servers · %d tunnels running ", servers, tunnels))
	gap := max(1, m.width-ansi.StringWidth(left)-ansi.StringWidth(right))
	return ansi.Truncate(left+strings.Repeat(" ", gap)+right, m.width, "")
}

// statusBar is the bottom bar: which part of the app has focus, the keys that
// work there right now, and whatever the last action had to say. Every segment
// is painted with the bar background so the line reads as one bar.
func (m model) statusBar() string {
	var b strings.Builder

	if m.quitting {
		b.WriteString(stBarBusy.Render(" QUITTING "))
		b.WriteString(stBarLabel.Render("  stopping every process — ctrl+c to force"))
		return m.fillBar(b.String())
	}

	mode, hints := m.barContext()
	b.WriteString(stBarMode.Render(" " + mode + " "))
	if m.flash != "" {
		b.WriteString(stBarFlash.Render(" " + m.flash + " "))
	}
	for _, h := range hints {
		b.WriteString(stBar.Render("  "))
		b.WriteString(stBarKey.Render(h[0]))
		b.WriteString(stBarLabel.Render(" " + h[1]))
	}
	return m.fillBar(b.String())
}

// barContext picks the name and the key list for whatever currently has focus.
func (m model) barContext() (string, [][2]string) {
	if m.screen == screenSQL {
		if len(m.dbs) > 1 {
			return "SQL", sqlDBHints
		}
		return "SQL", sqlHints
	}
	if m.pane == paneLog {
		return "OUTPUT", logHints
	}
	if m.hideLog {
		return "PROCESSES", listOnlyHints
	}
	return "PROCESSES", listHints
}

// fillBar pads the bar to the full terminal width, or truncates it when the
// keys do not fit — which is why the least important ones come last.
func (m model) fillBar(s string) string {
	if gap := m.width - ansi.StringWidth(s); gap > 0 {
		return s + stBar.Render(strings.Repeat(" ", gap))
	}
	return ansi.Truncate(s, m.width, "…")
}

// panel draws a bordered box of exactly w×h content cells with a title line.
func panel(title string, lines []string, w, h int, focused bool) string {
	content := make([]string, 0, h)
	content = append(content, ansi.Truncate(title, w, "…"))
	for _, l := range lines {
		if len(content) >= h {
			break
		}
		content = append(content, ansi.Truncate(l, w, "…"))
	}
	for len(content) < h {
		content = append(content, "")
	}
	border := cDim
	if focused {
		border = cAccent
	}
	// Lip Gloss v2 counts the border inside Width/Height, so ask for two more of
	// each to get a w×h content area. Without this, a line of exactly w wraps,
	// every panel grows, and the view pushes the status bar off the screen.
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Width(w + 2).
		Height(h + 2).
		Render(strings.Join(content, "\n"))
}

func (m model) renderList(w, h int, focused bool) string {
	// With groups a section holds both kinds, so each tunnel says so itself.
	showKind := m.mgr.Grouped()
	var lines []string
	for i, p := range m.procs {
		if title, ok := m.headers[i]; ok {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, stSection.Render(title))
		}
		lines = append(lines, renderRow(p, w, i == m.cursor, showKind)...)
	}
	hint := "↑/↓ select · → output"
	if m.hideLog {
		hint = "↑/↓ select · o output"
	}
	title := stDim.Render(hint)
	return panel(title, lines, w, h, focused)
}

func renderRow(p *Process, w int, selected, showKind bool) []string {
	st := p.State()

	var dot, meta string
	switch st.Status {
	case StatusRunning:
		dot = stGreen.Render("●")
		meta = stDim.Render(uptime(time.Since(st.StartedAt)))
	case StatusStopping:
		dot = stYellow.Render("●")
		meta = stYellow.Render("stopping")
	case StatusFailed:
		dot = stRed.Render("●")
		meta = stRed.Render("failed")
	case StatusExternal:
		dot = stExternal.Render("●")
		meta = stExternal.Render("external")
	default:
		dot = stDim.Render("○")
	}

	port := ""
	if p.Cfg.Port > 0 {
		port = stDim.Render(fmt.Sprintf(":%d", p.Cfg.Port))
	}
	right := port
	if showKind && p.Kind == "tunnel" {
		if right != "" {
			right = "  " + right
		}
		right = stDim.Render("tunnel") + right
	}
	if meta != "" {
		if right != "" {
			right += "  "
		}
		right += meta
	}

	marker := " "
	name := p.Cfg.Name
	if selected {
		marker = stSelected.Render("▎")
		name = stSelected.Render(name)
	}
	left := marker + dot + " " + name

	gap := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		left = ansi.Truncate(left, max(4, w-ansi.StringWidth(right)-1), "…")
		gap = 1
	}
	rows := []string{left + strings.Repeat(" ", gap) + right}

	if st.URL != "" && st.Status == StatusRunning {
		u := ansi.Truncate(st.URL, max(4, w-5), "…")
		rows = append(rows, "   "+stDim.Render("↳ ")+stURL.Render(u))
	}
	return rows
}

// logRows wraps a process's output to width w.
func logRows(p *Process, w int) []string {
	lines := p.Lines()
	rows := make([]string, 0, len(lines))
	for _, l := range lines {
		if ansi.StringWidth(l) <= w {
			rows = append(rows, l)
			continue
		}
		rows = append(rows, strings.Split(ansi.Hardwrap(l, w, true), "\n")...)
	}
	return rows
}

func (m model) renderLog(p *Process, w, h int, focused bool) string {
	st := p.State()
	rows := logRows(p, w)
	logH := max(0, h-1)

	scroll := m.logScroll
	if m.follow {
		scroll = 0
	}
	end := len(rows) - scroll
	if end > len(rows) {
		end = len(rows)
	}
	if end < 0 {
		end = 0
	}
	start := max(0, end-logH)
	visible := rows[start:end]

	var status string
	switch st.Status {
	case StatusRunning:
		status = stGreen.Render("running") + stDim.Render(fmt.Sprintf(" · pid %d · up %s", st.PID, uptime(time.Since(st.StartedAt))))
	case StatusStopping:
		status = stYellow.Render("stopping")
	case StatusFailed:
		status = stRed.Render("failed") + stDim.Render(" · "+st.ExitMsg)
	case StatusExternal:
		status = stExternal.Render("external") + stDim.Render(" · running outside bryter · r to take over and capture output")
	default:
		status = stDim.Render("stopped")
	}
	title := stBold.Render(p.Cfg.Name) + stDim.Render(" · ") + status
	if !m.follow && scroll > 0 {
		title += stYellow.Render(fmt.Sprintf("  ↑%d", scroll))
	}

	if len(rows) == 0 {
		hint := "no output yet"
		if st.Status == StatusStopped {
			hint += " — press s to start"
		}
		visible = []string{stDim.Render(hint)}
	}
	return panel(title, visible, w, h, focused)
}

// ── SQL screen ─────────────────────────────────────────────────────────────

func (m model) viewSQL() string {
	w := m.width - 2
	db := m.db()
	target := stDim.Render(db.Target())
	if len(m.dbs) > 1 {
		target = stKey.Render(db.Name()) + stDim.Render(fmt.Sprintf(" (%d/%d) · ", m.dbIdx+1, len(m.dbs))) + target
	}
	inputPanel := panel(target, []string{m.renderInput(w)}, w, 2, true)
	results := panel(m.sqlTitle(), m.sqlLines(w), w, m.sqlResultsH(), false)
	return m.header() + "\n" + inputPanel + "\n" + results + "\n" + m.statusBar()
}

func (m model) renderInput(w int) string {
	prompt := stKey.Render("› ")
	avail := max(1, w-2)
	runes, pos := m.input, m.inputPos

	if len(runes) == 0 {
		return prompt + stCursor.Render(" ") + stDim.Render("type a query and press enter")
	}

	start := 0
	if pos >= avail {
		start = pos - avail + 1
	}
	end := min(len(runes), start+avail)
	seg := runes[start:end]
	rel := pos - start

	before := string(seg[:rel])
	cur, after := " ", ""
	if rel < len(seg) {
		cur = string(seg[rel])
		after = string(seg[rel+1:])
	}
	return prompt + before + stCursor.Render(cur) + after
}

func (m model) sqlTitle() string {
	switch {
	case m.sqlRunning:
		return stYellow.Render("running… ") + stDim.Render(m.sqlQuery)
	case m.sqlRes == nil:
		return stDim.Render("results")
	case m.sqlRes.Err != nil:
		return stRed.Render("error") + stDim.Render(" · "+m.sqlRes.Duration.Round(time.Millisecond).String())
	case len(m.sqlRes.Columns) == 0:
		return stGreen.Render("ok") + stDim.Render(" · statement executed in "+m.sqlRes.Duration.Round(time.Millisecond).String())
	}
	t := stGreen.Render(fmt.Sprintf("%d rows", len(m.sqlRes.Rows))) +
		stDim.Render(" · "+m.sqlRes.Duration.Round(time.Millisecond).String())
	if m.sqlRes.Truncated {
		t += stYellow.Render(fmt.Sprintf(" · truncated at %d (max_rows)", m.db().Cfg().MaxRows))
	}
	if m.sqlScroll > 0 {
		t += stDim.Render(fmt.Sprintf(" · ↓%d", m.sqlScroll))
	}
	return t
}

func (m model) sqlLines(w int) []string {
	h := max(0, m.sqlResultsH()-1)
	switch {
	case m.sqlRunning:
		return []string{stDim.Render("…")}
	case m.sqlRes == nil:
		lines := []string{stDim.Render("Results appear here. ↑/↓ browse query history, esc goes back to the processes.")}
		if c := m.db().Cfg(); c.Auth == "sql" && c.PasswordEnv != "" && os.Getenv(c.PasswordEnv) == "" {
			lines = append(lines, "", stYellow.Render(fmt.Sprintf("⚠ %s is not set — export it before starting bryter.", c.PasswordEnv)))
		}
		return lines
	case m.sqlRes.Err != nil:
		return strings.Split(ansi.Hardwrap(stRed.Render(m.sqlRes.Err.Error()), w, true), "\n")
	case len(m.sqlRes.Columns) == 0:
		return []string{stDim.Render("(no result set)")}
	}
	return renderTable(m.sqlRes.Columns, m.sqlRes.Rows, w, h, m.sqlScroll)
}

func renderTable(cols []string, rows [][]string, w, h, scroll int) []string {
	const maxColWidth = 40

	widths := make([]int, len(cols))
	for i, c := range cols {
		widths[i] = max(3, ansi.StringWidth(c))
	}
	for _, r := range rows {
		for i, c := range r {
			if i >= len(widths) {
				break
			}
			if cw := ansi.StringWidth(c); cw > widths[i] {
				widths[i] = min(cw, maxColWidth)
			}
		}
	}

	// Fit as many columns as the width allows.
	n, used := 0, 0
	for i, cw := range widths {
		need := cw
		if i > 0 {
			need += 2
		}
		if used+need > w {
			break
		}
		used += need
		n++
	}
	if n == 0 {
		n = 1
		widths[0] = w
	}
	more := n < len(cols)

	format := func(cells []string, st *lipgloss.Style) string {
		parts := make([]string, 0, n)
		for i := 0; i < n; i++ {
			c := ""
			if i < len(cells) {
				c = cells[i]
			}
			c = ansi.Truncate(c, widths[i], "…")
			c += strings.Repeat(" ", max(0, widths[i]-ansi.StringWidth(c)))
			if st != nil {
				c = st.Render(c)
			}
			parts = append(parts, c)
		}
		s := strings.Join(parts, "  ")
		if more {
			s += stDim.Render(" …")
		}
		return s
	}

	out := []string{format(cols, &stHeaderCell)}
	sep := make([]string, n)
	for i := range sep {
		sep[i] = strings.Repeat("─", widths[i])
	}
	out = append(out, stDim.Render(strings.Join(sep, "  ")))

	if scroll > len(rows) {
		scroll = len(rows)
	}
	end := min(len(rows), scroll+max(0, h-2))
	for _, r := range rows[scroll:end] {
		out = append(out, format(r, nil))
	}
	return out
}
