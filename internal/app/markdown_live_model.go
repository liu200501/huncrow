package app

import (
	"fmt"
	"strings"

	mdpkg "github.com/Licoy/huncrow/internal/markdown"
)

// liveRichDoc is the editable rich model shown by the Markdown live preview.
// Unlike the old implementation it never shows Markdown markers: a block is
// parsed into styled runs, edited directly on the rendered surface, then
// serialized back to the document buffer.
type liveDocKind uint8

const (
	liveDocPara liveDocKind = iota
	liveDocHeading
	liveDocList
	liveDocQuote
	liveDocCode
	liveDocRaw
)

type liveLineKind uint8

const (
	liveLinePlain liveLineKind = iota
	liveLineBullet
	liveLineNumbered
	liveLineTask
)

type liveRunStyle struct {
	Bold   bool
	Italic bool
	Strike bool
	Code   bool
	Link   string
	Image  bool
	Title  string
}

type liveRun struct {
	Text  string
	Style liveRunStyle
}

type liveLine struct {
	Kind    liveLineKind
	Number  int
	Checked bool
	Runs    []liveRun
}

type liveRichDoc struct {
	Kind  liveDocKind
	Level int
	Lang  string
	Lines []liveLine
}

type livePos struct {
	Line int
	Col  int
}

