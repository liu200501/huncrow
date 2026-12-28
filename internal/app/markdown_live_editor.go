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
	kind     liveLineKind
	block    liveBlockKind
	taskRect ui.Rect
}

// liveCodeCard groups the consecutive lines of one fenced code block into a
// single DeepSeek-style card, carrying the hit rect of its copy button.
type liveCodeCard struct {
	rect     ui.Rect
	copyRect ui.Rect
	code     string
	lang     string
	first    int
	last     int
}

type liveGeom struct {
	lines     []liveLineGeom
	tables    []liveTableGeom
	codeCards []liveCodeCard
	width     float32
	height    float32
}

// liveTableGeom holds the on-screen grid geometry for one rendered table.
type liveTableGeom struct {
	lineIdx int
	rect    ui.Rect
	cells   [][]ui.Rect // [row][col]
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

	codeCards []liveCodeCard
	undo      []liveUndoState
	redo      []liveUndoState

	// Active table cell editing: activeTable indexes doc.Tables; -1 means no
	// cell is active. activeCellCol is the rune caret index inside that cell.
	activeTable   int
	activeRow     int
	activeCol     int
	activeCellCol int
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
	s.clearActiveCell()
}

func (s *liveRichState) notify() {
	s.marked = false
	if s.onChange != nil {
		s.onChange()
	}
}

// afterEdit keeps the caret valid and persists the edited model.
func (s *liveRichState) afterEdit(orig livePos) {
	s.doc.normalizeLines()
	s.caret = s.doc.clampPos(s.caret)
	s.anchor = s.doc.clampPos(s.anchor)
	s.typingSet = false
	s.clearActiveCell()
	_ = orig
	s.notify()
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
	s.afterEdit(startPos)
}

// editableLine reports whether the line accepts rich text editing (code and
// table cells are edited through their own structural rules).
func (ln liveLine) editable() bool {
	return ln.Block != lvBlockCode && ln.Block != lvBlockTable && ln.Block != lvBlockRule
}

