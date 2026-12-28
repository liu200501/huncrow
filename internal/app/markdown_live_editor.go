package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type liveLineGeom struct {
	layout   *ui.TextLayout
	x, y     float32
	w, h     float32
	size     float32
	taskRect ui.Rect
	kind     liveLineKind
}

type liveGeom struct {
	lines  []liveLineGeom
	width  float32
	height float32
}

type liveUndoState struct {
	doc       liveRichDoc
	caret     livePos
	anchor    livePos
	typing    liveRunStyle
	typingSet bool
}

type liveRichState struct {
	doc       liveRichDoc
	caret     livePos
	anchor    livePos
	typing    liveRunStyle
	typingSet bool
	marked    bool
	markStart int
	markEnd   int

	geom         liveGeom
	actualW      float32
	drag         bool
	focused      bool
	pendingFocus bool
	readOnly     bool
	onChange     func()

	undo []liveUndoState
	redo []liveUndoState
}

func (s *liveRichState) snapshot() liveUndoState {
	return liveUndoState{
		doc:       s.doc.clone(),
		caret:     s.caret,
		anchor:    s.anchor,
		typing:    s.typing,
		typingSet: s.typingSet,
	}
}

func (s *liveRichState) pushUndo() {
	s.undo = append(s.undo, s.snapshot())
	if len(s.undo) > 100 {
		s.undo = s.undo[len(s.undo)-100:]
	}
	s.redo = nil
}

func (s *liveRichState) restore(st liveUndoState) {
	s.doc = st.doc
	s.caret = s.doc.clampPos(st.caret)
	s.anchor = s.doc.clampPos(st.anchor)
	s.typing = st.typing
	s.typingSet = st.typingSet
	s.marked = false
}

func (s *liveRichState) notify() {
	s.marked = false
	if s.onChange != nil {
		s.onChange()
	}
}

func (s *liveRichState) selectionUTF16() (int, int) {
	a := s.doc.utf16Offset(s.anchor)
	b := s.doc.utf16Offset(s.caret)
	if a > b {
		a, b = b, a
	}
	return a, b
}

func (s *liveRichState) selectionPos() (livePos, livePos) {
	a := s.doc.utf16Offset(s.anchor)
	b := s.doc.utf16Offset(s.caret)
	if a > b {
		a, b = b, a
	}
	return s.doc.posAtUTF16(a), s.doc.posAtUTF16(b)
}

func (s *liveRichState) hasSelection() bool {
	return s.doc.utf16Offset(s.anchor) != s.doc.utf16Offset(s.caret)
}

func (s *liveRichState) selectedText() string {
	start, end := s.selectionUTF16()
	if start == end {
		return ""
	}
	text := s.doc.visibleText()
	if end > utf16LenString(text) {
		end = utf16LenString(text)
	}
	return substringUTF16(text, start, end)
}

func substringUTF16(s string, start, end int) string {
	rs := []rune(s)
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	var b strings.Builder
	off := 0
	for _, r := range rs {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if off >= end {
			break
		}
		if off >= start && off+w <= end {
			b.WriteRune(r)
		}
		off += w
	}
	return b.String()
}

func (s *liveRichState) insertStyleAt(pos livePos) liveRunStyle {
	if s.typingSet {
		return s.typing
	}
	pos = s.doc.clampPos(pos)
	return styleAtRuns(s.doc.Lines[pos.Line].Runs, pos.Col)
}

func (s *liveRichState) replaceSelectionText(text string) {
	if s.readOnly {
		return
	}
	start, end := s.selectionUTF16()
	startPos := s.doc.posAtUTF16(start)
	style := s.insertStyleAt(startPos)
	s.pushUndo()
	s.doc.replaceRangeUTF16(start, end, text, style)
	s.doc.normalizeLines()
	s.caret = s.doc.clampPos(s.doc.posAtUTF16(start + utf16LenString(text)))
	s.anchor = s.caret
	s.notify()
}

