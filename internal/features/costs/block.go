package costs

import (
	"bytes"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// KindBlock is the node kind of BlockNode.
var KindBlock = ast.NewNodeKind("CostsBlock")

// BlockNode is a fenced costs block; Line is the 1-based line of its opening fence.
type BlockNode struct {
	ast.BaseBlock
	Body string
	Line int
}

func (n *BlockNode) Kind() ast.NodeKind { return KindBlock }

func (n *BlockNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Body": n.Body}, nil)
}

type blockTransformer struct{}

func (blockTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	source := reader.Source()
	var found []*ast.FencedCodeBlock
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if fcb, ok := n.(*ast.FencedCodeBlock); ok && entering && isCostsFence(fcb, source) {
			found = append(found, fcb)
		}
		return ast.WalkContinue, nil
	})
	for _, fcb := range found {
		var body bytes.Buffer
		lines := fcb.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			body.Write(seg.Value(source))
		}
		n := &BlockNode{
			Body: body.String(),
			Line: 1 + bytes.Count(source[:min(fcb.Info.Segment.Start, len(source))], []byte{'\n'}),
		}
		fcb.Parent().ReplaceChild(fcb.Parent(), fcb, n)
	}
}

func isCostsFence(fcb *ast.FencedCodeBlock, source []byte) bool {
	return fcb.Info != nil && string(bytes.TrimSpace(fcb.Info.Segment.Value(source))) == Name
}

// cell is one table cell; num cells are right-aligned figures.
type cell struct {
	text string
	num  bool
}

func txt(s string) cell     { return cell{text: s} }
func money(m Money) cell    { return cell{text: m.String(), num: true} }
func count(n int) cell      { return cell{text: strconv.Itoa(n), num: true} }
func head(s string) cell    { return txt(s) }
func numHead(s string) cell { return cell{text: s, num: true} }

func rangeCells(r Range) []cell {
	return []cell{money(r.Low), money(r.Expected), money(r.High)}
}

func row(name string, cells ...cell) []cell {
	return append([]cell{txt(name)}, cells...)
}

type table struct {
	head []cell
	rows [][]cell
}

// tableKind builds one kind of table; options lists the keys it accepts.
type tableKind struct {
	options []string
	build   func(d *Data, opts map[string]string) (table, error)
}

// tableKinds is the one place table kinds are registered.
var tableKinds = map[string]tableKind{
	"categories": {build: buildCategories},
	"items":      {options: []string{"category", "level", "source", "basis"}, build: buildItems},
	"reserve":    {build: buildReserve},
	"goals":      {build: buildGoals},
	"adds":       {build: buildAdds},
	"level":      {options: []string{"id"}, build: buildLevel},
}

func buildCategories(d *Data, _ map[string]string) (table, error) {
	t, err := d.Totals()
	if err != nil {
		return table{}, err
	}
	tb := table{head: []cell{head("Category"), numHead("Low"), numHead("Expected"), numHead("High")}}
	for _, c := range t.Categories {
		tb.rows = append(tb.rows, row(c.Name, rangeCells(c.Range)...))
	}
	tb.rows = append(tb.rows,
		row("Startup subtotal", rangeCells(t.Startup)...),
		row("Cash reserve", rangeCells(t.Reserve)...),
		row("Total to raise", rangeCells(t.Total)...),
	)
	for _, l := range t.Levels {
		if l.SelfFunded {
			tb.rows = append(tb.rows, row(l.Name+" (self-funded)", rangeCells(l.Goal)...))
		}
	}
	return tb, nil
}

func buildItems(d *Data, opts map[string]string) (table, error) {
	catID, hasCat := opts["category"]
	if hasCat {
		if _, ok := d.Category(catID); !ok {
			return table{}, fmt.Errorf("unknown category %q", catID)
		}
	}
	levelID, hasLevel := opts["level"]
	if hasLevel {
		if _, _, ok := d.Level(levelID); !ok {
			return table{}, fmt.Errorf("unknown level %q", levelID)
		}
	}
	showSource, err := boolOption(opts, "source")
	if err != nil {
		return table{}, err
	}
	showBasis, err := boolOption(opts, "basis")
	if err != nil {
		return table{}, err
	}
	tb := table{head: []cell{head("Item"), numHead("Low"), numHead("Expected"), numHead("High"), head("Status")}}
	if showBasis {
		tb.head = append(tb.head, head("Basis"))
	}
	if showSource {
		tb.head = append(tb.head, head("Source"))
	}
	for _, c := range d.Categories {
		if hasCat && c.ID != catID {
			continue
		}
		for _, it := range d.Items {
			if it.Category != c.ID || (hasLevel && it.Level != levelID) || (!hasLevel && d.selfFundedLevel(it.Level)) {
				continue
			}
			status := it.Status
			if it.OwnerInput {
				status += " (owner input needed)"
			}
			r := append(row(it.Name, rangeCells(itemRange(it))...), txt(status))
			if showBasis {
				r = append(r, txt(basisText(it)))
			}
			if showSource {
				r = append(r, txt(it.Source))
			}
			tb.rows = append(tb.rows, r)
		}
	}
	return tb, nil
}

