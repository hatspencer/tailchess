package guide

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

var (
	listRe   = regexp.MustCompile(`^( *)([-*+]|\d{1,9}[.)])(?: +(.*))?$`)
	alertRe  = regexp.MustCompile(`^\[!(\w+)\]\s*$`)
	bullets  = []string{"•", "◦", "▪"}
	maxDepth = 8
)

// Render turns Markdown into terminal text no wider than width columns (at least 20), styled
// with the ui styles: plain text, links printed after their label, when colour is off. Only
// the subset described in the package documentation is understood; anything else is
// rendered as a paragraph, never dropped.
func Render(md string, width int) string {
	if width < 20 {
		width = 20
	}
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.ReplaceAll(l, "\t", "    ")
	}
	var blocks []string
	for i := 0; i < len(lines); {
		block, next := renderBlock(lines, i, width)
		if block != "" {
			blocks = append(blocks, block)
		}
		i = next
	}
	if len(blocks) == 0 {
		return ""
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

func renderBlock(lines []string, i, width int) (string, int) {
	line := lines[i]
	trimmed := strings.TrimSpace(line)
	switch {
	case trimmed == "":
		return "", i + 1
	case strings.HasPrefix(trimmed, "<!--"):
		for j := i; j < len(lines); j++ {
			if strings.Contains(lines[j], "-->") {
				return "", j + 1
			}
		}
		return "", len(lines)
	case fenceOpen(trimmed) != "":
		body, lang, next := fenced(lines, i)
		if lang == "mermaid" {
			return strings.Join(mermaid(body), "\n"), next
		}
		return strings.Join(codeBlock(body, lang, width, "  "), "\n"), next
	case isRule(trimmed):
		return ui.StyleDim.Render(strings.Repeat("─", width)), i + 1
	}
	if level, text, ok := atx(line); ok {
		return renderHeading(level, text, width), i + 1
	}
	if isTableStart(lines, i) {
		return renderTable(lines, i, width)
	}
	if strings.HasPrefix(trimmed, ">") {
		return renderQuote(lines, i, width)
	}
	if listRe.MatchString(line) {
		return renderList(lines, i, width)
	}
	return renderParagraph(lines, i, width)
}

func fenceOpen(trimmed string) string {
	for _, c := range []string{"`", "~"} {
		if strings.HasPrefix(trimmed, c+c+c) {
			n := len(trimmed) - len(strings.TrimLeft(trimmed, c))
			if c == "`" && strings.Contains(trimmed[n:], "`") {
				return ""
			}
			return strings.Repeat(c, n)
		}
	}
	return ""
}

func fenced(lines []string, i int) ([]string, string, int) {
	trimmed := strings.TrimSpace(lines[i])
	fence := fenceOpen(trimmed)
	indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " "))
	lang := ""
	if f := strings.Fields(trimmed[len(fence):]); len(f) > 0 {
		lang = strings.ToLower(strings.Trim(f[0], "{}."))
	}
	var body []string
	j := i + 1
	for ; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		if strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "" {
			j++
			break
		}
		l := lines[j]
		if cut := min(indent, len(l)-len(strings.TrimLeft(l, " "))); cut > 0 {
			l = l[cut:]
		}
		body = append(body, l)
	}
	return body, lang, j
}

func codeBlock(body []string, lang string, width int, indent string) []string {
	var out []string
	if lang != "" {
		out = append(out, indent+ui.StyleDim.Render(lang))
	}
	bar := ui.StyleDim.Render("│")
	room := max(width-ansi.StringWidth(indent)-2, 10)
	for _, l := range body {
		l = strings.TrimRight(l, " ")
		if l == "" {
			out = append(out, indent+bar)
			continue
		}
		for _, piece := range strings.Split(ansi.Hardwrap(l, room, true), "\n") {
			out = append(out, indent+bar+" "+ui.StyleInfo.Render(piece))
		}
	}
	if len(body) == 0 {
		out = append(out, indent+bar)
	}
	return out
}

func atx(line string) (int, string, bool) {
	t := strings.TrimLeft(line, " ")
	if len(line)-len(t) > 3 || !strings.HasPrefix(t, "#") {
		return 0, "", false
	}
	level := len(t) - len(strings.TrimLeft(t, "#"))
	rest := t[level:]
	if level > 6 || (rest != "" && rest[0] != ' ') {
		return 0, "", false
	}
	rest = strings.TrimSpace(rest)
	if s := strings.TrimRight(rest, "#"); s == "" || strings.HasSuffix(s, " ") {
		rest = strings.TrimSpace(s)
	}
	return level, rest, true
}

func renderHeading(level int, text string, width int) string {
	t := plain(text)
	switch level {
	case 1:
		return ui.StyleAccentBold.Render(t) + "\n" + ui.StyleAccent.Render(strings.Repeat("━", width))
	case 2:
		return ui.StyleAccentBold.Render(t) + "\n" + ui.StyleDim.Render(strings.Repeat("─", width))
	case 3:
		return ui.StyleBold.Render(t)
	default:
		return ui.StyleInfo.Render(t)
	}
}