func (s *liveRichState) toggleInline(format liveFormat) {
	if s.readOnly || s.doc.Kind == liveDocCode || s.doc.Kind == liveDocRaw {
		return
	}
	if format == liveFmtLink {
		if !s.hasSelection() {
			s.pushUndo()
			style := s.insertStyleAt(s.caret)
			style.Link = "https://"
			start := s.doc.utf16Offset(s.caret)
			s.doc.replaceRangeUTF16(start, start, "link", style)
			s.anchor = s.doc.posAtUTF16(start)
			s.caret = s.doc.posAtUTF16(start + 4)
			s.notify()
			return
		}
	}
	if !s.hasSelection() {
		style := s.insertStyleAt(s.caret)
		switch format {
		case liveFmtBold:
			style.Bold = !style.Bold
		case liveFmtItalic:
			style.Italic = !style.Italic
		case liveFmtStrike:
			style.Strike = !style.Strike
		case liveFmtCode:
			style.Code = !style.Code
		case liveFmtLink:
			if style.Link == "" {
				style.Link = "https://"
			} else {
				style.Link = ""
			}
		default:
			return
		}
		s.typing = style
		s.typingSet = true
		return
	}
	startPos, endPos := s.selectionPos()
	s.pushUndo()
	for lineIdx := startPos.Line; lineIdx <= endPos.Line; lineIdx++ {
		line := &s.doc.Lines[lineIdx]
		lineLen := len(s.doc.lineRunes(lineIdx))
		c0, c1 := 0, lineLen
		if lineIdx == startPos.Line {
			c0 = startPos.Col
		}
		if lineIdx == endPos.Line {
			c1 = endPos.Col
		}
		if c1 <= c0 {
			continue
		}
		replaceRunsRange(line, c0, c1, liveRunStyle{}, func(st liveRunStyle) liveRunStyle {
			switch format {
			case liveFmtBold:
				st.Bold = !st.Bold
			case liveFmtItalic:
				st.Italic = !st.Italic
			case liveFmtStrike:
				st.Strike = !st.Strike
			case liveFmtCode:
				st.Code = !st.Code
			case liveFmtLink:
				if st.Link == "" {
					st.Link = "https://"
				} else {
					st.Link = ""
				}
			}
			return st
		})
	}
	s.typingSet = false
	s.notify()
}

func (s *liveRichState) applyBlockFormat(format liveFormat) {
	if s.readOnly || s.doc.Kind == liveDocRaw {
		return
	}
	switch format {
	case liveFmtHeading1, liveFmtHeading2:
		level := 1
		if format == liveFmtHeading2 {
			level = 2
		}
		s.pushUndo()
		if s.doc.Kind == liveDocHeading && s.doc.Level == level {
			s.doc.Kind = liveDocPara
		} else {
			var all []liveRun
			for i, line := range s.doc.Lines {
				if i > 0 {
					all = appendRun(all, " ", liveRunStyle{})
				}
				for _, r := range line.Runs {
					all = appendRun(all, r.Text, r.Style)
				}
			}
			s.doc.Kind = liveDocHeading
			s.doc.Level = level
			s.doc.Lines = []liveLine{{Kind: liveLinePlain, Runs: all}}
		}
		s.caret = s.doc.clampPos(s.caret)
		s.anchor = s.doc.clampPos(s.anchor)
		s.typingSet = false
		s.notify()
	case liveFmtBullet, liveFmtNumbered, liveFmtTask:
		target := liveLineBullet
		if format == liveFmtNumbered {
			target = liveLineNumbered
		} else if format == liveFmtTask {
			target = liveLineTask
		}
		s.pushUndo()
		already := s.doc.Kind == liveDocList
		if already {
			for _, line := range s.doc.Lines {
				if line.Kind != target {
					already = false
					break
				}
			}
		}
		if already {
			s.doc.Kind = liveDocPara
			for i := range s.doc.Lines {
				s.doc.Lines[i].Kind = liveLinePlain
				s.doc.Lines[i].Number = 0
			}
		} else {
			wasTask := make([]bool, len(s.doc.Lines))
			if s.doc.Kind == liveDocList {
				for i := range s.doc.Lines {
					wasTask[i] = s.doc.Lines[i].Kind == liveLineTask
				}
			}
			s.doc.Kind = liveDocList
			for i := range s.doc.Lines {
				s.doc.Lines[i].Kind = target
				if target == liveLineNumbered {
					s.doc.Lines[i].Number = i + 1
				}
				if target == liveLineTask {
					if !wasTask[i] {
						s.doc.Lines[i].Checked = false
					}
				}
			}
		}
		s.typingSet = false
		s.notify()
	case liveFmtQuote:
		if s.doc.Kind == liveDocQuote {
			s.pushUndo()
			s.doc.Kind = liveDocPara
			s.notify()
			return
		}
		s.pushUndo()
		s.doc.Kind = liveDocQuote
		for i := range s.doc.Lines {
			s.doc.Lines[i].Kind = liveLinePlain
		}
		s.typingSet = false
		s.notify()
	case liveFmtCodeBlock:
		s.pushUndo()
		if s.doc.Kind == liveDocCode {
			s.doc.Kind = liveDocPara
		} else {
			text := s.doc.plainText()
			parts := strings.Split(text, "\n")
			s.doc.Kind = liveDocCode
			if s.doc.Lang == "" {
				s.doc.Lang = ""
			}
			s.doc.Lines = make([]liveLine, len(parts))
			for i, part := range parts {
				s.doc.Lines[i] = liveLine{Kind: liveLinePlain, Runs: runsFromText(part, liveRunStyle{})}
			}
		}
		s.caret = s.doc.clampPos(s.caret)
		s.anchor = s.doc.clampPos(s.anchor)
		s.typingSet = false
		s.notify()
	}
}

