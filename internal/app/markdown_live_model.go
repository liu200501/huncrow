package app

import (
	"fmt"
	"strings"

	mdpkg "github.com/Licoy/huncrow/internal/markdown"
)

// liveBlockKind identifies the structural block a flattened line belongs to.
// The live preview renders the whole document as one continuous rich surface:
// there are no per-block cards, no "enter editing" step and no raw fallback.
type liveBlockKind uint8

const (
	lvBlockPara liveBlockKind = iota
	lvBlockHeading
	lvBlockQuote
	lvBlockList
	lvBlockCode
	lvBlockRule
	lvBlockTable
)

type liveLineKind uint8

const (
	lvPlain liveLineKind = iota
	lvBullet
	lvNumbered
	lvTask
)

type liveRunStyle struct {
	Bold   bool
	Italic bool
	Strike bool
	Code   bool
	Image  bool
	Link   string
	Title  string
}

type liveRun struct {
	Text  string
	Style liveRunStyle
}

// liveLine is one visual line in the flattened whole-document model. Block
// structure is carried on the line so caret/selection and formatting can act
// on the current block without a nested tree walk.
type liveLine struct {
	Block   liveBlockKind
	Kind    liveLineKind
	Level   int // heading level
	Depth   int // list nesting depth
	Lang    string
	Number  int
	Checked bool
	Runs    []liveRun

	// QuoteDepth is the block-quote nesting level for this line (0 = outside
	// any quote). Every line type carries it so quoted lists/code/headings
	// keep their ">" prefix on serialization.
	QuoteDepth int
	// Item marks the first line of a list item (the line carrying its marker).
	// Contin marks a continuation line of the preceding item.
	Item   bool
	Contin bool
	// ParaBreak marks the first line of a second paragraph inside a list item;
	// the serializer inserts a blank line before it.
	ParaBreak bool
	// BlockID groups the lines that belong to one logical Markdown block;
	// groups are separated by a blank line on serialization.
	BlockID int
	// TableIdx indexes Tables for a lvBlockTable marker line.
	TableIdx int
}

// liveTable preserves a parsed Markdown table so it can be serialized back
// without exposing its pipe syntax on the rendered surface.
type liveTable struct {
	Header [][]liveRun
	Rows   [][][]liveRun
}

type liveRichDoc struct {
	Lines   []liveLine
	Tables  []liveTable
	TableOf []int // line index -> Tables index; -1 when the line is not a table
}

func (d liveRichDoc) clone() liveRichDoc {
	out := d
	out.Lines = make([]liveLine, len(d.Lines))
	for i, line := range d.Lines {
		out.Lines[i] = line
		out.Lines[i].Runs = append([]liveRun(nil), line.Runs...)
	}
	out.Tables = make([]liveTable, len(d.Tables))
	for i, t := range d.Tables {
		out.Tables[i] = cloneTable(t)
	}
	out.TableOf = append([]int(nil), d.TableOf...)
	return out
}

func cloneTable(t liveTable) liveTable {
	c := liveTable{
		Header: make([][]liveRun, len(t.Header)),
		Rows:   make([][][]liveRun, len(t.Rows)),
	}
	for i, row := range t.Header {
		c.Header[i] = cloneRuns(row)
	}
	for i, row := range t.Rows {
		c.Rows[i] = make([][]liveRun, len(row))
		for j, cell := range row {
			c.Rows[i][j] = cloneRuns(cell)
		}
	}
	return c
}

func cloneRuns(runs []liveRun) []liveRun {
	out := make([]liveRun, len(runs))
	for i, r := range runs {
		out[i] = r
	}
	return out
}

func (d liveRichDoc) lineRunes(i int) []rune {
	if i < 0 || i >= len(d.Lines) {
		return nil
	}
	var b strings.Builder
	for _, r := range d.Lines[i].Runs {
		b.WriteString(r.Text)
	}
	return []rune(b.String())
}

func (d liveRichDoc) lineText(i int) string {
	return string(d.lineRunes(i))
}

