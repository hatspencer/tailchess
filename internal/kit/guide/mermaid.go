package guide

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"tailchess/internal/kit/ui"
)

const (
	// diagramNote heads a diagram printed as text. Run adds the pointer to the web guide when
	// there is one (webNote); a manual without one must not advertise a flag it lacks.
	diagramNote = "diagram, as text"
	fromCap     = 32
)

var (
	labeledEdgeRe = regexp.MustCompile(`^(<?)(?:--|==|-\.)\s*([^\s\-=.>|][^|]*?)\s*(-{2,}>|={2,}>|\.-+>|-{3,}|={3,}|\.-|-{2,}[ox]|={2,}[ox])`)
	edgeRe        = regexp.MustCompile(`^(<?)(-\.+-|-{2,}|={2,}|~{3,})([>ox]?)`)
	pipeLabelRe   = regexp.MustCompile(`^\|([^|]*)\|`)
	brRe          = regexp.MustCompile(`(?i)<br\s*/?>`)
	participantRe = regexp.MustCompile(`^(?:participant|actor)\s+(\S+)(?:\s+as\s+(.+))?$`)
	messageRe     = regexp.MustCompile(`^(.+?)\s*(<<-->>|<<->>|-->>|->>|-->|->|--x|-x|--\)|-\))\s*[+-]?\s*(.+?)\s*:\s*(.*)$`)
	noteRe        = regexp.MustCompile(`(?i)^note\s+(.+?)\s*:\s*(.*)$`)
	flowSkip      = []string{"subgraph", "end", "classdef", "class", "style", "linkstyle", "click", "direction"}
	seqBlocks     = []string{"loop", "alt", "else", "opt", "par", "and", "critical", "break", "rect"}
	seqSkip       = []string{"end", "autonumber", "activate", "deactivate", "box", "title"}
)

// webNote is diagramNote for a manual with a web guide, where the drawing can be seen.
func webNote(name string) string { return diagramNote + " (the drawing: " + name + " guide --web)" }

func mermaid(body []string) []string {
	out := []string{ui.StyleDim.Render(diagramNote)}
	var lines []string
	for _, l := range body {
		if k := strings.Index(l, "%%"); k >= 0 {
			l = l[:k]
		}
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	var text []string
	if len(lines) > 0 {
		switch kind := strings.ToLower(strings.Fields(lines[0])[0]); kind {
		case "flowchart", "graph":
			text = flowchart(lines[1:])
		case "sequencediagram":
			text = sequence(lines[1:])
		}
	}
	if len(text) == 0 {
		for _, l := range body {
			text = append(text, "  "+ui.StyleDim.Render(strings.TrimRight(l, " ")))
		}
	}
	return append(out, text...)
}

type edge struct {
	from, to, label, arrow string
}

type flow struct {
	labels map[string]string
	nodes  []string
	edges  []edge
	seen   map[edge]bool
	linked map[string]bool
}

func flowchart(lines []string) []string {
	f := &flow{labels: map[string]string{}, seen: map[edge]bool{}, linked: map[string]bool{}}
	for _, l := range lines {
		for _, stmt := range strings.Split(l, ";") {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" || hasKeyword(stmt, flowSkip) {
				continue
			}
			f.statement(stmt)
		}
	}
	name := func(id string) string {
		if l := f.labels[id]; l != "" {
			return l
		}
		return id
	}
	width := 0
	for _, e := range f.edges {
		width = max(width, min(ansi.StringWidth(name(e.from)), fromCap))
	}
	var out []string
	for _, e := range f.edges {
		line := "  " + pad(ui.StyleBold.Render(name(e.from)), width, alignLeft) + "  " + ui.StyleAccent.Render(e.arrow) + "  " + ui.StyleBold.Render(name(e.to))
		if e.label != "" {
			line += "  " + ui.StyleDim.Render("("+e.label+")")
		}
		out = append(out, line)
	}
	for _, id := range f.nodes {
		if !f.linked[id] {
			out = append(out, "  "+ui.StyleBold.Render(name(id)))
		}
	}
	return out
}

func hasKeyword(stmt string, words []string) bool {
	first := strings.ToLower(strings.Fields(stmt)[0])
	for _, w := range words {
		if first == w {
			return true
		}
	}
	return false
}

func (f *flow) statement(s string) {
	p := 0
	left := f.group(s, &p)
	if len(left) == 0 {
		return
	}
	for {
		p = skipSpace(s, p)
		arrow, label, ok := parseEdge(s, &p)
		if !ok {
			return
		}
		p = skipSpace(s, p)
		right := f.group(s, &p)
		if len(right) == 0 {
			return
		}
		if arrow != "" {
			for _, a := range left {
				for _, b := range right {
					f.add(edge{from: a, to: b, label: label, arrow: arrow})
				}
			}
		}
		left = right
	}
}