func (s *liveRichState) toggleTask(lineIdx int) bool {
	if s.readOnly || s.doc.Kind != liveDocList || lineIdx < 0 || lineIdx >= len(s.doc.Lines) {
		return false
	}
	if s.doc.Lines[lineIdx].Kind != liveLineTask {
		return false
	}
	s.pushUndo()
	s.doc.Lines[lineIdx].Checked = !s.doc.Lines[lineIdx].Checked
	s.notify()
	return true
}

func (s *liveRichState) moveCaret(pos livePos, keepSelection bool) {
	if !s.doc.IsValid() {
		return
	}
	pos = s.doc.clampPos(pos)
	s.caret = pos
	if !keepSelection {
		s.anchor = pos
	}
	s.typingSet = false
}

func (d liveRichDoc) IsValid() bool {
	return len(d.Lines) > 0
}

func (s *liveRichState) moveHorizontal(delta int, keepSelection bool) {
	if len(s.doc.Lines) == 0 {
		return
	}
	p := s.doc.clampPos(s.caret)
	if delta < 0 {
		if p.Col > 0 {
			p.Col--
		} else if p.Line > 0 {
			p.Line--
			p.Col = len(s.doc.lineRunes(p.Line))
		}
	} else if delta > 0 {
		if p.Col < len(s.doc.lineRunes(p.Line)) {
			p.Col++
		} else if p.Line < len(s.doc.Lines)-1 {
			p.Line++
			p.Col = 0
		}
	}
	s.moveCaret(p, keepSelection)
}

func (s *liveRichState) moveVertical(delta int, keepSelection bool) {
	if len(s.doc.Lines) == 0 {
		return
	}
	p := s.doc.clampPos(s.caret)
	p.Line = max(0, min(len(s.doc.Lines)-1, p.Line+delta))
	if p.Col > len(s.doc.lineRunes(p.Line)) {
		p.Col = len(s.doc.lineRunes(p.Line))
	}
	s.moveCaret(p, keepSelection)
}

func (s *liveRichState) insertNewline() bool {
	if s.readOnly {
		return false
	}
	if s.doc.Kind == liveDocHeading {
		return false
	}
	s.replaceSelectionText("\n")
	return true
}

func (s *liveRichState) deleteBackward() {
	if s.readOnly {
		return
	}
	if s.hasSelection() {
		s.replaceSelectionText("")
		return
	}
	p := s.doc.clampPos(s.caret)
	if p.Col > 0 {
		s.pushUndo()
		s.doc.replaceRangePos(livePos{Line: p.Line, Col: p.Col - 1}, p, "", liveRunStyle{})
		s.doc.normalizeLines()
		s.caret = livePos{Line: p.Line, Col: p.Col - 1}
		s.anchor = s.caret
		s.notify()
		return
	}
	if p.Line > 0 {
		prevLen := len(s.doc.lineRunes(p.Line - 1))
		s.pushUndo()
		s.doc.replaceRangePos(livePos{Line: p.Line - 1, Col: prevLen}, p, "", liveRunStyle{})
		s.doc.normalizeLines()
		s.caret = livePos{Line: p.Line - 1, Col: prevLen}
		s.anchor = s.caret
		s.notify()
	}
}

func (s *liveRichState) deleteForward() {
	if s.readOnly {
		return
	}
	if s.hasSelection() {
		s.replaceSelectionText("")
		return
	}
	p := s.doc.clampPos(s.caret)
	lineLen := len(s.doc.lineRunes(p.Line))
	if p.Col < lineLen {
		s.pushUndo()
		s.doc.replaceRangePos(p, livePos{Line: p.Line, Col: p.Col + 1}, "", liveRunStyle{})
		s.doc.normalizeLines()
		s.notify()
		return
	}
	if p.Line < len(s.doc.Lines)-1 {
		s.pushUndo()
		s.doc.replaceRangePos(p, livePos{Line: p.Line + 1, Col: 0}, "", liveRunStyle{})
		s.doc.normalizeLines()
		s.notify()
	}
}

func (s *liveRichState) undoEdit() bool {
	if len(s.undo) == 0 {
		return false
	}
	cur := s.snapshot()
	last := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	s.redo = append(s.redo, cur)
	s.restore(last)
	if s.onChange != nil {
		s.onChange()
	}
	return true
}

