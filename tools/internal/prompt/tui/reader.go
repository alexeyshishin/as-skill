package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	readerChrome   = 6
	splitChrome    = 7
	paneHead       = 2
	minPaneWidth   = 44
	maxReaderWidth = 100
	tabSpaces      = "    "
	fence          = "---"
	codeMargins    = 8
	docMargin      = 2
)

type reader struct {
	peek  prompt.Peek
	owner string
	src   string
	lines []string
	width int
	off   int
}

func (a *app) openReader(p prompt.Peek) {
	data, err := os.ReadFile(filepath.Clean(p.Path))
	if err != nil {
		a.cur.err = err.Error()

		return
	}

	a.cur.reader = &reader{peek: p, owner: a.cur.owner(), src: markdownSource(string(data))}
	a.layoutReader()
}

func (s *screen) owner() string {
	if domain, ok := strings.CutPrefix(s.id, "skills:"); ok {
		return domain
	}

	return s.opts[s.cursor].Label
}

func markdownSource(text string) string {
	text = ansi.Strip(strings.ReplaceAll(text, "\r\n", "\n"))
	text = strings.ReplaceAll(text, "\t", tabSpaces)

	rest, ok := strings.CutPrefix(text, fence+"\n")
	if !ok {
		return text
	}

	front, body, ok := strings.Cut(rest, "\n"+fence+"\n")
	if !ok {
		return text
	}

	return "~~~~yaml\n" + front + "\n~~~~\n" + body
}

func (a *app) markdown(src string, width int) []string {
	profile := a.th.renderer.ColorProfile()

	style := styles.NoTTYStyle
	if profile != termenv.Ascii {
		style = styles.LightStyle
		if a.th.renderer.HasDarkBackground() {
			style = styles.DarkStyle
		}
	}

	src = fitCode(src, width-codeMargins)
	out := src

	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(style), glamour.WithColorProfile(profile), glamour.WithWordWrap(width-docMargin),
	)
	if err == nil {
		if rendered, renderErr := r.Render(out); renderErr == nil {
			out = rendered
		}
	}

	lines := strings.Split(ansi.Wrap(out, width, ""), "\n")
	blank := func(l string) bool { return strings.TrimSpace(ansi.Strip(l)) == "" }

	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}

	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}

	return lines
}

func fitCode(src string, width int) string {
	var out []string

	inCode := false

	for _, line := range strings.Split(src, "\n") {
		mark := strings.TrimSpace(line)

		switch {
		case strings.HasPrefix(mark, "```"), strings.HasPrefix(mark, "~~~"):
			inCode = !inCode
		case inCode:
			out = append(out, hangingWrap(line, width)...)

			continue
		}

		out = append(out, line)
	}

	return strings.Join(out, "\n")
}

func hangingWrap(line string, width int) []string {
	body := strings.TrimLeft(line, " ")
	indent := len(line) - len(body)

	if ansi.StringWidth(line) <= width || indent >= width/2 {
		return []string{line}
	}

	pad := line[:indent]

	var out []string
	for _, part := range strings.Split(ansi.Wrap(body, width-indent, ""), "\n") {
		out = append(out, pad+part)
	}

	return out
}

type panes struct {
	left, mid, read int
}

func (a *app) panes() panes {
	s := a.cur
	total := a.width() - marginCols
	p := panes{left: a.compactWidth(false)}

	if len(s.peeks()) > 1 {
		p.mid = a.peekWidth()
		p.read = total - p.left - p.mid - gutterCols - gutterCols

		if p.read < minPaneWidth {
			p.left, p.read = 0, total-p.mid-gutterCols
		}

		return p
	}

	p.read = total - p.left - gutterCols

	return p
}

func (a *app) splitFits() bool { return a.panes().read >= minPaneWidth }

func (a *app) paneRows() int {
	if a.h <= 0 {
		return defaultRows
	}

	rows := a.h - (splitChrome + len(a.crumbs) + len(a.descLines()))
	if a.budgetWarning() != "" {
		rows--
	}

	return max(rows, minRows+paneHead)
}

func (a *app) readerRows() int {
	switch {
	case a.splitFits():
		return a.paneRows() - paneHead
	case a.h <= 0:
		return defaultRows
	}

	return max(a.h-readerChrome, minRows)
}

func (a *app) layoutReader() {
	r := a.cur.reader

	width := a.width() - marginCols
	if a.splitFits() {
		width = a.panes().read
	}

	width = max(min(width, maxReaderWidth), minDescWidth)
	if width != r.width {
		r.width, r.lines = width, a.markdown(r.src, width)
	}

	a.scrollReader(0)
}

func (a *app) scrollReader(delta int) {
	r := a.cur.reader
	r.off = max(min(r.off+delta, len(r.lines)-a.readerRows()), 0)
}

func (a *app) keyReader(k tea.KeyMsg) {
	page := a.readerRows()
	all := len(a.cur.reader.lines)

	switch k.String() {
	case "up", "k":
		a.scrollReader(-1)
	case "down", "j":
		a.scrollReader(1)
	case "pgup", "b":
		a.scrollReader(-page)
	case "pgdown", "f", " ":
		a.scrollReader(page)
	case "home", "g":
		a.scrollReader(-all)
	case "end", "G":
		a.scrollReader(all)
	case "esc", "backspace", "left", "h":
		a.cur.reader = nil
	case "q":
		a.finish(result{abort: true})
	}
}

func (a *app) readerTitle() string {
	th := &a.th
	r := a.cur.reader
	end := min(r.off+a.readerRows(), len(r.lines))
	pos := strconv.Itoa(min(r.off+1, end)) + "–" + strconv.Itoa(end) + "/" + strconv.Itoa(len(r.lines))

	return th.accent.Render("← ") + th.dim.Render(r.owner+" › "+r.peek.Group+"s › ") +
		th.bold.Render(r.peek.Name) + th.dim.Render(crumbSep+pos)
}

func (a *app) readerPage() []string {
	r := a.cur.reader

	return r.lines[r.off:min(r.off+a.readerRows(), len(r.lines))]
}

func (a *app) splitBody() []string {
	p := a.panes()
	pane := append([]string{ansi.Truncate(a.readerTitle(), p.read, "…"), ""}, a.readerPage()...)

	var cols []column
	if p.left > 0 {
		cols = append(cols, column{lines: a.compactList(p.left, false), width: p.left + len(margin), edge: a.th.rule})
	}

	if p.mid > 0 {
		dim := *a
		dim.th = a.th.dimmed()
		mid := column{lines: dim.peekLines(p.mid), width: p.mid, edge: a.th.rule}

		if len(cols) == 0 {
			for i := range mid.lines {
				mid.lines[i] = margin + mid.lines[i]
			}

			mid.width += len(margin)
		}

		cols = append(cols, mid)
	}

	cols = append(cols, column{lines: pane, width: p.read, edge: a.th.accent})

	return joinColumns(cols[0], cols[1:]...)
}

func (a *app) readerLines() []string {
	th := &a.th

	lines := []string{
		"",
		margin + a.readerTitle(),
		margin + th.dim.Render(shortHome(a.cur.reader.peek.Path)),
		margin + th.rule.Render(strings.Repeat("─", max(a.width()-marginCols, 0))),
		"",
	}

	return append(lines, a.readerPage()...)
}