func (d liveRichDoc) plainText() string {
	var b strings.Builder
	for i := range d.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(d.lineText(i))
	}
	return b.String()
}

func (d liveRichDoc) clampPos(p livePos) livePos {
	if len(d.Lines) == 0 {
		return livePos{}
	}
	if p.Line < 0 {
		p.Line = 0
		p.Col = 0
	}
	if p.Line >= len(d.Lines) {
		p.Line = len(d.Lines) - 1
		p.Col = len(d.lineRunes(p.Line))
	}
	n := len(d.lineRunes(p.Line))
	if p.Col < 0 {
		p.Col = 0
	}
	if p.Col > n {
		p.Col = n
	}
	return p
}

func utf16LenRunes(rs []rune) int {
	n := 0
	for _, r := range rs {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func utf16LenString(s string) int {
	return utf16LenRunes([]rune(s))
}

// utf16Offset maps a (line, rune column) position to an offset in the visible
// text (lines joined by newlines), counting UTF-16 code units.
func (d liveRichDoc) utf16Offset(p livePos) int {
	p = d.clampPos(p)
	off := 0
	for i := 0; i < p.Line; i++ {
		off += utf16LenRunes(d.lineRunes(i)) + 1
	}
	rs := d.lineRunes(p.Line)
	off += utf16LenRunes(rs[:p.Col])
	return off
}

func (d liveRichDoc) posAtUTF16(off int) livePos {
	if len(d.Lines) == 0 {
		return livePos{}
	}
	if off < 0 {
		off = 0
	}
	start := 0
	for i := range d.Lines {
		rs := d.lineRunes(i)
		lineLen := utf16LenRunes(rs)
		if off <= start+lineLen {
			col := 0
			cur := start
			for col < len(rs) && cur < off {
				step := 1
				if rs[col] > 0xFFFF {
					step = 2
				}
				if cur+step > off {
					break
				}
				cur += step
				col++
			}
			return livePos{Line: i, Col: col}
		}
		if i == len(d.Lines)-1 {
			return livePos{Line: i, Col: len(rs)}
		}
		start += lineLen + 1
	}
	last := len(d.Lines) - 1
	return livePos{Line: last, Col: len(d.lineRunes(last))}
}

func (d liveRichDoc) visibleText() string {
	var b strings.Builder
	for i := range d.Lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(d.lineText(i))
	}
	return b.String()
}

// appendRun adds text to runs, merging with a preceding run of the same style.
func appendRun(runs []liveRun, text string, style liveRunStyle) []liveRun {
	if text == "" {
		return runs
	}
	if n := len(runs); n > 0 && runs[n-1].Style == style {
		runs[n-1].Text += text
		return runs
	}
	return append(runs, liveRun{Text: text, Style: style})
}

func runsFromText(text string, style liveRunStyle) []liveRun {
	if text == "" {
		return nil
	}
	return []liveRun{{Text: text, Style: style}}
}

func runeCountRuns(runs []liveRun) int {
	n := 0
	for _, r := range runs {
		n += len([]rune(r.Text))
	}
	return n
}

func splitRunsAt(runs []liveRun, col int) ([]liveRun, []liveRun) {
	if col <= 0 {
		return nil, append([]liveRun(nil), runs...)
	}
	var left, right []liveRun
	remain := col
	for _, r := range runs {
		if remain <= 0 {
			right = appendRun(right, r.Text, r.Style)
			continue
		}
		rs := []rune(r.Text)
		if len(rs) <= remain {
			left = appendRun(left, r.Text, r.Style)
			remain -= len(rs)
			continue
		}
		left = appendRun(left, string(rs[:remain]), r.Style)
		right = appendRun(right, string(rs[remain:]), r.Style)
		remain = 0
	}
	return left, right
}

func splitLineAt(line *liveLine, cols ...int) {
	for i := 1; i < len(cols); i++ {
		for j := i; j > 0 && cols[j] < cols[j-1]; j-- {
			cols[j], cols[j-1] = cols[j-1], cols[j]
		}
	}
	for i := len(cols) - 1; i >= 0; i-- {
		col := cols[i]
		if col <= 0 || col >= runeCountRuns(line.Runs) {
			continue
		}
		left, right := splitRunsAt(line.Runs, col)
		line.Runs = append(left, right...)
	}
}

func replaceRunsRange(line *liveLine, start, end int, replaceWith func(st liveRunStyle) liveRunStyle) {
	splitLineAt(line, start, end)
	pos := 0
	for i := range line.Runs {
		n := len([]rune(line.Runs[i].Text))
		if pos >= start && pos+n <= end && end > start {
			line.Runs[i].Style = replaceWith(line.Runs[i].Style)
		}
		pos += n
	}
}

func joinRuns(parts ...[]liveRun) []liveRun {
	var out []liveRun
	for _, part := range parts {
		for _, r := range part {
			out = appendRun(out, r.Text, r.Style)
		}
	}
	return out
}

func styleAtRuns(runs []liveRun, col int) liveRunStyle {
	if len(runs) == 0 {
		return liveRunStyle{}
	}
	pos := 0
	var last liveRunStyle
	found := false
	for _, r := range runs {
		n := len([]rune(r.Text))
		if n == 0 {
			continue
		}
		if col <= pos+n {
			if col == pos && !found {
				return r.Style
			}
			last = r.Style
			found = true
			return last
		}
		pos += n
		last = r.Style
		found = true
	}
	if found {
		return last
	}
	return runs[0].Style
}

// parsedRuns converts Huncrow's Markdown inline AST into rich runs.
func parsedRuns(inlines []mdpkg.Inline, inherited liveRunStyle) []liveRun {
	var runs []liveRun
	for _, in := range inlines {
		style := inherited
		switch in.Kind {
		case mdpkg.InlineText:
			runs = appendRun(runs, in.Text, style)
		case mdpkg.InlineLineBreak:
			runs = appendRun(runs, "\n", style)
		case mdpkg.InlineStrong:
			style.Bold = true
			runs = append(runs, parsedRuns(in.Children, style)...)
		case mdpkg.InlineEmphasis:
			style.Italic = true
			runs = append(runs, parsedRuns(in.Children, style)...)
		case mdpkg.InlineStrike:
			style.Strike = true
			runs = append(runs, parsedRuns(in.Children, style)...)
		case mdpkg.InlineCode:
			style.Code = true
			runs = appendRun(runs, in.Text, style)
		case mdpkg.InlineLink:
			style.Link = in.URL
			style.Title = in.Title
			runs = append(runs, parsedRuns(in.Children, style)...)
		case mdpkg.InlineImage:
			style.Image = true
			style.Link = in.URL
			style.Title = in.Title
			runs = appendRun(runs, in.Text, style)
		}
	}
	return runs
}

func splitRunsLines(runs []liveRun, kind liveLineKind) []liveLine {
	var lines []liveLine
	cur := liveLine{Kind: kind}
	for _, r := range runs {
		parts := strings.Split(r.Text, "\n")
		for i, part := range parts {
			if i > 0 {
				lines = append(lines, cur)
				cur = liveLine{Kind: kind}
			}
			cur.Runs = appendRun(cur.Runs, part, r.Style)
		}
	}
	lines = append(lines, cur)
	return lines
}

// parseLiveDoc converts the whole Markdown source into a continuous rich
// document. Every legal block maps to a structural line; there is no raw
// fallback that would leave Markdown markers visible.
func parseLiveDoc(src string) liveRichDoc {
	parsed := mdpkg.Parse(src)
	doc := liveRichDoc{}
	for _, b := range parsed.Blocks {
		doc.convertBlock(b, 0, 0, listContext{}, doc.newBlockID())
	}
	if len(doc.Lines) == 0 {
		doc.Lines = []liveLine{{Block: lvBlockPara}}
		doc.TableOf = append(doc.TableOf, -1)
	}
	return doc
}

// parseLiveRichDoc keeps the historical name used across the live editor code.
func parseLiveRichDoc(src string) liveRichDoc { return parseLiveDoc(src) }

type listContext struct {
	Kind    liveLineKind
	Depth   int
	Ordered bool
	Number  int
	Checked bool
}

func (ctx listContext) active() bool { return ctx.Kind != lvPlain }

func (d *liveRichDoc) convertBlock(b mdpkg.Block, qd, depth int, ctx listContext, bid int) {
	switch b.Kind {
	case mdpkg.BlockHeading:
		runs := parsedRuns(b.Inlines, liveRunStyle{})
		lines := splitRunsLines(runs, lvPlain)
		for _, ln := range lines {
			ln.Block = lvBlockHeading
			ln.Level = headingLevel(b.Level)
			ln.QuoteDepth = qd
			ln.BlockID = bid
			d.appendLine(ln)
		}
	case mdpkg.BlockParagraph:
		lines := splitRunsLines(parsedRuns(b.Inlines, liveRunStyle{}), lvPlain)
		for li, ln := range lines {
			ln.Block = lvBlockPara
			if qd > 0 && !ctx.active() {
				ln.Block = lvBlockQuote
			}
			ln.QuoteDepth = qd
			ln.BlockID = bid
			if ctx.active() {
				ln.Kind = ctx.Kind
				ln.Depth = ctx.Depth
				ln.Number = ctx.Number
				ln.Checked = ctx.Kind == lvTask && ctx.Checked
				if li == 0 {
					ln.Item = true
				} else {
					ln.Item = false
					ln.Contin = true
					ln.Number = 0
					ln.Checked = false
				}
			}
			d.appendLine(ln)
		}
	case mdpkg.BlockQuote:
		for _, child := range b.Children {
			d.convertQuoteChild(child, qd+1, ctx, d.newBlockID())
		}
	case mdpkg.BlockList:
		d.convertList(b, qd, depth, 1)
	case mdpkg.BlockCode:
		parts := strings.Split(b.Code, "\n")
		for _, part := range parts {
			ln := liveLine{
				Block:      lvBlockCode,
				Lang:       b.Lang,
				QuoteDepth: qd,
				BlockID:    bid,
				Runs:       runsFromText(part, liveRunStyle{}),
			}
			d.appendLine(ln)
		}
	case mdpkg.BlockThematicBreak:
		d.appendLine(liveLine{Block: lvBlockRule, QuoteDepth: qd, BlockID: bid})
	case mdpkg.BlockTable:
		t := liveTable{Header: convertInlineGrid(b.Header), Rows: convertInlineGridRows(b.Rows)}
		id := len(d.Tables)
		d.Tables = append(d.Tables, t)
		ln := liveLine{Block: lvBlockTable, BlockID: bid, TableIdx: id}
		d.appendLine(ln)
		d.TableOf[len(d.TableOf)-1] = id
	default:
		// Unknown construct: keep its visible text as a plain paragraph so no
		// Markdown marker is ever shown on the surface.
		lines := splitRunsLines(parsedRuns(b.Inlines, liveRunStyle{}), lvPlain)
		for _, ln := range lines {
			ln.Block = lvBlockPara
			ln.QuoteDepth = qd
			ln.BlockID = bid
			d.appendLine(ln)
		}
	}
}

func (d *liveRichDoc) convertQuoteChild(b mdpkg.Block, qd int, ctx listContext, bid int) {
	switch b.Kind {
	case mdpkg.BlockQuote:
		for _, child := range b.Children {
			d.convertQuoteChild(child, qd+1, ctx, d.newBlockID())
		}
	case mdpkg.BlockList:
		d.convertList(b, qd, ctx.Depth, 1)
	default:
		d.convertBlock(b, qd, ctx.Depth, ctx, bid)
	}
}

func (d *liveRichDoc) convertList(b mdpkg.Block, qd, depth, startNo int) {
	number := startNo
	if b.Ordered && number <= 0 {
		number = 1
	}
	for _, item := range b.Items {
		kind := lvBullet
		switch {
		case item.Task:
			kind = lvTask
		case b.Ordered:
			kind = lvNumbered
		}
		itemCtx := listContext{
			Kind:    kind,
			Depth:   depth,
			Ordered: b.Ordered,
			Number:  number,
			Checked: item.Checked,
		}
		// Each list item (its own continuation paragraphs, inner code and
		// nested content) shares one BlockID; sibling items get distinct IDs.
		itemBid := d.newBlockID()
		first := true
		for _, child := range item.Blocks {
			if child.Kind == mdpkg.BlockList {
				d.convertList(child, qd, depth+1, 1)
				continue
			}
			d.convertItemBlock(child, qd, depth, itemCtx, itemBid, &first)
		}
		if b.Ordered {
			number++
		}
	}
}

func (d *liveRichDoc) convertItemBlock(b mdpkg.Block, qd, depth int, ctx listContext, bid int, first *bool) {
	switch b.Kind {
	case mdpkg.BlockQuote:
		for _, child := range b.Children {
			d.convertQuoteChild(child, qd+1, ctx, bid)
		}
	case mdpkg.BlockCode:
		parts := strings.Split(b.Code, "\n")
		for pi, part := range parts {
			ln := liveLine{
				Block:      lvBlockCode,
				Lang:       b.Lang,
				Depth:      depth,
				QuoteDepth: qd,
				BlockID:    bid,
				Runs:       runsFromText(part, liveRunStyle{}),
			}
			if *first {
				ln.Item = true
				ln.Kind = ctx.Kind
				ln.Number = ctx.Number
				ln.Checked = ctx.Checked
			} else {
				ln.Item = false
				ln.Contin = true
				ln.Kind = lvPlain
				ln.Number = 0
				ln.Checked = false
				if pi == 0 {
					ln.ParaBreak = true
				}
			}
			d.appendLine(ln)
			*first = false
		}
	default:
		before := len(d.Lines)
		d.convertBlock(b, qd, depth, ctx, bid)
		firstLine := *first
		for i := before; i < len(d.Lines); i++ {
			ln := &d.Lines[i]
			if ln.Block != lvBlockList && ln.Block != lvBlockCode &&
				ln.Block != lvBlockTable && ln.Block != lvBlockRule {
				ln.Block = lvBlockList
				if firstLine {
					ln.Item = true
					ln.Kind = ctx.Kind
					ln.Depth = ctx.Depth
					ln.Number = ctx.Number
					ln.Checked = ctx.Checked
				} else {
					ln.Item = false
					ln.Contin = true
					ln.Kind = lvPlain
					ln.Depth = ctx.Depth
					ln.Number = 0
					ln.Checked = false
					if i == before {
						ln.ParaBreak = true
					}
				}
			}
			firstLine = false
		}
		*first = false
	}
}

func convertInlineGrid(rows [][]mdpkg.Inline) [][]liveRun {
	out := make([][]liveRun, len(rows))
	for i, row := range rows {
		out[i] = parsedRuns(row, liveRunStyle{})
	}
	return out
}

func convertInlineGridRows(rows [][][]mdpkg.Inline) [][][]liveRun {
	out := make([][][]liveRun, len(rows))
	for i, row := range rows {
		out[i] = convertInlineGrid(row)
	}
	return out
}

func headingLevel(level int) int {
	if level < 1 {
		return 1
	}
	if level > 6 {
		return 6
	}
	return level
}

func (d *liveRichDoc) appendLine(ln liveLine) {
	d.Lines = append(d.Lines, ln)
	d.TableOf = append(d.TableOf, -1)
}

// --- serialization ---

func escapeLiveText(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch r {
		case '\\', '`', '*', '_', '~', '[', ']':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func maxBacktickRun(s string) int {
	best, cur := 0, 0
	for _, r := range s {
		if r == '`' {
			cur++
			if cur > best {
				best = cur
			}
		} else {
			cur = 0
		}
	}
	return best
}

func serializeLiveRuns(runs []liveRun) string {
	var b strings.Builder
	for _, run := range runs {
		if run.Text == "" {
			continue
		}
		var inner string
		if run.Style.Code {
			inner = serializeLiveCode(run.Text)
		} else {
			inner = escapeLiveText(run.Text)
		}
		if run.Style.Link != "" || run.Style.Image {
			title := ""
			if run.Style.Title != "" {
				title = " \"" + strings.ReplaceAll(run.Style.Title, "\"", "\\\"") + "\""
			}
			if run.Style.Image {
				inner = "![" + escapeLiveText(run.Text) + "](" + run.Style.Link + title + ")"
			} else {
				inner = "[" + inner + "](" + run.Style.Link + title + ")"
			}
		}
		if run.Style.Strike {
			inner = "~~" + inner + "~~"
		}
		if run.Style.Italic {
			inner = "*" + inner + "*"
		}
		if run.Style.Bold {
			inner = "**" + inner + "**"
		}
		b.WriteString(inner)
	}
	return b.String()
}

func serializeLiveCode(text string) string {
	fence := strings.Repeat("`", maxBacktickRun(text)+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}

// quotePrefix repeats "> " depth times. For depth 2 this yields ">> " so the
// nested line keeps its double marker (`>> deep`).
func quotePrefix(qd int) string {
	if qd <= 0 {
		return ""
	}
	return strings.Repeat(">", qd) + " "
}

// newBlockID returns a fresh block identifier greater than every existing one.
func (d *liveRichDoc) newBlockID() int {
	max := -1
	for _, ln := range d.Lines {
		if ln.BlockID > max {
			max = ln.BlockID
		}
	}
	return max + 1
}

// assignNewBlockID moves one line into its own logical block so it serializes
// as an independent paragraph (separated by a blank line).
func (d *liveRichDoc) assignNewBlockID(idx int) {
	if idx < 0 || idx >= len(d.Lines) {
		return
	}
	d.Lines[idx].BlockID = d.newBlockID()
}

// markdown serializes the whole rich document back to valid Markdown.
func (d liveRichDoc) markdown() string {
	type group struct {
		text  string
		qd    int
		block liveBlockKind
		depth int
		item  bool
	}
	var groups []group
	i := 0
	for i < len(d.Lines) {
		bid := d.Lines[i].BlockID
		j := i
		for j < len(d.Lines) && d.Lines[j].BlockID == bid {
			j++
		}
		g := d.Lines[i:j]
		groups = append(groups, group{
			text:  d.serializeGroup(g),
			qd:    g[0].QuoteDepth,
			block: g[0].Block,
			depth: g[0].Depth,
			item:  g[0].Item,
		})
		i = j
	}
	var b strings.Builder
	for k, g := range groups {
		if k > 0 {
			prev := groups[k-1]
			switch {
			case prev.block == lvBlockList && g.block == lvBlockList &&
				prev.qd == g.qd:
				// Sibling list items (and parent→child, child→parent), including
				// those inside a quote, stay consecutive with no blank separator.
				b.WriteByte('\n')
			case prev.qd > 0 && g.qd > 0 && prev.qd == g.qd:
				// Two quoted non-list blocks: keep the quote open with an empty
				// quoted separator line instead of a blank line that exits it.
				b.WriteString("\n" + strings.Repeat(">", prev.qd) + "\n")
			default:
				b.WriteString("\n\n")
			}
		}
		b.WriteString(g.text)
	}
	return b.String()
}

func (d liveRichDoc) serializeGroup(group []liveLine) string {
	if len(group) == 0 {
		return ""
	}
	switch group[0].Block {
	case lvBlockTable:
		if tid := group[0].TableIdx; tid >= 0 && tid < len(d.Tables) {
			return serializeTable(d.Tables[tid])
		}
		return ""
	case lvBlockCode:
		return d.serializeCodeGroup(group)
	case lvBlockRule:
		return quotePrefix(group[0].QuoteDepth) + "---"
	default:
		var lines []string
		for _, ln := range group {
			body := d.serializeLineBody(ln)
			if ln.ParaBreak {
				sep := strings.Repeat(">", ln.QuoteDepth)
				lines = append(lines, sep)
			}
			lines = append(lines, body)
		}
		return strings.Join(lines, "\n")
	}
}

func (d liveRichDoc) serializeCodeGroup(group []liveLine) string {
	var body strings.Builder
	lang := group[0].Lang
	qd := group[0].QuoteDepth
	for i, ln := range group {
		if i > 0 {
			body.WriteByte('\n')
		}
		body.WriteString(ln.RunsText())
	}
	code := body.String()
	fence := strings.Repeat("`", maxBacktickRun(code)+1)
	if len(fence) < 3 {
		fence = "```"
	}
	prefix := quotePrefix(qd)
	header := fence
	if lang != "" {
		header = fence + lang
	}
	return prefix + header + "\n" + prefix + code + "\n" + prefix + fence
}

func (d liveRichDoc) serializeLineBody(ln liveLine) string {
	prefix := quotePrefix(ln.QuoteDepth)
	switch ln.Block {
	case lvBlockHeading:
		return prefix + strings.Repeat("#", headingLevel(ln.Level)) + " " + serializeLiveRuns(ln.Runs)
	case lvBlockList:
		indent := strings.Repeat("  ", ln.Depth)
		if ln.Item {
			return prefix + indent + listMarker(ln) + " " + serializeLiveRuns(ln.Runs)
		}
		contIndent := strings.Repeat("  ", ln.Depth+1)
		return prefix + contIndent + serializeLiveRuns(ln.Runs)
	case lvBlockRule:
		return prefix + "---"
	default:
		return prefix + serializeLiveRuns(ln.Runs)
	}
}

func listMarker(ln liveLine) string {
	switch ln.Kind {
	case lvTask:
		mark := "[ ]"
		if ln.Checked {
			mark = "[x]"
		}
		return "- " + mark
	case lvNumbered:
		n := ln.Number
		if n <= 0 {
			n = 1
		}
		return fmt.Sprintf("%d.", n)
	default:
		return "-"
	}
}

func serializeTable(t liveTable) string {
	cells := func(row []liveRun) string { return strings.TrimSpace(serializeLiveRuns(row)) }
	width := len(t.Header)
	if width == 0 && len(t.Rows) > 0 {
		width = len(t.Rows[0])
	}
	var b strings.Builder
	row := func(cellsText []string) {
		b.WriteString("|")
		for c := 0; c < width; c++ {
			text := ""
			if c < len(cellsText) {
				text = cellsText[c]
			}
			b.WriteString(" " + text + " |")
		}
		b.WriteByte('\n')
	}
	headerCells := make([]string, len(t.Header))
	for i, h := range t.Header {
		headerCells[i] = cells(h)
	}
	row(headerCells)
	b.WriteString("|")
	for c := 0; c < width; c++ {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, r := range t.Rows {
		cellsText := make([]string, len(r))
		for i, c := range r {
			cellsText[i] = cells(c)
		}
		row(cellsText)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (l liveLine) RunsText() string {
	var b strings.Builder
	for _, r := range l.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// replaceRangeUTF16 edits the visible text range [start,end) with replacement.
func (d *liveRichDoc) replaceRangeUTF16(start, end int, replacement string, style liveRunStyle) {
	if len(d.Lines) == 0 {
		d.Lines = []liveLine{{Block: lvBlockPara}}
		d.TableOf = append(d.TableOf, -1)
	}
	visible := d.visibleText()
	total := utf16LenString(visible)
	start = max(0, min(start, total))
	end = max(0, min(end, total))
	if end < start {
		start, end = end, start
	}
	startPos := d.posAtUTF16(start)
	endPos := d.posAtUTF16(end)
	d.replaceRangePos(startPos, endPos, replacement, style)
}

func (d *liveRichDoc) replaceRangePos(startPos, endPos livePos, replacement string, style liveRunStyle) {
	startPos = d.clampPos(startPos)
	endPos = d.clampPos(endPos)
	if endPos.Line < startPos.Line || (endPos.Line == startPos.Line && endPos.Col < startPos.Col) {
		startPos, endPos = endPos, startPos
	}
	parts := strings.Split(replacement, "\n")
	startLine := d.Lines[startPos.Line]
	endLine := d.Lines[endPos.Line]
	left, _ := splitRunsAt(startLine.Runs, startPos.Col)
	_, right := splitRunsAt(endLine.Runs, endPos.Col)
	newLines := make([]liveLine, 0, len(parts))
	baseKind := startLine.Kind
	if startLine.Block != lvBlockList {
		baseKind = lvPlain
	}
	// Fresh BlockIDs for pasted continuation lines: only inside a code block do
	// the pasted lines stay one logical block. Outside, each line becomes its
	// own paragraph so the paste does not merge adjacent independent blocks.
	maxID := -1
	for _, ln := range d.Lines {
		if ln.BlockID > maxID {
			maxID = ln.BlockID
		}
	}
	nextID := func() int { maxID++; return maxID }
	sameBlock := startLine.Block == lvBlockCode
	carry := func(ln liveLine, fresh bool) liveLine {
		ln.QuoteDepth = startLine.QuoteDepth
		ln.Depth = startLine.Depth
		if fresh {
			ln.BlockID = nextID()
		} else {
			ln.BlockID = startLine.BlockID
		}
		return ln
	}
	if len(parts) == 1 {
		line := carry(startLine, false)
		line.Runs = joinRuns(left, runsFromText(parts[0], style), right)
		if startPos.Line == endPos.Line {
			d.Lines[startPos.Line] = line
			d.syncTableOf()
			return
		}
		line.Kind = baseKind
		newLines = append(newLines, line)
	} else {
		first := carry(startLine, false)
		first.Runs = joinRuns(left, runsFromText(parts[0], style))
		first.Kind = baseKind
		newLines = append(newLines, first)
		for i := 1; i < len(parts)-1; i++ {
			nl := carry(startLine, !sameBlock)
			nl.Runs = runsFromText(parts[i], style)
			nl.Kind = baseKind
			newLines = append(newLines, nl)
		}
		last := carry(endLine, !sameBlock)
		last.Runs = joinRuns(runsFromText(parts[len(parts)-1], style), right)
		if endPos.Line != startPos.Line {
			last.Kind = endLine.Kind
			last.Number = endLine.Number
			last.Checked = endLine.Checked
		}
		newLines = append(newLines, last)
	}
	for i := range newLines {
		if newLines[i].Kind == lvTask && newLines[i].Block == lvBlockList {
			if i != 0 {
				newLines[i].Checked = false
			}
		}
	}
	merged := make([]liveLine, 0, len(d.Lines)+len(newLines)-1)
	merged = append(merged, d.Lines[:startPos.Line]...)
	merged = append(merged, newLines...)
	merged = append(merged, d.Lines[endPos.Line+1:]...)
	d.Lines = merged
	d.syncTableOf()
}

func (d *liveRichDoc) syncTableOf() {
	for len(d.TableOf) < len(d.Lines) {
		d.TableOf = append(d.TableOf, -1)
	}
	if len(d.TableOf) > len(d.Lines) {
		d.TableOf = d.TableOf[:len(d.Lines)]
	}
}

func (d *liveRichDoc) normalizeLines() {
	if len(d.Lines) == 0 {
		d.Lines = []liveLine{{Block: lvBlockPara}}
	}
	d.syncTableOf()
	for i := range d.Lines {
		if len(d.Lines[i].Runs) == 0 {
			continue
		}
		var merged []liveRun
		for _, r := range d.Lines[i].Runs {
			if r.Text == "" {
				continue
			}
			merged = appendRun(merged, r.Text, r.Style)
		}
		d.Lines[i].Runs = merged
	}
}

// livePos identifies a caret position by flattened line and rune column.
type livePos struct {
	Line int
	Col  int
}