func (s *liveRichState) redoEdit() bool {
	if len(s.redo) == 0 {
		return false
	}
	cur := s.snapshot()
	last := s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]
	s.undo = append(s.undo, cur)
	s.restore(last)
	if s.onChange != nil {
		s.onChange()
	}
	return true
}

// --- ui.TextInputClient implementation ---

func (s *liveRichState) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	text := s.doc.visibleText()
	total := utf16LenString(text)
	start := max(0, min(r.Start, total))
	end := max(start, min(r.End, total))
	return substringUTF16(text, start, end), ui.TextInputRange{Start: start, End: end}
}

func (s *liveRichState) Selection() ui.TextInputSelection {
	start, end := s.selectionUTF16()
	reversed := s.doc.utf16Offset(s.caret) < s.doc.utf16Offset(s.anchor)
	return ui.TextInputSelection{Range: ui.TextInputRange{Start: start, End: end}, Reversed: reversed}
}

func (s *liveRichState) MarkedRange() (ui.TextInputRange, bool) {
	if !s.marked {
		return ui.TextInputRange{}, false
	}
	return ui.TextInputRange{Start: s.markStart, End: s.markEnd}, true
}

func (s *liveRichState) SetTextSelection(r ui.TextInputRange) {
	total := utf16LenString(s.doc.visibleText())
	start := max(0, min(r.Start, total))
	end := max(start, min(r.End, total))
	s.anchor = s.doc.posAtUTF16(start)
	s.caret = s.doc.posAtUTF16(end)
	s.typingSet = false
}

func (s *liveRichState) ReplaceText(r *ui.TextInputRange, text string) {
	if s.readOnly {
		return
	}
	var start, end int
	if r != nil {
		start, end = r.Start, r.End
	} else if s.marked {
		start, end = s.markStart, s.markEnd
	} else {
		start, end = s.selectionUTF16()
	}
	if !s.marked {
		s.pushUndo()
	}
	s.marked = false
	style := s.insertStyleAt(s.doc.posAtUTF16(start))
	s.doc.replaceRangeUTF16(start, end, text, style)
	s.doc.normalizeLines()
	s.caret = s.doc.clampPos(s.doc.posAtUTF16(start + utf16LenString(text)))
	s.anchor = s.caret
	s.typingSet = false
	s.notify()
}

func (s *liveRichState) SetMarkedText(r *ui.TextInputRange, text string, selected ui.TextInputRange) {
	if s.readOnly {
		return
	}
	var start, end int
	if r != nil {
		start, end = r.Start, r.End
	} else if s.marked {
		start, end = s.markStart, s.markEnd
	} else {
		start, end = s.selectionUTF16()
	}
	if !s.marked {
		s.pushUndo()
	}
	style := s.insertStyleAt(s.doc.posAtUTF16(start))
	s.doc.replaceRangeUTF16(start, end, text, style)
	s.doc.normalizeLines()
	total := utf16LenString(s.doc.visibleText())
	s.markStart = max(0, min(start, total))
	s.markEnd = max(s.markStart, min(start+utf16LenString(text), total))
	s.marked = true
	caret := s.markStart + max(0, min(selected.Start, s.markEnd-s.markStart))
	s.anchor = s.doc.posAtUTF16(s.markStart + max(0, min(selected.End, s.markEnd-s.markStart)))
	s.caret = s.doc.posAtUTF16(caret)
	if s.onChange != nil {
		s.onChange()
	}
}

func (s *liveRichState) UnmarkText() {
	s.marked = false
}

func (s *liveRichState) BoundsForRange(r ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	total := utf16LenString(s.doc.visibleText())
	start := max(0, min(r.Start, total))
	end := max(start, min(r.End, total))
	actual := ui.TextInputRange{Start: start, End: end}
	if len(s.geom.lines) == 0 {
		return ui.Rect{}, actual, false
	}
	sp := s.doc.posAtUTF16(start)
	ep := s.doc.posAtUTF16(end)
	if sp.Line < 0 || sp.Line >= len(s.geom.lines) {
		return ui.Rect{}, actual, false
	}
	g := s.geom.lines[sp.Line]
	if g.layout == nil {
		return ui.Rect{}, actual, false
	}
	lineStart := 0
	for i := 0; i < sp.Line; i++ {
		lineStart += utf16LenRunes(s.doc.lineRunes(i)) + 1
	}
	sCol := max(0, min(start-lineStart, utf16LenRunes(s.doc.lineRunes(sp.Line))))
	eCol := sCol
	if ep.Line == sp.Line {
		eCol = max(sCol, min(end-lineStart, utf16LenRunes(s.doc.lineRunes(sp.Line))))
	}
	cr := g.layout.Caret(sCol)
	rect := ui.Rect{X: g.x + cr.X, Y: g.y + cr.Y, W: cr.W, H: cr.H}
	if eCol > sCol {
		rects := g.layout.SelectionRects(ui.TextInputRange{Start: sCol, End: eCol})
		if len(rects) > 0 {
			rect = ui.Rect{X: g.x + rects[0].X, Y: g.y + rects[0].Y, W: rects[0].W, H: rects[0].H}
		}
	}
	return rect, actual, true
}