func (s *liveRichState) toggleInline(format liveFormat) {
	if s.readOnly {
		return
	}
	if s.tableActive() {
		return
	}
	p := s.doc.clampPos(s.caret)
	if !s.doc.Lines[p.Line].editable() {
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
		if !line.editable() {
			continue
		}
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
		replaceRunsRange(line, c0, c1, func(st liveRunStyle) liveRunStyle {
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

// --- table cell editing ---

func (s *liveRichState) tableDims(tid int) (cols, rows int) {
	if tid < 0 || tid >= len(s.doc.Tables) {
		return 1, 1
	}
	t := s.doc.Tables[tid]
	cols = len(t.Header)
	if cols == 0 && len(t.Rows) > 0 {
		cols = len(t.Rows[0])
	}
	if cols == 0 {
		cols = 1
	}
	return cols, 1 + len(t.Rows)
}

func cellRunsText(runs []liveRun) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// tableActive reports whether a valid table cell is being edited. The zero
// value of activeTable is 0, so bounds must be checked rather than only >= 0.
func (s *liveRichState) tableActive() bool {
	return s.activeTable >= 0 && s.activeTable < len(s.doc.Tables)
}

func (s *liveRichState) activeCellRuns() *[]liveRun {
	if !s.tableActive() {
		return nil
	}
	t := &s.doc.Tables[s.activeTable]
	if s.activeRow == 0 {
		if s.activeCol < 0 || s.activeCol >= len(t.Header) {
			return nil
		}
		return &t.Header[s.activeCol]
	}
	r := s.activeRow - 1
	if r < 0 || r >= len(t.Rows) || s.activeCol < 0 || s.activeCol >= len(t.Rows[r]) {
		return nil
	}
	return &t.Rows[r][s.activeCol]
}

func (s *liveRichState) activeCellText() string {
	runs := s.activeCellRuns()
	if runs == nil {
		return ""
	}
	return cellRunsText(*runs)
}

func (s *liveRichState) clearActiveCell() {
	s.activeTable = -1
	s.activeRow = 0
	s.activeCol = 0
	s.activeCellCol = 0
}

func (s *liveRichState) insertCellText(text string) {
	if s.readOnly {
		return
	}
	runs := s.activeCellRuns()
	if runs == nil {
		return
	}
	s.pushUndo()
	full := []rune(cellRunsText(*runs))
	col := min(len(full), max(0, s.activeCellCol))
	left := string(full[:col])
	right := string(full[col:])
	style := liveRunStyle{}
	if len(*runs) > 0 {
		style = (*runs)[0].Style
	}
	*runs = joinRuns(runsFromText(left, style), runsFromText(text, style), runsFromText(right, style))
	s.activeCellCol = col + len([]rune(text))
	s.notify()
}

func (s *liveRichState) deleteCellBackward() {
	if s.readOnly {
		return
	}
	runs := s.activeCellRuns()
	if runs == nil {
		return
	}
	full := []rune(cellRunsText(*runs))
	col := min(len(full), max(0, s.activeCellCol))
	if col == 0 {
		return
	}
	s.pushUndo()
	left := string(full[:col-1])
	right := string(full[col:])
	style := liveRunStyle{}
	if len(*runs) > 0 {
		style = (*runs)[0].Style
	}
	*runs = joinRuns(runsFromText(left, style), runsFromText(right, style))
	s.activeCellCol = col - 1
	s.notify()
}

func (s *liveRichState) deleteCellForward() {
	if s.readOnly {
		return
	}
	runs := s.activeCellRuns()
	if runs == nil {
		return
	}
	full := []rune(cellRunsText(*runs))
	col := min(len(full), max(0, s.activeCellCol))
	if col >= len(full) {
		return
	}
	s.pushUndo()
	left := string(full[:col])
	right := string(full[col+1:])
	style := liveRunStyle{}
	if len(*runs) > 0 {
		style = (*runs)[0].Style
	}
	*runs = joinRuns(runsFromText(left, style), runsFromText(right, style))
	s.notify()
}

func (s *liveRichState) moveCell(dc, dr int) {
	cols, rows := s.tableDims(s.activeTable)
	c := s.activeCol + dc
	r := s.activeRow + dr
	if c < 0 {
		c = cols - 1
		r--
	}
	if c >= cols {
		c = 0
		r++
	}
	if r < 0 {
		r = 0
	}
	if r >= rows {
		r = rows - 1
	}
	s.activeCol, s.activeRow = c, r
	if runs := s.activeCellRuns(); runs != nil {
		s.activeCellCol = len([]rune(cellRunsText(*runs)))
	}
	s.notify()
}

func (s *liveRichState) cellLen() int {
	if runs := s.activeCellRuns(); runs != nil {
		return len([]rune(cellRunsText(*runs)))
	}
	return 0
}

func (s *liveRichState) cellMoveHorizontal(dir int) {
	n := s.cellLen()
	s.activeCellCol = min(n, max(0, s.activeCellCol+dir))
}

func (s *liveRichState) cellMoveVertical(dir int) {
	s.moveCell(0, dir)
}

func (s *liveRichState) cellHome() {
	s.activeCellCol = 0
}

func (s *liveRichState) cellEnd() {
	s.activeCellCol = s.cellLen()
}

// blockRange returns the [start,end] line range of the logical block
// (BlockID) containing line.
func (d liveRichDoc) blockRange(line int) (int, int) {
	if len(d.Lines) == 0 {
		return 0, 0
	}
	bid := d.Lines[line].BlockID
	start := line
	for start > 0 && d.Lines[start-1].BlockID == bid {
		start--
	}
	end := line
	for end < len(d.Lines)-1 && d.Lines[end+1].BlockID == bid {
		end++
	}
	return start, end
}

func (s *liveRichState) applyBlockFormat(format liveFormat) {
	if s.readOnly {
		return
	}
	// While a table cell is active, block-level formats must not mutate the
	// table row or turn it into a list/heading/quote.
	if s.tableActive() {
		return
	}
	p := s.doc.clampPos(s.caret)
	start, end := s.doc.blockRange(p.Line)
	if start > end {
		return
	}
	// Code, table and rule lines cannot be converted into headings/lists/quotes;
	// leaving their structural kind intact is the safe ArcMD behaviour here.
	if anchor := s.doc.Lines[p.Line]; anchor.Block == lvBlockCode ||
		anchor.Block == lvBlockTable || anchor.Block == lvBlockRule {
		return
	}
	switch format {
	case liveFmtHeading1, liveFmtHeading2:
		level := 1
		if format == liveFmtHeading2 {
			level = 2
		}
		already := true
		for i := start; i <= end; i++ {
			if s.doc.Lines[i].Block != lvBlockHeading || s.doc.Lines[i].Level != level {
				already = false
			}
		}
		s.pushUndo()
		newID := s.doc.newBlockID()
		for i := start; i <= end; i++ {
			ln := &s.doc.Lines[i]
			if already {
				ln.Block = lvBlockPara
				ln.Level = 0
				ln.Kind = lvPlain
				ln.ParaBreak = false
			} else {
				ln.Block = lvBlockHeading
				ln.Level = level
				ln.Kind = lvPlain
			}
			ln.BlockID = newID
		}
	case liveFmtBullet, liveFmtNumbered, liveFmtTask:
		target := lvBullet
		if format == liveFmtNumbered {
			target = lvNumbered
		} else if format == liveFmtTask {
			target = lvTask
		}
		already := true
		for i := start; i <= end; i++ {
			if s.doc.Lines[i].Block != lvBlockList || s.doc.Lines[i].Kind != target {
				already = false
			}
		}
		s.pushUndo()
		newID := s.doc.newBlockID()
		for i := start; i <= end; i++ {
			ln := &s.doc.Lines[i]
			if already {
				ln.Block = lvBlockPara
				ln.Kind = lvPlain
				ln.Depth = 0
				ln.Item = false
				ln.Contin = false
				ln.ParaBreak = false
				ln.Number = 0
				ln.Checked = false
			} else {
				ln.Block = lvBlockList
				ln.Kind = target
				ln.Item = true
				ln.Contin = false
				ln.Depth = 0
				ln.Checked = false
				ln.ParaBreak = false
				if target == lvTask {
					ln.Checked = false
				}
				if target == lvNumbered {
					ln.Number = i - start + 1
				} else {
					ln.Number = 0
				}
			}
			ln.BlockID = newID
		}
	case liveFmtQuote:
		toPara := true
		for i := start; i <= end; i++ {
			if s.doc.Lines[i].Block != lvBlockQuote && s.doc.Lines[i].QuoteDepth == 0 {
				toPara = false
			}
		}
		s.pushUndo()
		newID := s.doc.newBlockID()
		for i := start; i <= end; i++ {
			ln := &s.doc.Lines[i]
			if toPara {
				ln.Block = lvBlockPara
				ln.Level = 0
				ln.QuoteDepth = 0
				ln.ParaBreak = false
			} else {
				ln.Block = lvBlockQuote
				ln.QuoteDepth = 1
			}
			ln.BlockID = newID
		}
	case liveFmtCodeBlock:
		toCode := true
		for i := start; i <= end; i++ {
			if s.doc.Lines[i].Block != lvBlockCode {
				toCode = false
			}
		}
		s.pushUndo()
		if toCode {
			for i := start; i <= end; i++ {
				ln := &s.doc.Lines[i]
				ln.Block = lvBlockPara
				ln.Lang = ""
			}
		} else {
			for i := start; i <= end; i++ {
				ln := &s.doc.Lines[i]
				ln.Block = lvBlockCode
				if ln.Lang == "" {
					ln.Lang = ""
				}
			}
		}
	}
	s.afterEdit(p)
}

func (s *liveRichState) toggleTask(lineIdx int) bool {
	if s.readOnly || lineIdx < 0 || lineIdx >= len(s.doc.Lines) {
		return false
	}
	if s.doc.Lines[lineIdx].Kind != lvTask {
		return false
	}
	s.pushUndo()
	s.doc.Lines[lineIdx].Checked = !s.doc.Lines[lineIdx].Checked
	s.notify()
	return true
}

func (s *liveRichState) moveCaret(pos livePos, keepSelection bool) {
	if len(s.doc.Lines) == 0 {
		return
	}
	pos = s.doc.clampPos(pos)
	s.caret = pos
	if !keepSelection {
		s.anchor = pos
	}
	s.typingSet = false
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

// demoteLine turns a structured line into a plain paragraph, dropping its
// block/list context.
func (s *liveRichState) demoteLine(i int) {
	ln := &s.doc.Lines[i]
	ln.Block = lvBlockPara
	ln.Kind = lvPlain
	ln.Level = 0
	ln.Depth = 0
	ln.Number = 0
	ln.Checked = false
	ln.QuoteDepth = 0
	ln.Item = false
	ln.Contin = false
	ln.ParaBreak = false
	// Leaving a list/heading/quote: the line becomes its own logical block so
	// it does not serialize as a continuation of the former group.
	s.doc.assignNewBlockID(i)
}

// enterAtCaret implements the ArcMD Enter rules per block kind.
func (s *liveRichState) enterAtCaret() {
	if s.readOnly {
		return
	}
	p := s.doc.clampPos(s.caret)
	ln := s.doc.Lines[p.Line]
	style := styleAtRuns(ln.Runs, p.Col)

	switch ln.Block {
	case lvBlockCode:
		s.pushUndo()
		s.doc.replaceRangePos(p, p, "\n", liveRunStyle{})
		s.caret = livePos{Line: p.Line + 1, Col: 0}
		s.anchor = s.caret
		s.afterEdit(p)
		return
	case lvBlockList:
		if strings.TrimSpace(ln.RunsText()) == "" {
			s.pushUndo()
			s.demoteLine(p.Line)
			s.afterEdit(p)
			return
		}
		s.pushUndo()
		s.doc.replaceRangePos(p, p, "\n", style)
		if p.Line+1 < len(s.doc.Lines) {
			nl := s.doc.Lines[p.Line+1]
			nl.Block = lvBlockList
			nl.Kind = ln.Kind
			nl.Depth = ln.Depth
			nl.Item = true
			nl.Contin = false
			nl.Number = ln.Number + 1
			nl.Checked = false
			nl.ParaBreak = false
			s.doc.Lines[p.Line+1] = nl
			// A fresh item is its own logical block; the source item keeps its ID.
			s.doc.assignNewBlockID(p.Line + 1)
			s.renumberOrdered(p.Line + 1)
		}
		s.caret = livePos{Line: p.Line + 1, Col: 0}
		s.anchor = s.caret
		s.afterEdit(p)
		return
	case lvBlockQuote:
		if strings.TrimSpace(ln.RunsText()) == "" {
			s.pushUndo()
			s.demoteLine(p.Line)
			s.afterEdit(p)
			return
		}
		s.pushUndo()
		s.doc.replaceRangePos(p, p, "\n", style)
		if p.Line+1 < len(s.doc.Lines) {
			nl := s.doc.Lines[p.Line+1]
			nl.Block = lvBlockQuote
			nl.Level = ln.Level
			nl.Kind = lvPlain
			nl.Item = false
			nl.Contin = false
			nl.Number = 0
			nl.Checked = false
			nl.ParaBreak = false
			nl.BlockID = s.doc.newBlockID()
			s.doc.Lines[p.Line+1] = nl
		}
		s.caret = livePos{Line: p.Line + 1, Col: 0}
		s.anchor = s.caret
		s.afterEdit(p)
		return
	case lvBlockHeading:
		s.pushUndo()
		s.doc.replaceRangePos(p, p, "\n", style)
		if p.Line+1 < len(s.doc.Lines) {
			nl := s.doc.Lines[p.Line+1]
			nl.Block = lvBlockPara
			nl.Level = 0
			nl.Kind = lvPlain
			nl.Depth = 0
			nl.Item = false
			nl.Contin = false
			nl.Number = 0
			nl.Checked = false
			nl.ParaBreak = false
			nl.BlockID = s.doc.newBlockID()
			s.doc.Lines[p.Line+1] = nl
		}
		s.caret = livePos{Line: p.Line + 1, Col: 0}
		s.anchor = s.caret
		s.afterEdit(p)
		return
	default:
		s.pushUndo()
		s.doc.replaceRangePos(p, p, "\n", style)
		if p.Line+1 < len(s.doc.Lines) {
			s.doc.assignNewBlockID(p.Line + 1)
		}
		s.afterEdit(p)
	}
}

// renumberOrdered rewrites the Number of consecutive sibling numbered items
// at the same list depth, so continuing a numbered list never repeats a digit.
func (s *liveRichState) renumberOrdered(from int) {
	if from < 0 || from >= len(s.doc.Lines) {
		return
	}
	base := s.doc.Lines[from]
	if base.Kind != lvNumbered {
		return
	}
	n := base.Number
	if n <= 0 {
		n = 1
	}
	for i := from; i < len(s.doc.Lines); i++ {
		ln := &s.doc.Lines[i]
		if ln.Block != lvBlockList {
			break
		}
		if ln.Depth < base.Depth {
			break
		}
		if ln.Depth > base.Depth || ln.Contin {
			continue
		}
		if ln.Kind != lvNumbered {
			continue
		}
		ln.Number = n
		n++
	}
}

// deleteBackward implements the ArcMD Backspace rules: at the line start a
// structured line is demoted or outdented before any text merge happens.
func (s *liveRichState) deleteBackward() {
	if s.readOnly {
		return
	}
	if s.hasSelection() {
		s.replaceSelectionText("")
		return
	}
	p := s.doc.clampPos(s.caret)
	ln := s.doc.Lines[p.Line]
	if p.Col == 0 {
		switch ln.Block {
		case lvBlockList:
			s.pushUndo()
			if ln.Depth > 0 {
				s.doc.Lines[p.Line].Depth--
			} else {
				s.demoteLine(p.Line)
			}
			s.afterEdit(p)
			return
		case lvBlockHeading, lvBlockQuote:
			s.pushUndo()
			s.demoteLine(p.Line)
			s.afterEdit(p)
			return
		}
	}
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

func (s *liveRichState) indentLine() {
	if s.readOnly {
		return
	}
	p := s.doc.clampPos(s.caret)
	ln := s.doc.Lines[p.Line]
	if ln.Block == lvBlockCode {
		s.pushUndo()
		s.doc.replaceRangePos(p, p, "  ", liveRunStyle{})
		s.afterEdit(p)
		return
	}
	if ln.Block == lvBlockList {
		s.pushUndo()
		s.doc.Lines[p.Line].Depth++
		s.afterEdit(p)
		return
	}
	s.pushUndo()
	s.doc.replaceRangePos(p, p, "  ", liveRunStyle{})
	s.afterEdit(p)
}

func (s *liveRichState) outdentLine() {
	if s.readOnly {
		return
	}
	p := s.doc.clampPos(s.caret)
	ln := s.doc.Lines[p.Line]
	if ln.Block != lvBlockList {
		return
	}
	s.pushUndo()
	if ln.Depth > 0 {
		s.doc.Lines[p.Line].Depth--
	} else {
		s.demoteLine(p.Line)
	}
	s.afterEdit(p)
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

func (s *liveRichState) lineSpans(p *theme.Palette, line liveLine) ([]ui.Span, ui.Font, float32, float32, float32) {
	th := theme.Markdown(p, 0, theme.CodeFont)
	baseSize := th.FontSize
	baseWeight := 0 // regular; 0 resolves to the 400 default weight
	lineHeight := th.LineHeight
	baseColor := th.Text
	family := ""
	textX := float32(0)
	listIndent := baseSize * th.ListIndent
	// Quote indent applies to every block type (paragraph/list/code/heading)
	// that lives inside one or more quotes, not only to Block==Quote lines.
	quoteX := baseSize * th.ListIndent * float32(line.QuoteDepth)
	switch line.Block {
	case lvBlockHeading:
		h := th.Headings[headingLevel(line.Level)-1]
		baseSize = baseSize * h.Size
		baseWeight = h.Weight
		baseColor = h.Color
		textX = quoteX
	case lvBlockCode:
		baseSize = th.FontSize * th.CodeSize
		lineHeight = th.CodeLineHeight
		family = th.CodeFont
		textX = quoteX + baseSize*th.CodeSize
	case lvBlockList:
		markerX := quoteX + listIndent*float32(line.Depth)
		switch line.Kind {
		case lvTask, lvNumbered:
			textX = markerX + baseSize*1.8
		default:
			textX = markerX + baseSize*1.4
		}
	default:
		textX = quoteX
	}
	if line.QuoteDepth > 0 && line.Block != lvBlockHeading {
		baseColor = th.QuoteText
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
			sp.Color = th.Link
			sp.Underline = true
		}
		if run.Style.Code {
			sp.Font = th.CodeFont
			sp.Size = baseSize * 0.92
			sp.Background = p.InsetChrome()
			sp.Radius = theme.RadiusXS
			sp.PaddingX = baseSize * 0.3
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
		s.doc.Lines = []liveLine{{Block: lvBlockPara}}
		s.doc.syncTableOf()
	}
	geom := liveGeom{width: width}
	th := theme.Markdown(p, 0, theme.CodeFont)
	total := float32(2)
	i := 0
	for i < len(s.doc.Lines) {
		line := s.doc.Lines[i]
		if line.Block == lvBlockTable {
			cols, rows := s.tableDims(line.TableIdx)
			_, _, size, lineH, textX := s.lineSpans(p, line)
			rowH := size*lineH + 2*size*th.TableCellPadding[1]
			totalH := float32(rows) * rowH
			x := textX
			y := total
			colW := (width - x) / float32(cols)
			tg := liveTableGeom{lineIdx: i, rect: ui.Rect{X: x, Y: y, W: width - x, H: totalH}}
			tg.cells = make([][]ui.Rect, rows)
			for r := 0; r < rows; r++ {
				tg.cells[r] = make([]ui.Rect, cols)
				for c := 0; c < cols; c++ {
					tg.cells[r][c] = ui.Rect{X: x + float32(c)*colW, Y: y + float32(r)*rowH, W: colW, H: rowH}
				}
			}
			geom.tables = append(geom.tables, tg)
			geom.lines = append(geom.lines, liveLineGeom{layout: nil, x: x, y: y, w: width - x, h: totalH, size: size, block: line.Block})
			total = y + totalH + 2
			i++
			continue
		}
		if line.Block == lvBlockCode {
			// Group consecutive code lines sharing the same BlockID into one card.
			j := i
			for j+1 < len(s.doc.Lines) && s.doc.Lines[j+1].Block == lvBlockCode &&
				s.doc.Lines[j+1].BlockID == line.BlockID {
				j++
			}
			_, _, firstSize, _, _ := s.lineSpans(p, line)
			headerH := firstSize * 1.7
			pad := th.CodeBlockPadding * firstSize
			cardTop := total
			y := cardTop + headerH + pad
			var code strings.Builder
			lang := line.Lang
			for k := i; k <= j; k++ {
				cl := s.doc.Lines[k]
				spans, font, size, lineH, textX := s.lineSpans(p, cl)
				textW := width - textX
				if textW < 40 {
					textW = 40
				}
				layout := ui.ShapeRichText(spans, font, textW)
				_, h := layout.Size()
				if h <= 0 {
					h = size * lineH
				}
				geom.lines = append(geom.lines, liveLineGeom{layout: layout, x: textX, y: y, w: textW, h: h, size: size, block: line.Block})
				y += h
				code.WriteString(cl.RunsText())
				if k < j {
					code.WriteByte('\n')
				}
				if cl.Lang != "" {
					lang = cl.Lang
				}
			}
			cardBottom := y + pad
			quoteX := th.FontSize * th.ListIndent * float32(line.QuoteDepth)
			cardRect := ui.Rect{X: quoteX, Y: cardTop, W: width - quoteX, H: cardBottom - cardTop}
			copyW := firstSize * 3.2
			copyRect := ui.Rect{X: cardRect.W - copyW - pad, Y: (headerH - firstSize) / 2, W: copyW, H: firstSize}
			geom.codeCards = append(geom.codeCards, liveCodeCard{
				rect: cardRect, copyRect: copyRect, code: code.String(), lang: lang, first: i, last: j,
			})
			total = cardBottom + 2
			i = j + 1
			continue
		}
		// Normal line.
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
		switch line.Block {
		case lvBlockHeading:
			top, bottom = 0, 6
		case lvBlockRule:
			h = size * 0.8
		}
		y := total + top
		lg := liveLineGeom{layout: layout, x: textX, y: y, w: textW, h: h, size: size, kind: line.Kind, block: line.Block}
		if line.Block == lvBlockList && line.Kind == lvTask {
			boxSize := size
			markerX := textX - size*1.4
			lg.taskRect = ui.Rect{X: markerX, Y: y + max(0, (h-boxSize)/2), W: boxSize, H: boxSize}
		}
		geom.lines = append(geom.lines, lg)
		total = y + h + bottom
		i++
	}
	geom.height = total
	s.geom = geom
	s.codeCards = geom.codeCards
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
		th := theme.Markdown(p, 0, theme.CodeFont)
		// Code block cards: geometry was grouped and reserved in rebuildLayout;
		// here we only paint the rounded card, header strip and copy button.
		for _, card := range ed.geom.codeCards {
			cardRect := ui.Rect{X: r.X + card.rect.X, Y: r.Y + card.rect.Y, W: card.rect.W, H: card.rect.H}
			firstSize := ed.geom.lines[card.first].size
			pad := th.CodeBlockPadding * firstSize
			headerH := firstSize * 1.7
			pt.Fill(cardRect, th.CodeBlockBackground, th.CodeBlockRadius)
			pt.Stroke(cardRect, th.CodeBlockBorder, th.CodeBlockRadius, theme.Hairline)
			headRect := ui.Rect{X: cardRect.X, Y: cardRect.Y, W: cardRect.W, H: headerH}
			pt.Fill(headRect, p.Elev, th.CodeBlockRadius)
			label := card.lang
			if label == "" {
				label = "text"
			}
			pt.Text(cardRect.X+pad, cardRect.Y+(headerH-firstSize)/2, label, firstSize, p.Text3)
			copyRect := ui.Rect{X: cardRect.X + card.copyRect.X, Y: cardRect.Y + card.copyRect.Y, W: card.copyRect.W, H: card.copyRect.H}
			pt.Fill(copyRect, p.Hover.Over(p.Elev), theme.RadiusXS)
			pt.Stroke(copyRect, p.Line, theme.RadiusXS, theme.Hairline)
			pt.Text(copyRect.X, copyRect.Y, locales.ActionCopy(), firstSize, p.Text3)
		}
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
					pt.Fill(ui.Rect{X: r.X + g.x + rr.X, Y: r.Y + g.y + rr.Y, W: rr.W, H: rr.H}, p.Select, 0)
				}
			}
		}
		for i, g := range ed.geom.lines {
			line := ed.doc.Lines[i]
			switch line.Block {
			case lvBlockList:
				switch line.Kind {
				case lvTask:
					box := ui.Rect{X: r.X + g.taskRect.X, Y: r.Y + g.taskRect.Y, W: g.taskRect.W, H: g.taskRect.H}
					pt.Fill(box, p.Base, theme.RadiusCheck)
					if line.Checked {
						pt.Fill(box, p.Accent, theme.RadiusCheck)
						pt.Line(box.X+box.W*0.25, box.Y+box.H*0.55, box.X+box.W*0.42, box.Y+box.H*0.75, 1.6, p.OnAccent)
						pt.Line(box.X+box.W*0.42, box.Y+box.H*0.75, box.X+box.W*0.75, box.Y+box.H*0.28, 1.6, p.OnAccent)
					} else {
						pt.Stroke(box, p.Text3, theme.RadiusCheck, 1.2)
					}
				case lvNumbered:
					num := line.Number
					if num <= 0 {
						num = i + 1
					}
					pt.Text(r.X+g.x-g.size*1.8,
						r.Y+g.y+max(0, (g.h-g.size*1.3)/2), fmt.Sprintf("%d.", num), g.size, p.Text2)
				default:
					pt.Text(r.X+g.x-g.size*1.0,
						r.Y+g.y+max(0, (g.h-g.size*1.3)/2), "•", g.size, p.AccentText)
				}
			case lvBlockRule:
				pt.Line(r.X, r.Y+g.y+g.h/2, r.X+r.W, r.Y+g.y+g.h/2, theme.Hairline, p.Line)
			}
			for q := 1; q <= line.QuoteDepth; q++ {
				barX := r.X + g.size*th.ListIndent*float32(q-1)
				pt.Fill(ui.Rect{X: barX, Y: r.Y + g.y, W: theme.MarkdownQuoteBarWidth, H: g.h}, p.Accent, theme.RadiusXS)
			}
			if g.layout != nil {
				pt.TextLayout(g.layout, r.X+g.x, r.Y+g.y, p.Text)
			}
		}
		ed.drawLiveTables(pt, r, p)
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

// drawLiveTables renders each parsed table as a real grid: header row tinted
// and bold, cell borders, per-cell rich text, never exposing pipe syntax.
func (ed *liveRichState) drawLiveTables(pt *ui.Painter, r ui.Rect, p *theme.Palette) {
	th := theme.Markdown(p, 0, theme.CodeFont)
	for _, tg := range ed.geom.tables {
		if tg.lineIdx < 0 || tg.lineIdx >= len(ed.doc.Lines) {
			continue
		}
		tid := ed.doc.Lines[tg.lineIdx].TableIdx
		if tid < 0 || tid >= len(ed.doc.Tables) {
			continue
		}
		table := ed.doc.Tables[tid]
		rows := len(tg.cells)
		if rows == 0 || len(tg.cells[0]) == 0 {
			continue
		}
		cols := len(tg.cells[0])
		size := ed.geom.lines[tg.lineIdx].size
		padX := th.TableCellPadding[0] * size
		padY := th.TableCellPadding[1] * size
		outer := ui.Rect{X: r.X + tg.rect.X, Y: r.Y + tg.rect.Y, W: tg.rect.W, H: tg.rect.H}

		cellRuns := func(row, col int) []liveRun {
			if row == 0 {
				if col < len(table.Header) {
					return table.Header[col]
				}
				return nil
			}
			rr := row - 1
			if rr >= 0 && rr < len(table.Rows) && col < len(table.Rows[rr]) {
				return table.Rows[rr][col]
			}
			return nil
		}

		// Row backgrounds: header tint, alternating body stripe.
		for row := 0; row < rows; row++ {
			for col := 0; col < cols; col++ {
				cell := tg.cells[row][col]
				rect := ui.Rect{X: r.X + cell.X, Y: r.Y + cell.Y, W: cell.W, H: cell.H}
				switch {
				case row == 0:
					pt.Fill(rect, th.TableHeader, 0)
				case row%2 == 0:
					pt.Fill(rect, th.TableStripe, 0)
				}
				if ed.activeTable == tid && ed.activeRow == row && ed.activeCol == col {
					pt.Fill(rect, p.Select, 0)
				}
			}
		}

		// Grid borders.
		for row := 0; row <= rows; row++ {
			y := r.Y + tg.rect.Y + float32(row)*tg.cells[0][0].H
			pt.Line(outer.X, y, outer.X+outer.W, y, theme.Hairline, th.TableBorder)
		}
		for col := 0; col <= cols; col++ {
			x := r.X + tg.rect.X + float32(col)*tg.cells[0][0].W
			pt.Line(x, outer.Y, x, outer.Y+outer.H, theme.Hairline, th.TableBorder)
		}

		// Cell text.
		for row := 0; row < rows; row++ {
			for col := 0; col < cols; col++ {
				runs := cellRuns(row, col)
				cell := tg.cells[row][col]
				rect := ui.Rect{X: r.X + cell.X, Y: r.Y + cell.Y, W: cell.W, H: cell.H}
				baseWeight := 0
				if row == 0 {
					baseWeight = th.StrongWeight
				}
				spans := make([]ui.Span, 0, len(runs))
				for _, run := range runs {
					if run.Text == "" {
						continue
					}
					sp := ui.Span{Text: run.Text, Size: size, Weight: baseWeight, Color: p.Text}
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
						sp.Color = th.Link
						sp.Underline = true
					}
					if run.Style.Code {
						sp.Font = th.CodeFont
						sp.Size = size * 0.92
						sp.Background = p.InsetChrome()
						sp.Radius = theme.RadiusXS
					}
					spans = append(spans, sp)
				}
				if len(spans) == 0 {
					spans = append(spans, ui.Span{Text: " ", Size: size, Weight: baseWeight, Color: p.Text})
				}
				font := ui.Font{Size: size, Weight: baseWeight, LineHeight: th.LineHeight}
				layout := ui.ShapeRichText(spans, font, rect.W-2*padX)
				pt.TextLayout(layout, rect.X+padX, rect.Y+padY, p.Text)
				if ed.activeTable == tid && ed.activeRow == row && ed.activeCol == col && ed.focused {
					full := []rune(cellRunsText(runs))
					col := min(len(full), max(0, ed.activeCellCol))
					cr := layout.Caret(utf16LenRunes(full[:col]))
					pt.Fill(ui.Rect{X: rect.X + padX + cr.X, Y: rect.Y + padY + cr.Y, W: 1.5, H: cr.H}, p.Accent, 0)
				}
			}
		}
	}
}

// --- input handling ---

func pointInRect(x, y float32, r ui.Rect) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

// hitTableCell returns the document TableIdx and cell row/col under the point,
// or ok=false when the point is outside every table cell.
func (ed *liveRichState) hitTableCell(x, y float32) (tid, row, col int, ok bool) {
	for _, tg := range ed.geom.tables {
		if tg.lineIdx < 0 || tg.lineIdx >= len(ed.doc.Lines) {
			continue
		}
		tid := ed.doc.Lines[tg.lineIdx].TableIdx
		for r, rowCells := range tg.cells {
			for c, cell := range rowCells {
				if pointInRect(x, y, cell) {
					return tid, r, c, true
				}
			}
		}
	}
	return -1, 0, 0, false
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
		for _, card := range ed.codeCards {
			hit := ui.Rect{
				X: card.rect.X + card.copyRect.X, Y: card.rect.Y + card.copyRect.Y,
				W: card.copyRect.W, H: card.copyRect.H,
			}
			if pointInRect(ev.X, ev.Y, hit) {
				c.WriteClipboard(card.code)
				invalidate()
				return true
			}
		}
		if tid, row, col, ok := ed.hitTableCell(ev.X, ev.Y); ok {
			if !t.st.ReadOnly {
				ed.activeTable = tid
				ed.activeRow = row
				ed.activeCol = col
				if runs := ed.activeCellRuns(); runs != nil {
					ed.activeCellCol = len([]rune(cellRunsText(*runs)))
				}
			}
			invalidate()
			return true
		}
		for i, g := range ed.geom.lines {
			if g.taskRect.W > 0 && pointInRect(ev.X, ev.Y, g.taskRect) {
				if ed.toggleTask(i) {
					invalidate()
				}
				return true
			}
		}
		if idx, ok := ed.IndexForPoint(ui.Point{X: ev.X, Y: ev.Y}); ok {
			ed.clearActiveCell()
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
		if ed.tableActive() {
			ed.insertCellText(ev.Text)
		} else {
			ed.replaceSelectionText(ev.Text)
		}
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
		case ui.KeyEnter:
			if t.st.ReadOnly {
				return true
			}
			if ed.tableActive() {
				ed.moveCell(0, 1)
			} else {
				ed.enterAtCaret()
			}
			invalidate()
			return true
		case ui.KeyBackspace:
			if !t.st.ReadOnly {
				if ed.tableActive() {
					ed.deleteCellBackward()
				} else {
					ed.deleteBackward()
				}
				invalidate()
			}
			return true
		case ui.KeyDelete:
			if !t.st.ReadOnly {
				if ed.tableActive() {
					ed.deleteCellForward()
				} else {
					ed.deleteForward()
				}
				invalidate()
			}
			return true
		case ui.KeyTab:
			if t.st.ReadOnly {
				return true
			}
			if ed.tableActive() {
				if shift {
					ed.moveCell(-1, 0)
				} else {
					ed.moveCell(1, 0)
				}
			} else if shift {
				ed.outdentLine()
			} else {
				ed.indentLine()
			}
			invalidate()
			return true
		case ui.KeyLeft:
			if ed.tableActive() {
				ed.cellMoveHorizontal(-1)
			} else {
				ed.moveHorizontal(-1, keep)
			}
			invalidate()
			return true
		case ui.KeyRight:
			if ed.tableActive() {
				ed.cellMoveHorizontal(1)
			} else {
				ed.moveHorizontal(1, keep)
			}
			invalidate()
			return true
		case ui.KeyUp:
			if ed.tableActive() {
				ed.cellMoveVertical(-1)
			} else {
				ed.moveVertical(-1, keep)
			}
			invalidate()
			return true
		case ui.KeyDown:
			if ed.tableActive() {
				ed.cellMoveVertical(1)
			} else {
				ed.moveVertical(1, keep)
			}
			invalidate()
			return true
		case ui.KeyHome:
			if ed.tableActive() {
				ed.cellHome()
				invalidate()
			} else if len(ed.doc.Lines) > 0 {
				p := ed.doc.clampPos(ed.caret)
				ed.moveCaret(livePos{Line: p.Line, Col: 0}, keep)
				invalidate()
			}
			return true
		case ui.KeyEnd:
			if ed.tableActive() {
				ed.cellEnd()
				invalidate()
			} else if len(ed.doc.Lines) > 0 {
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

var _ ui.TextInputClient = (*liveRichState)(nil)