func (f *flow) add(e edge) {
	f.linked[e.from], f.linked[e.to] = true, true
	if f.seen[e] {
		return
	}
	f.seen[e] = true
	f.edges = append(f.edges, e)
}

func (f *flow) group(s string, p *int) []string {
	var ids []string
	for {
		*p = skipSpace(s, *p)
		id := f.node(s, p)
		if id == "" {
			return ids
		}
		ids = append(ids, id)
		q := skipSpace(s, *p)
		if q < len(s) && s[q] == '&' {
			*p = q + 1
			continue
		}
		return ids
	}
}

func (f *flow) node(s string, p *int) string {
	start := *p
	for *p < len(s) {
		r := rune(s[*p])
		if r < 0x80 && !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		*p++
	}
	id := s[start:*p]
	if id == "" {
		return ""
	}
	if _, ok := f.labels[id]; !ok {
		f.labels[id] = ""
		f.nodes = append(f.nodes, id)
	}
	if *p < len(s) && strings.IndexByte("[({>", s[*p]) >= 0 {
		end := shapeEnd(s, *p)
		if end < 0 {
			end = len(s)
		}
		if label := cleanLabel(s[*p:end]); label != "" && f.labels[id] == "" {
			f.labels[id] = label
		}
		*p = end
	}
	if strings.HasPrefix(s[*p:], ":::") {
		*p += 3
		for *p < len(s) && s[*p] != ' ' && s[*p] != '-' && s[*p] != '=' && s[*p] != '&' {
			*p++
		}
	}
	return id
}

func shapeEnd(s string, at int) int {
	if s[at] == '>' {
		if k := strings.IndexByte(s[at:], ']'); k >= 0 {
			return at + k + 1
		}
		return -1
	}
	depth, quoted := 0, false
	for k := at; k < len(s); k++ {
		c := s[k]
		switch {
		case c == '"':
			quoted = !quoted
		case quoted:
		case strings.IndexByte("[({", c) >= 0:
			depth++
		case strings.IndexByte("])}", c) >= 0:
			depth--
			if depth == 0 {
				return k + 1
			}
		}
	}
	return -1
}

func cleanLabel(s string) string {
	s = strings.Trim(s, "[](){}<>/\\ ")
	s = strings.Trim(s, `"`)
	s = brRe.ReplaceAllString(s, " ")
	s = strings.NewReplacer("**", "", "`", "").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func parseEdge(s string, p *int) (string, string, bool) {
	rest := s[*p:]
	if m := labeledEdgeRe.FindStringSubmatch(rest); m != nil {
		*p += len(m[0])
		return arrowOf(m[1], m[3]), strings.TrimSpace(m[2]), true
	}
	m := edgeRe.FindStringSubmatch(rest)
	if m == nil {
		return "", "", false
	}
	*p += len(m[0])
	arrow := arrowOf(m[1], m[2]+m[3])
	if strings.HasPrefix(m[2], "~") {
		arrow = ""
	}
	label := ""
	q := skipSpace(s, *p)
	if lm := pipeLabelRe.FindStringSubmatch(s[q:]); lm != nil {
		label = cleanLabel(lm[1])
		*p = q + len(lm[0])
	}
	return arrow, label, true
}

func arrowOf(back, tail string) string {
	head := strings.HasSuffix(tail, ">") || strings.HasSuffix(tail, "x") || strings.HasSuffix(tail, "o")
	switch {
	case back != "" && head:
		return "<->"
	case head:
		return "->"
	default:
		return "--"
	}
}

func skipSpace(s string, p int) int {
	for p < len(s) && (s[p] == ' ' || s[p] == '\t') {
		p++
	}
	return p
}

func sequence(lines []string) []string {
	alias := map[string]string{}
	name := func(id string) string {
		if a := alias[id]; a != "" {
			return a
		}
		return id
	}
	var out []string
	for _, l := range lines {
		if m := participantRe.FindStringSubmatch(l); m != nil {
			if m[2] != "" {
				alias[m[1]] = strings.TrimSpace(m[2])
			}
			continue
		}
		if m := noteRe.FindStringSubmatch(l); m != nil {
			out = append(out, "  "+ui.StyleDim.Render("note "+m[1]+": "+m[2]))
			continue
		}
		if m := messageRe.FindStringSubmatch(l); m != nil {
			out = append(out, "  "+ui.StyleBold.Render(name(strings.TrimSpace(m[1])))+" "+ui.StyleAccent.Render("->")+" "+
				ui.StyleBold.Render(name(m[3]))+": "+brRe.ReplaceAllString(m[4], " "))
			continue
		}
		switch {
		case hasKeyword(l, seqSkip):
		case hasKeyword(l, seqBlocks):
			out = append(out, "  "+ui.StyleDim.Render(l))
		}
	}
	return out
}