func (s *liveRichState) IndexForPoint(pt ui.Point) (int, bool) {
	if len(s.geom.lines) == 0 {
		return 0, false
	}
	lineIdx := len(s.geom.lines) - 1
	for i, g := range s.geom.lines {
		if pt.Y < g.y+g.h || i == len(s.geom.lines)-1 {
			lineIdx = i
			if pt.Y < g.y {
				lineIdx = i
			}
			break
		}
	}
	g := s.geom.lines[lineIdx]
	if g.layout == nil {
		return 0, false
	}
	local := ui.Point{X: max(0, pt.X-g.x), Y: max(0, pt.Y-g.y)}
	col := g.layout.IndexAt(local)
	lineStart := 0
	for i := 0; i < lineIdx; i++ {
		lineStart += utf16LenRunes(s.doc.lineRunes(i)) + 1
	}
	lineLen := utf16LenRunes(s.doc.lineRunes(lineIdx))
	col = max(0, min(col, lineLen))
	return lineStart + col, true
}

// --- layout ---

func liveHeadingScale(level int) float32 {
	switch level {
	case 1:
		return 1.75
	case 2:
		return 1.4
	case 3:
		return 1.2
	case 4:
		return 1.05
	case 5:
		return 0.95
	default:
		return 0.9
	}
}

func (s *liveRichState) lineSpans(p *theme.Palette, line liveLine) ([]ui.Span, ui.Font, float32, float32, float32) {
	baseSize := theme.FontMarkdownBody
	baseWeight := 400
	lineHeight := theme.MarkdownLineHeight
	baseColor := p.Text
	family := ""
	textX := float32(0)
	switch s.doc.Kind {
	case liveDocHeading:
		scale := liveHeadingScale(s.doc.Level)
		baseSize *= scale
		baseWeight = theme.WeightBold
		lineHeight = 1.35
	case liveDocCode:
		baseSize = theme.FontMarkdownBody * theme.MarkdownCodeSize
		lineHeight = theme.MarkdownCodeLineHeight
		family = theme.CodeFont
		textX = 2
	case liveDocRaw:
		baseSize = theme.FontSmall
		lineHeight = 1.5
		baseColor = p.Text2
		family = theme.CodeFont
	case liveDocQuote:
		baseColor = p.Text2
		textX = 14
	case liveDocList:
		switch line.Kind {
		case liveLineTask, liveLineNumbered:
			textX = 26
		default:
			textX = 20
		}
	}
	font := ui.Font{Family: family, Size: baseSize, Weight: baseWeight, LineHeight: lineHeight}
	var spans []ui.Span
	for _, run := range line.Runs {
		if run.Text == "" {
			continue
		}
		sp := ui.Span{
			Text:   run.Text,
			Font:   family,
			Size:   baseSize,
			Weight: baseWeight,
			Color:  baseColor,
		}
		if run.Style.Bold {
			sp.Weight = theme.WeightBold
		}
		if run.Style.Italic {
			sp.Italic = true
		}
		if run.Style.Strike {
			sp.Strikethrough = true
		}
		if run.Style.Link != "" || run.Style.Image {
			sp.Color = p.AccentText
			sp.Underline = true
		}
		if run.Style.Code {
			sp.Font = theme.CodeFont
			sp.Size = baseSize * 0.92
			sp.Background = p.InsetChrome()
			sp.Radius = theme.RadiusXS
			sp.PaddingX = 2
		}
		spans = append(spans, sp)
	}
	if len(spans) == 0 {
		spans = append(spans, ui.Span{Text: " ", Font: family, Size: baseSize, Weight: baseWeight, Color: baseColor})
	}
	return spans, font, baseSize, lineHeight, textX
}