func boolOption(opts map[string]string, key string) (bool, error) {
	switch opts[key] {
	case "":
		if _, ok := opts[key]; ok {
			return false, fmt.Errorf("%s must be true or false", key)
		}
		return false, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s must be true or false", key)
}

// basisText describes how an item's amount is built from its lines.
func basisText(it Item) string {
	parts := make([]string, 0, len(it.Resolved))
	for _, ln := range it.Resolved {
		s := ""
		if ln.Label != "" {
			s = ln.Label + ": "
		}
		s += joinMembers(ln.Quantity, formatQuantity) + " x " + joinMembers(ln.UnitPrice, formatDollars)
		if ln.Divisor > 1 {
			s += " ÷ " + strconv.Itoa(ln.Divisor)
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

func joinMembers(v [memberCount]*big.Rat, format func(*big.Rat) string) string {
	if v[Low].Cmp(v[Expected]) == 0 && v[Expected].Cmp(v[High]) == 0 {
		return format(v[Low])
	}
	return format(v[Low]) + " / " + format(v[Expected]) + " / " + format(v[High])
}

// formatQuantity shows up to four decimals, trailing zeros removed.
func formatQuantity(r *big.Rat) string {
	whole, frac, _ := strings.Cut(r.FloatString(4), ".")
	frac = strings.TrimRight(frac, "0")
	whole = groupThousands(whole)
	if frac == "" {
		return whole
	}
	return whole + "." + frac
}

// formatDollars shows no decimals when whole, else two to four.
func formatDollars(r *big.Rat) string {
	whole, frac, _ := strings.Cut(r.FloatString(4), ".")
	frac = strings.TrimRight(frac, "0")
	if frac == "" {
		return "$" + groupThousands(whole)
	}
	return "$" + groupThousands(whole) + "." + frac + strings.Repeat("0", max(0, 2-len(frac)))
}

func groupThousands(digits string) string {
	var b strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func monthsCell(m ReserveMonths) cell {
	if m.Low == m.Expected && m.Expected == m.High {
		return count(m.Low)
	}
	return cell{text: fmt.Sprintf("%d / %d / %d", m.Low, m.Expected, m.High), num: true}
}

func buildReserve(d *Data, _ map[string]string) (table, error) {
	t, err := d.Totals()
	if err != nil {
		return table{}, err
	}
	tb := table{head: []cell{head("Item"), head("Level"), numHead("Reserve months"), numHead("Low"), numHead("Expected"), numHead("High")}}
	for _, it := range d.Monthly {
		if d.selfFundedLevel(it.Level) {
			continue
		}
		levelName := it.Level
		if l, _, ok := d.Level(it.Level); ok {
			levelName = l.Name
		}
		tb.rows = append(tb.rows, row(it.Name, append([]cell{txt(levelName), monthsCell(d.ItemReserveMonths(it))}, rangeCells(itemRange(it))...)...))
	}
	tb.rows = append(tb.rows,
		row("Monthly total", append([]cell{txt(""), txt("")}, rangeCells(t.Monthly)...)...),
		row("Reserve", append([]cell{txt(""), txt("")}, rangeCells(t.Reserve)...)...),
	)
	return tb, nil
}

func buildLevelRanges(d *Data, pick func(LevelTotal) Range) (table, error) {
	t, err := d.Totals()
	if err != nil {
		return table{}, err
	}
	tb := table{head: []cell{head("Level"), numHead("Low"), numHead("Expected"), numHead("High")}}
	for _, l := range t.Levels {
		if l.SelfFunded {
			continue
		}
		tb.rows = append(tb.rows, row(l.Name, rangeCells(pick(l))...))
	}
	return tb, nil
}

func buildGoals(d *Data, _ map[string]string) (table, error) {
	return buildLevelRanges(d, func(l LevelTotal) Range { return l.Goal })
}

func buildAdds(d *Data, _ map[string]string) (table, error) {
	return buildLevelRanges(d, func(l LevelTotal) Range { return l.Adds })
}

func buildLevel(d *Data, opts map[string]string) (table, error) {
	id, ok := opts["id"]
	if !ok {
		return table{}, fmt.Errorf("missing option \"id\" for level")
	}
	if _, _, ok := d.Level(id); !ok {
		return table{}, fmt.Errorf("unknown level %q", id)
	}
	t, err := d.Totals()
	if err != nil {
		return table{}, err
	}
	idx := slices.IndexFunc(t.Levels, func(l LevelTotal) bool { return l.ID == id })
	if idx < 0 {
		return table{}, fmt.Errorf("unknown level %q", id)
	}
	lt := t.Levels[idx]
	added := lt.Reserve
	if idx > 0 && !lt.SelfFunded {
		if added, err = lt.Reserve.Sub(t.Levels[idx-1].Reserve); err != nil {
			return table{}, err
		}
	}
	tb := table{head: []cell{head("Item"), numHead("Low"), numHead("Expected"), numHead("High"), head("Status")}}
	for _, c := range d.Categories {
		for _, it := range d.Items {
			if it.Category != c.ID || it.Level != id {
				continue
			}
			status := it.Status
			if it.OwnerInput {
				status += " (owner input needed)"
			}
			tb.rows = append(tb.rows, append(row(it.Name, rangeCells(itemRange(it))...), txt(status)))
		}
	}
	total := func(name string, r Range) []cell {
		return append(row(name, rangeCells(r)...), txt(""))
	}
	if lt.SelfFunded {
		tb.rows = append(tb.rows,
			total("Items subtotal", lt.Items),
			total("Monthly costs (per month)", lt.Monthly),
			total("Reserve", lt.Reserve),
			total("Total (self-funded)", lt.Goal),
		)
		return tb, nil
	}
	tb.rows = append(tb.rows,
		total("Items subtotal", lt.Items),
		total("Added reserve", added),
		total("Adds", lt.Adds),
		total("Goal", lt.Goal),
	)
	return tb, nil
}

// parseBlock splits a block body into its table kind and options.
func parseBlock(body string) (string, tableKind, map[string]string, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", tableKind{}, nil, fmt.Errorf("empty block")
	}
	if strings.ContainsAny(body, "\r\n") {
		return "", tableKind{}, nil, fmt.Errorf("expected one line, got more")
	}
	fields := strings.Fields(body)
	kind, ok := tableKinds[fields[0]]
	if !ok {
		return "", tableKind{}, nil, fmt.Errorf("unknown table %q", fields[0])
	}
	opts := map[string]string{}
	for _, f := range fields[1:] {
		k, v, ok := strings.Cut(f, "=")
		if !ok || k == "" {
			return "", tableKind{}, nil, fmt.Errorf("bad option %q", f)
		}
		if !slices.Contains(kind.options, k) {
			return "", tableKind{}, nil, fmt.Errorf("unknown option %q for %s", k, fields[0])
		}
		opts[k] = v
	}
	return fields[0], kind, opts, nil
}

func (r nodeRenderer) renderBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*BlockNode)
	_, kind, opts, err := parseBlock(n.Body)
	var tb table
	if err == nil {
		tb, err = kind.build(r.data, opts)
	}
	if err != nil {
		return ast.WalkStop, fmt.Errorf("line %d: costs block: %w", n.Line, err)
	}
	writeTable(w, tb)
	return ast.WalkSkipChildren, nil
}

func writeTable(w util.BufWriter, tb table) {
	_, _ = w.WriteString("<table class=\"costs-table\">\n<thead>\n<tr>")
	for _, c := range tb.head {
		writeCell(w, "th", c)
	}
	_, _ = w.WriteString("</tr>\n</thead>\n<tbody>\n")
	for _, r := range tb.rows {
		_, _ = w.WriteString("<tr>")
		for _, c := range r {
			writeCell(w, "td", c)
		}
		_, _ = w.WriteString("</tr>\n")
	}
	_, _ = w.WriteString("</tbody>\n</table>\n")
}

func writeCell(w util.BufWriter, tag string, c cell) {
	_, _ = w.WriteString("<" + tag)
	if c.num {
		_, _ = w.WriteString(` class="num"`)
	}
	_, _ = w.WriteString(">")
	_, _ = w.Write(util.EscapeHTML([]byte(c.text)))
	_, _ = w.WriteString("</" + tag + ">")
}

// Styles right-aligns figures in costs tables.
func (configured) Styles() string {
	return ".costs-table .num { text-align: right; font-variant-numeric: tabular-nums; }\n"
}

func (configured) HeadHTML() string { return "" }

func (configured) Scripts() string { return "" }

// selfFundedLevel reports whether id names a self-funded level.
func (d *Data) selfFundedLevel(id string) bool {
	l, _, ok := d.Level(id)
	return ok && l.SelfFunded
}