func isRule(trimmed string) bool {
	s := strings.ReplaceAll(trimmed, " ", "")
	if len(s) < 3 {
		return false
	}
	return strings.Trim(s, s[:1]) == "" && strings.ContainsAny(s[:1], "-*_")
}

func startsBlock(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || fenceOpen(trimmed) != "" || isRule(trimmed) || strings.HasPrefix(trimmed, ">") {
		return true
	}
	if _, _, ok := atx(line); ok {
		return true
	}
	return listRe.MatchString(line)
}

func renderParagraph(lines []string, i, width int) (string, int) {
	var b strings.Builder
	j := i
	for ; j < len(lines); j++ {
		if j > i && (startsBlock(lines[j]) || isTableStart(lines, j)) {
			break
		}
		b.WriteString(joinLine(lines[j]))
	}
	return strings.Join(wrapWords(inlineWords(b.String()), width, "", ""), "\n"), j
}

func joinLine(line string) string {
	brk := strings.HasSuffix(line, "  ") || strings.HasSuffix(strings.TrimRight(line, " "), `\`)
	t := strings.TrimSpace(line)
	if brk {
		return strings.TrimSuffix(t, `\`) + "\x00"
	}
	return t + " "
}

func renderQuote(lines []string, i, width int) (string, int) {
	var inner []string
	j := i
	for ; j < len(lines); j++ {
		t := strings.TrimSpace(lines[j])
		if strings.HasPrefix(t, ">") {
			t = strings.TrimPrefix(t, ">")
			inner = append(inner, strings.TrimPrefix(t, " "))
			continue
		}
		if t == "" || startsBlock(lines[j]) {
			break
		}
		inner = append(inner, t)
	}
	if len(inner) > 0 {
		if m := alertRe.FindStringSubmatch(strings.TrimSpace(inner[0])); m != nil {
			inner[0] = "**" + strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:]) + "**"
			if len(inner) > 1 && strings.TrimSpace(inner[1]) != "" {
				inner[0] += "  "
			}
		}
	}
	body := strings.TrimRight(Render(strings.Join(inner, "\n"), width-2), "\n")
	bar := ui.StyleDim.Render("│") + " "
	out := strings.Split(body, "\n")
	for k, l := range out {
		if l == "" {
			out[k] = ui.StyleDim.Render("│")
			continue
		}
		out[k] = bar + l
	}
	return strings.Join(out, "\n"), j
}

type item struct {
	depth  int
	marker string
	text   string
	code   []string
	lang   string
	isCode bool
}

func renderList(lines []string, i, width int) (string, int) {
	var items []item
	var stack []int
	j := i
	for j < len(lines) {
		line := lines[j]
		if strings.TrimSpace(line) == "" {
			k := j + 1
			for k < len(lines) && strings.TrimSpace(lines[k]) == "" {
				k++
			}
			if k < len(lines) && (listRe.MatchString(lines[k]) || indentOf(lines[k]) >= 2) {
				j = k
				continue
			}
			break
		}
		if m := listRe.FindStringSubmatch(line); m != nil {
			ind := len(m[1])
			for len(stack) > 0 && stack[len(stack)-1] > ind {
				stack = stack[:len(stack)-1]
			}
			if len(stack) == 0 || stack[len(stack)-1] < ind {
				stack = append(stack, ind)
			}
			depth := min(len(stack)-1, maxDepth)
			marker := bullets[depth%len(bullets)]
			if c := m[2][len(m[2])-1]; c == '.' || c == ')' {
				marker = m[2][:len(m[2])-1] + "."
			}
			text := m[3]
			switch {
			case strings.HasPrefix(text, "[ ] "):
				marker, text = "☐", text[4:]
			case strings.HasPrefix(text, "[x] "), strings.HasPrefix(text, "[X] "):
				marker, text = "☑", text[4:]
			}
			items = append(items, item{depth: depth, marker: marker, text: joinLine(text)})
			j++
			continue
		}
		if len(items) == 0 {
			break
		}
		t := strings.TrimSpace(line)
		if fenceOpen(t) != "" && indentOf(line) > 0 {
			body, lang, next := fenced(lines, j)
			items = append(items, item{depth: items[len(items)-1].depth, isCode: true, code: body, lang: lang})
			j = next
			continue
		}
		if indentOf(line) == 0 && startsBlock(line) {
			break
		}
		last := &items[len(items)-1]
		if last.isCode {
			break
		}
		last.text += joinLine(line)
		j++
	}
	var out []string
	for idx, it := range items {
		if it.isCode {
			hang := strings.Repeat("  ", it.depth) + "  "
			if idx > 0 && !items[idx-1].isCode {
				hang = strings.Repeat(" ", ansi.StringWidth(strings.Repeat("  ", it.depth)+items[idx-1].marker)+1)
			}
			out = append(out, codeBlock(it.code, it.lang, width, hang)...)
			continue
		}
		lead := strings.Repeat("  ", it.depth)
		first := lead + ui.StyleAccent.Render(it.marker) + " "
		rest := strings.Repeat(" ", ansi.StringWidth(lead+it.marker)+1)
		words := inlineWords(it.text)
		if len(words) == 0 {
			out = append(out, strings.TrimRight(first, " "))
			continue
		}
		out = append(out, wrapWords(words, width, first, rest)...)
	}
	return strings.Join(out, "\n"), j
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func isTableRow(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "|") && len(t) > 1
}

func isTableStart(lines []string, i int) bool {
	if i+1 >= len(lines) || !isTableRow(lines[i]) {
		return false
	}
	cells := splitRow(lines[i+1])
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		c = strings.TrimSpace(c)
		if c == "" || strings.Trim(c, ":-") != "" || !strings.Contains(c, "-") {
			return false
		}
	}
	return true
}

func splitRow(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	if strings.HasSuffix(t, "|") && !strings.HasSuffix(t, `\|`) {
		t = t[:len(t)-1]
	}
	var cells []string
	var b strings.Builder
	code := false
	for k := 0; k < len(t); k++ {
		c := t[k]
		switch {
		case c == '\\' && k+1 < len(t) && t[k+1] == '|':
			b.WriteByte('|')
			k++
		case c == '`':
			code = !code
			b.WriteByte(c)
		case c == '|' && !code:
			cells = append(cells, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	return append(cells, strings.TrimSpace(b.String()))
}

const (
	alignLeft = iota
	alignCenter
	alignRight
)

func renderTable(lines []string, i, width int) (string, int) {
	var aligns []int
	for _, c := range splitRow(lines[i+1]) {
		switch {
		case strings.HasPrefix(c, ":") && strings.HasSuffix(c, ":"):
			aligns = append(aligns, alignCenter)
		case strings.HasSuffix(c, ":"):
			aligns = append(aligns, alignRight)
		default:
			aligns = append(aligns, alignLeft)
		}
	}
	n := len(aligns)
	var rows [][][]string
	j := i
	for ; j < len(lines) && isTableRow(lines[j]); j++ {
		if j == i+1 {
			continue
		}
		cells := splitRow(lines[j])
		row := make([][]string, n)
		for k := 0; k < n && k < len(cells); k++ {
			row[k] = inlineWords(cells[k])
		}
		rows = append(rows, row)
	}
	widths := make([]int, n)
	for _, row := range rows {
		for k, cell := range row {
			widths[k] = max(widths[k], ansi.StringWidth(strings.Join(cell, " ")))
		}
	}
	total := func() int {
		t := 2 + 3*(n-1)
		for _, w := range widths {
			t += w
		}
		return t
	}
	for total() > width {
		wide := 0
		for k := range widths {
			if widths[k] > widths[wide] {
				wide = k
			}
		}
		if widths[wide] <= 6 {
			break
		}
		widths[wide]--
	}
	sep := " " + ui.StyleDim.Render("│") + " "
	var out []string
	for r, row := range rows {
		cells := make([][]string, n)
		height := 1
		for k, cell := range row {
			if len(cell) == 0 {
				continue
			}
			cells[k] = wrapWords(cell, widths[k], "", "")
			height = max(height, len(cells[k]))
		}
		for h := 0; h < height; h++ {
			parts := make([]string, n)
			for k := range cells {
				s := ""
				if h < len(cells[k]) {
					s = cells[k][h]
				}
				if r == 0 {
					s = ui.StyleBold.Render(ansi.Strip(s))
				}
				parts[k] = pad(s, widths[k], aligns[k])
			}
			out = append(out, strings.TrimRight("  "+strings.Join(parts, sep), " "))
		}
		if r == 0 {
			rule := make([]string, n)
			for k, w := range widths {
				rule[k] = strings.Repeat("─", w)
			}
			out = append(out, "  "+ui.StyleDim.Render(strings.Join(rule, "─┼─")))
		}
	}
	return strings.Join(out, "\n"), j
}

func pad(s string, width, align int) string {
	gap := width - ansi.StringWidth(s)
	if gap <= 0 {
		return s
	}
	switch align {
	case alignRight:
		return strings.Repeat(" ", gap) + s
	case alignCenter:
		return strings.Repeat(" ", gap/2) + s + strings.Repeat(" ", gap-gap/2)
	default:
		return s + strings.Repeat(" ", gap)
	}
}

func wrapWords(words []string, width int, first, rest string) []string {
	var out []string
	line, lw, empty := first, ansi.StringWidth(first), true
	for _, w := range words {
		if w == "\n" {
			out = append(out, strings.TrimRight(line, " "))
			line, lw, empty = rest, ansi.StringWidth(rest), true
			continue
		}
		ww := ansi.StringWidth(w)
		switch {
		case empty:
			line += w
			lw += ww
			empty = false
		case lw+1+ww > width:
			out = append(out, line)
			line, lw = rest+w, ansi.StringWidth(rest)+ww
		default:
			line += " " + w
			lw += 1 + ww
		}
	}
	if !empty {
		out = append(out, line)
	}
	return out
}