func (s *liveRichState) rebuildLayout(p *theme.Palette, width float32) {
	if width < 80 {
		width = 80
	}
	s.caret = s.doc.clampPos(s.caret)
	s.anchor = s.doc.clampPos(s.anchor)
	if len(s.doc.Lines) == 0 {
		s.doc.Lines = []liveLine{{Kind: liveLinePlain}}
	}
	geom := liveGeom{width: width}
	total := float32(2)
	for i, line := range s.doc.Lines {
		spans, font, size, lineH, textX := s.lineSpans(p, line)
		textW := width - textX
		if textW < 40 {
			textW = 40
		}
		layout := ui.ShapeRichText(spans, font, textW)
		_, h := layout.Size()
		if h <= 0 {
			h = size * lineH
		}
		top, bottom := float32(2), float32(2)
		switch s.doc.Kind {
		case liveDocHeading:
			top, bottom = 0, 6
		case liveDocCode:
			top, bottom = 1, 1
		case liveDocRaw:
			top, bottom = 1, 1
		}
		y := total + top
		lg := liveLineGeom{layout: layout, x: textX, y: y, w: textW, h: h, size: size, kind: line.Kind}
		if s.doc.Kind == liveDocList && line.Kind == liveLineTask {
			lg.taskRect = ui.Rect{X: 2, Y: y + max(0, (h-16)/2), W: 16, H: 16}
		}
		geom.lines = append(geom.lines, lg)
		total = y + h + bottom
		_ = i
	}
	geom.height = total
	s.geom = geom
}

// --- painting ---

func (w *Workbench) drawLiveRich(pt *ui.Painter, r ui.Rect, p *theme.Palette, t *docTab) {
	ed := &t.liveRich
	if len(ed.geom.lines) == 0 {
		return
	}
	if r.W > 0 && (ed.actualW < 1 || abs32(ed.actualW-r.W) > 0.5) {
		ed.actualW = r.W
		if w.win != nil {
			w.win.Invalidate()
		}
	}
	pt.Clip(r, 0, func() {
		startPos, endPos := ed.selectionPos()
		if startPos != endPos {
			for i, g := range ed.geom.lines {
				if i < startPos.Line || i > endPos.Line || g.layout == nil {
					continue
				}
				rs := ed.doc.lineRunes(i)
				c0, c1 := 0, len(rs)
				if i == startPos.Line {
					c0 = startPos.Col
				}
				if i == endPos.Line {
					c1 = endPos.Col
				}
				if c1 <= c0 {
					continue
				}
				rects := g.layout.SelectionRects(ui.TextInputRange{
					Start: utf16LenRunes(rs[:c0]),
					End:   utf16LenRunes(rs[:c1]),
				})
				for _, rr := range rects {
					pt.Fill(ui.Rect{X: r.X + g.x + rr.X, Y: r.Y + g.y + rr.Y, W: rr.W, H: rr.H}, p.Select.Alpha(0.35), 0)
				}
			}
		}
		for i, g := range ed.geom.lines {
			line := ed.doc.Lines[i]
			switch ed.doc.Kind {
			case liveDocList:
				prefixSize := theme.FontMarkdownBody
				switch line.Kind {
				case liveLineTask:
					box := ui.Rect{X: r.X + g.taskRect.X, Y: r.Y + g.taskRect.Y, W: g.taskRect.W, H: g.taskRect.H}
					pt.Fill(box, p.Base, theme.RadiusCheck)
					if line.Checked {
						pt.Fill(box, p.Accent, theme.RadiusCheck)
						pt.Line(box.X+4, box.Y+8, box.X+7, box.Y+11, 1.6, p.Base)
						pt.Line(box.X+7, box.Y+11, box.X+12, box.Y+5, 1.6, p.Base)
					} else {
						pt.Stroke(box, p.Text3, theme.RadiusCheck, 1.2)
					}
				case liveLineNumbered:
					num := line.Number
					if num <= 0 {
						num = i + 1
					}
					pt.Text(r.X+2, r.Y+g.y+max(0, (g.h-prefixSize*1.3)/2), fmt.Sprintf("%d.", num), prefixSize, p.Text2)
				default:
					pt.Text(r.X+5, r.Y+g.y+max(0, (g.h-prefixSize*1.3)/2), "•", prefixSize, p.AccentText)
				}
			case liveDocQuote:
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + g.y, W: theme.MarkdownQuoteBarWidth, H: g.h}, p.Accent, theme.RadiusXS)
			}
			if g.layout != nil {
				pt.TextLayout(g.layout, r.X+g.x, r.Y+g.y, p.Text)
			}
		}
		if ed.focused && !ed.hasSelection() {
			p0 := ed.doc.clampPos(ed.caret)
			if p0.Line >= 0 && p0.Line < len(ed.geom.lines) {
				g := ed.geom.lines[p0.Line]
				if g.layout != nil {
					rs := ed.doc.lineRunes(p0.Line)
					col := utf16LenRunes(rs[:p0.Col])
					cr := g.layout.Caret(col)
					pt.Fill(ui.Rect{X: r.X + g.x + cr.X, Y: r.Y + g.y + cr.Y, W: 1.5, H: cr.H}, p.Accent, 0)
				}
			}
		}
	})
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// --- input handling ---