func (d liveRichDoc) clone() liveRichDoc {
	out := d
	out.Lines = make([]liveLine, len(d.Lines))
	for i, line := range d.Lines {
		out.Lines[i] = line
		out.Lines[i].Runs = append([]liveRun(nil), line.Runs...)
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
			// Find the rune column containing or ending at off.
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

// runsRange returns the slice of runs covering [start,end) rune columns and
// splits runs at the boundaries. The returned line is updated.
func splitLineAt(line *liveLine, cols ...int) {
	// Sort small fixed set manually to keep this helper allocation-free.
	for i := 1; i < len(cols); i++ {
		for j := i; j > 0 && cols[j] < cols[j-1]; j-- {
			cols[j], cols[j-1] = cols[j-1], cols[j]
		}
	}
	// Rebuild by cutting at each boundary from back to front.
	for i := len(cols) - 1; i >= 0; i-- {
		col := cols[i]
		if col <= 0 || col >= runeCountRuns(line.Runs) {
			continue
		}
		left, right := splitRunsAt(line.Runs, col)
		line.Runs = append(left, right...)
	}
}

func replaceRunsRange(line *liveLine, start, end int, style liveRunStyle, replaceWith func(liveRunStyle) liveRunStyle) {
	splitLineAt(line, start, end)
	pos := 0
	for i := range line.Runs {
		n := len([]rune(line.Runs[i].Text))
		if pos >= start && pos+n <= end && end > start {
			line.Runs[i].Style = replaceWith(line.Runs[i].Style)
		}
		pos += n
	}
	_ = style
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

func rawLiveDoc(src string) liveRichDoc {
	parts := strings.Split(src, "\n")
	doc := liveRichDoc{Kind: liveDocRaw, Lines: make([]liveLine, len(parts))}
	for i, part := range parts {
		doc.Lines[i] = liveLine{Kind: liveLinePlain, Runs: runsFromText(part, liveRunStyle{})}
	}
	return doc
}

// parseLiveRichDoc converts one top-level Markdown block into a rich editable
// block. Complex constructs that do not fit a single editable block fall back
// to a single-surface raw Markdown block instead of a split preview.
func parseLiveRichDoc(src string) liveRichDoc {
	parsed := mdpkg.Parse(src)
	if len(parsed.Blocks) != 1 {
		return rawLiveDoc(src)
	}
	b := parsed.Blocks[0]
	switch b.Kind {
	case mdpkg.BlockHeading:
		runs := parsedRuns(b.Inlines, liveRunStyle{})
		if strings.Contains(strings.Join(runTexts(runs), ""), "\n") || b.Level < 1 || b.Level > 6 {
			return rawLiveDoc(src)
		}
		return liveRichDoc{
			Kind:  liveDocHeading,
			Level: b.Level,
			Lines: []liveLine{{Kind: liveLinePlain, Runs: runs}},
		}
	case mdpkg.BlockParagraph:
		return liveRichDoc{Kind: liveDocPara, Lines: splitRunsLines(parsedRuns(b.Inlines, liveRunStyle{}), liveLinePlain)}
	case mdpkg.BlockList:
		if len(b.Items) == 0 {
			return rawLiveDoc(src)
		}
		doc := liveRichDoc{Kind: liveDocList}
		number := b.Start
		if number <= 0 {
			number = 1
		}
		for _, item := range b.Items {
			if len(item.Blocks) != 1 || item.Blocks[0].Kind != mdpkg.BlockParagraph {
				return rawLiveDoc(src)
			}
			runs := parsedRuns(item.Blocks[0].Inlines, liveRunStyle{})
			if strings.Contains(strings.Join(runTexts(runs), ""), "\n") {
				return rawLiveDoc(src)
			}
			line := liveLine{Runs: runs}
			switch {
			case item.Task:
				line.Kind = liveLineTask
				line.Checked = item.Checked
			case b.Ordered:
				line.Kind = liveLineNumbered
				line.Number = number
				number++
			default:
				line.Kind = liveLineBullet
			}
			doc.Lines = append(doc.Lines, line)
		}
		if len(doc.Lines) == 0 {
			return rawLiveDoc(src)
		}
		return doc
	case mdpkg.BlockQuote:
		if len(b.Children) == 0 {
			return rawLiveDoc(src)
		}
		doc := liveRichDoc{Kind: liveDocQuote}
		for _, child := range b.Children {
			if child.Kind != mdpkg.BlockParagraph {
				return rawLiveDoc(src)
			}
			lines := splitRunsLines(parsedRuns(child.Inlines, liveRunStyle{}), liveLinePlain)
			doc.Lines = append(doc.Lines, lines...)
		}
		if len(doc.Lines) == 0 {
			doc.Lines = []liveLine{{}}
		}
		return doc
	case mdpkg.BlockCode:
		parts := strings.Split(b.Code, "\n")
		doc := liveRichDoc{Kind: liveDocCode, Lang: b.Lang}
		for _, part := range parts {
			doc.Lines = append(doc.Lines, liveLine{Kind: liveLinePlain, Runs: runsFromText(part, liveRunStyle{})})
		}
		if len(doc.Lines) == 0 {
			doc.Lines = []liveLine{{}}
		}
		return doc
	default:
		return rawLiveDoc(src)
	}
}

func runTexts(runs []liveRun) []string {
	out := make([]string, len(runs))
	for i, r := range runs {
		out[i] = r.Text
	}
	return out
}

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

func serializeLiveCode(text string) string {
	fence := strings.Repeat("`", maxBacktickRun(text)+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		return fence + " " + text + " " + fence
	}
	return fence + text + fence
}

func serializeLiveRuns(runs []liveRun) string {
	var b strings.Builder
	for _, run := range runs {
		if run.Text == "" {
			continue
		}
		inner := escapeLiveText(run.Text)
		if run.Style.Code {
			inner = serializeLiveCode(run.Text)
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

func (d liveRichDoc) markdown() string {
	if len(d.Lines) == 0 {
		return ""
	}
	switch d.Kind {
	case liveDocHeading:
		level := d.Level
		if level < 1 || level > 6 {
			level = 1
		}
		var parts []string
		for _, line := range d.Lines {
			parts = append(parts, serializeLiveRuns(line.Runs))
		}
		return strings.Repeat("#", level) + " " + strings.Join(parts, " ")
	case liveDocList:
		var lines []string
		num := 1
		for _, line := range d.Lines {
			body := serializeLiveRuns(line.Runs)
			switch line.Kind {
			case liveLineTask:
				if line.Checked {
					lines = append(lines, "- [x] "+body)
				} else {
					lines = append(lines, "- [ ] "+body)
				}
			case liveLineNumbered:
				n := line.Number
				if n <= 0 {
					n = num
				}
				lines = append(lines, fmt.Sprintf("%d. %s", n, body))
				num = n + 1
			default:
				lines = append(lines, "- "+body)
				num++
			}
		}
		return strings.Join(lines, "\n")
	case liveDocQuote:
		lines := make([]string, len(d.Lines))
		for i, line := range d.Lines {
			body := serializeLiveRuns(line.Runs)
			if body == "" {
				lines[i] = ">"
			} else {
				lines[i] = "> " + body
			}
		}
		return strings.Join(lines, "\n")
	case liveDocCode:
		var body strings.Builder
		for i, line := range d.Lines {
			if i > 0 {
				body.WriteByte('\n')
			}
			body.WriteString(line.RunsText())
		}
		code := body.String()
		fence := strings.Repeat("`", maxBacktickRun(code)+1)
		if len(fence) < 3 {
			fence = "```"
		}
		return fence + d.Lang + "\n" + code + "\n" + fence
	case liveDocRaw:
		lines := make([]string, len(d.Lines))
		for i, line := range d.Lines {
			lines[i] = line.RunsText()
		}
		return strings.Join(lines, "\n")
	default:
		lines := make([]string, len(d.Lines))
		for i, line := range d.Lines {
			lines[i] = serializeLiveRuns(line.Runs)
		}
		return strings.Join(lines, "\n")
	}
}

func (l liveLine) RunsText() string {
	var b strings.Builder
	for _, r := range l.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// replaceRangeUTF16 edits the visible text range [start,end) with replacement.
// The caller supplies the style for inserted text.
func (d *liveRichDoc) replaceRangeUTF16(start, end int, replacement string, style liveRunStyle) {
	if len(d.Lines) == 0 {
		d.Lines = []liveLine{{Kind: liveLinePlain}}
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
	if d.Kind != liveDocList {
		baseKind = liveLinePlain
	}
	if len(parts) == 1 {
		line := startLine
		line.Runs = joinRuns(left, runsFromText(parts[0], style), right)
		if startPos.Line == endPos.Line {
			d.Lines[startPos.Line] = line
			return
		}
		line.Kind = baseKind
		newLines = append(newLines, line)
	} else {
		first := startLine
		first.Runs = joinRuns(left, runsFromText(parts[0], style))
		first.Kind = baseKind
		newLines = append(newLines, first)
		for i := 1; i < len(parts)-1; i++ {
			newLines = append(newLines, liveLine{Kind: baseKind, Runs: runsFromText(parts[i], style)})
		}
		last := liveLine{Kind: baseKind, Runs: joinRuns(runsFromText(parts[len(parts)-1], style), right)}
		if endPos.Line != startPos.Line {
			last.Kind = endLine.Kind
			last.Number = endLine.Number
			last.Checked = endLine.Checked
		}
		newLines = append(newLines, last)
	}
	for i := range newLines {
		if newLines[i].Kind == liveLineTask && d.Kind == liveDocList {
			// Newly split task rows default to unchecked except the first,
			// which inherited the original item's state above.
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
}

func (d *liveRichDoc) normalizeLines() {
	if len(d.Lines) == 0 {
		d.Lines = []liveLine{{Kind: liveLinePlain}}
	}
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