func pointInRect(x, y float32, r ui.Rect) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

func (w *Workbench) liveShortcutMod() ui.Modifiers {
	if w.goos == "darwin" {
		return ui.Super
	}
	return ui.Ctrl
}

func (w *Workbench) handleLiveRichInput(c *ui.Context, p *theme.Palette, t *docTab, ev ui.InputEvent) bool {
	ed := &t.liveRich
	invalidate := func() {
		if w.win != nil {
			w.win.Invalidate()
		}
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		for i, g := range ed.geom.lines {
			if g.taskRect.W > 0 && pointInRect(ev.X, ev.Y, g.taskRect) {
				if ed.toggleTask(i) {
					invalidate()
				}
				return true
			}
		}
		if idx, ok := ed.IndexForPoint(ui.Point{X: ev.X, Y: ev.Y}); ok {
			total := utf16LenString(ed.doc.visibleText())
			idx = max(0, min(idx, total))
			pos := ed.doc.posAtUTF16(idx)
			ed.drag = true
			ed.typingSet = false
			if ev.Mods&ui.Shift != 0 {
				ed.caret = pos
			} else {
				ed.caret = pos
				ed.anchor = pos
			}
			invalidate()
		}
		return true
	case ui.InputPointerMove:
		if ed.drag && ev.Button == 0 {
			if idx, ok := ed.IndexForPoint(ui.Point{X: ev.X, Y: ev.Y}); ok {
				total := utf16LenString(ed.doc.visibleText())
				idx = max(0, min(idx, total))
				ed.caret = ed.doc.posAtUTF16(idx)
				invalidate()
			}
		}
		return true
	case ui.InputPointerUp:
		ed.drag = false
		return true
	case ui.InputText:
		if t.st.ReadOnly {
			return true
		}
		ed.replaceSelectionText(ev.Text)
		invalidate()
		return true
	case ui.InputCompose:
		if t.st.ReadOnly {
			return true
		}
		ed.SetMarkedText(nil, ev.Text, ui.TextInputRange{Start: ev.Caret, End: ev.Caret})
		invalidate()
		return true
	case ui.InputCommand:
		return w.handleLiveRichCommand(c, t, ev.Text)
	case ui.InputKeyDown:
		mod := w.liveShortcutMod()
		cmd := ev.Mods&mod != 0
		shift := ev.Mods&ui.Shift != 0
		keep := shift
		if cmd {
			if shift && ev.Key == ui.KeyX {
				ed.toggleInline(liveFmtStrike)
				ed.pendingFocus = true
				invalidate()
				return true
			}
			switch ev.Key {
			case ui.KeyA:
				if len(ed.doc.Lines) > 0 {
					ed.anchor = livePos{Line: 0, Col: 0}
					last := len(ed.doc.Lines) - 1
					ed.caret = livePos{Line: last, Col: len(ed.doc.lineRunes(last))}
					ed.typingSet = false
					invalidate()
				}
				return true
			case ui.KeyC:
				if sel := ed.selectedText(); sel != "" {
					c.WriteClipboard(sel)
				}
				return true
			case ui.KeyX:
				if t.st.ReadOnly {
					return true
				}
				if sel := ed.selectedText(); sel != "" {
					c.WriteClipboard(sel)
					ed.replaceSelectionText("")
					invalidate()
				}
				return true
			case ui.KeyV:
				if t.st.ReadOnly {
					return true
				}
				text := strings.ReplaceAll(strings.ReplaceAll(c.ReadClipboard(), "\r\n", "\n"), "\r", "\n")
				ed.replaceSelectionText(text)
				invalidate()
				return true
			case ui.KeyB:
				ed.toggleInline(liveFmtBold)
				ed.pendingFocus = true
				invalidate()
				return true
			case ui.KeyI:
				ed.toggleInline(liveFmtItalic)
				ed.pendingFocus = true
				invalidate()
				return true
			case ui.KeyE:
				ed.toggleInline(liveFmtCode)
				ed.pendingFocus = true
				invalidate()
				return true
			case ui.KeyK:
				ed.toggleInline(liveFmtLink)
				ed.pendingFocus = true
				invalidate()
				return true
			case ui.KeyZ:
				if shift {
					ed.redoEdit()
				} else {
					ed.undoEdit()
				}
				invalidate()
				return true
			case ui.KeyY:
				ed.redoEdit()
				invalidate()
				return true
			}
		}
		switch ev.Key {
		case ui.KeyEscape:
			w.finishLiveEdit(t)
			return true
		case ui.KeyEnter:
			if t.st.ReadOnly {
				return true
			}
			if ed.doc.Kind == liveDocHeading {
				w.insertParagraphAfterLiveHeading(t)
				return true
			}
			ed.insertNewline()
			invalidate()
			return true
		case ui.KeyBackspace:
			if !t.st.ReadOnly {
				ed.deleteBackward()
				invalidate()
			}
			return true
		case ui.KeyDelete:
			if !t.st.ReadOnly {
				ed.deleteForward()
				invalidate()
			}
			return true
		case ui.KeyLeft:
			ed.moveHorizontal(-1, keep)
			invalidate()
			return true
		case ui.KeyRight:
			ed.moveHorizontal(1, keep)
			invalidate()
			return true
		case ui.KeyUp:
			ed.moveVertical(-1, keep)
			invalidate()
			return true
		case ui.KeyDown:
			ed.moveVertical(1, keep)
			invalidate()
			return true
		case ui.KeyHome:
			if len(ed.doc.Lines) > 0 {
				p := ed.doc.clampPos(ed.caret)
				ed.moveCaret(livePos{Line: p.Line, Col: 0}, keep)
				invalidate()
			}
			return true
		case ui.KeyEnd:
			if len(ed.doc.Lines) > 0 {
				p := ed.doc.clampPos(ed.caret)
				ed.moveCaret(livePos{Line: p.Line, Col: len(ed.doc.lineRunes(p.Line))}, keep)
				invalidate()
			}
			return true
		}
	}
	return false
}

func (w *Workbench) handleLiveRichCommand(c *ui.Context, t *docTab, cmd string) bool {
	ed := &t.liveRich
	invalidate := func() {
		if w.win != nil {
			w.win.Invalidate()
		}
	}
	switch cmd {
	case "copy":
		if sel := ed.selectedText(); sel != "" {
			c.WriteClipboard(sel)
		}
	case "cut":
		if t.st.ReadOnly {
			return true
		}
		if sel := ed.selectedText(); sel != "" {
			c.WriteClipboard(sel)
			ed.replaceSelectionText("")
			invalidate()
		}
	case "paste":
		if t.st.ReadOnly {
			return true
		}
		text := strings.ReplaceAll(strings.ReplaceAll(c.ReadClipboard(), "\r\n", "\n"), "\r", "\n")
		ed.replaceSelectionText(text)
		invalidate()
	case "selectAll":
		if len(ed.doc.Lines) > 0 {
			ed.anchor = livePos{Line: 0, Col: 0}
			last := len(ed.doc.Lines) - 1
			ed.caret = livePos{Line: last, Col: len(ed.doc.lineRunes(last))}
			ed.typingSet = false
			invalidate()
		}
	case "undo":
		ed.undoEdit()
		invalidate()
	case "redo":
		ed.redoEdit()
		invalidate()
	case "delete":
		if !t.st.ReadOnly {
			if ed.hasSelection() {
				ed.replaceSelectionText("")
			} else {
				ed.deleteForward()
			}
			invalidate()
		}
	case "bold":
		ed.toggleInline(liveFmtBold)
		ed.pendingFocus = true
		invalidate()
	case "italic":
		ed.toggleInline(liveFmtItalic)
		ed.pendingFocus = true
		invalidate()
	case "strikethrough":
		ed.toggleInline(liveFmtStrike)
		ed.pendingFocus = true
		invalidate()
	default:
		return false
	}
	return true
}

func (w *Workbench) insertParagraphAfterLiveHeading(t *docTab) {
	if t == nil || t.st == nil || t.st.ReadOnly {
		return
	}
	if t.liveActive {
		w.syncLiveRich(t)
	}
	end := min(t.liveEnd, len(t.st.Buffer.String()))
	w.finishLiveEdit(t)
	old := t.st.Buffer.String()
	updated := old[:end] + "\n\n" + old[end:]
	t.st.Buffer.Edit(textEdit(old, updated))
	t.preview = false
}

// liveSlashQuery finds a trailing /command being typed on the current line.
func liveSlashQueryInLine(line string, caretCol int) (startCol int, query string, ok bool) {
	rs := []rune(line)
	if caretCol < 0 || caretCol > len(rs) {
		return 0, "", false
	}
	start := caretCol
	for start > 0 && rs[start-1] != ' ' && rs[start-1] != '\t' && rs[start-1] != '\n' {
		start--
	}
	prefix := string(rs[start:caretCol])
	if !strings.HasPrefix(prefix, "/") || len([]rune(prefix)) > 24 {
		return 0, "", false
	}
	q := strings.ToLower(strings.TrimPrefix(prefix, "/"))
	for _, r := range q {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return 0, "", false
		}
	}
	return start, q, true
}

var _ ui.TextInputClient = (*liveRichState)(nil)

var _ = locales.ActionDone
