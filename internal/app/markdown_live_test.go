package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func newLiveState(src string) liveRichState {
	return liveRichState{doc: parseLiveRichDoc(src)}
}

func TestLiveParseNestedList(t *testing.T) {
	src := "- a\n  - b\n    - c"
	st := newLiveState(src)
	if len(st.doc.Lines) != 3 {
		t.Fatalf("expected 3 list lines, got %d", len(st.doc.Lines))
	}
	if st.doc.Lines[0].Depth != 0 || st.doc.Lines[1].Depth != 1 || st.doc.Lines[2].Depth != 2 {
		t.Fatalf("depths wrong: %d %d %d", st.doc.Lines[0].Depth, st.doc.Lines[1].Depth, st.doc.Lines[2].Depth)
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "- a\n  - b\n    - c") {
		t.Fatalf("nested list roundtrip lost: %q", md)
	}
}

func TestLiveParseOrderedAndTask(t *testing.T) {
	src := "1. first\n2. second\n- [ ] todo\n- [x] done"
	st := newLiveState(src)
	if len(st.doc.Lines) != 4 {
		t.Fatalf("expected 4 lines, got %d", len(st.doc.Lines))
	}
	if st.doc.Lines[2].Kind != lvTask || st.doc.Lines[2].Checked {
		t.Fatalf("unchecked task wrong: %+v", st.doc.Lines[2])
	}
	if st.doc.Lines[3].Kind != lvTask || !st.doc.Lines[3].Checked {
		t.Fatalf("checked task wrong: %+v", st.doc.Lines[3])
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "[ ] todo") || !strings.Contains(md, "[x] done") {
		t.Fatalf("task serialization lost: %q", md)
	}
}

func TestLiveParseQuoteAndMixedContent(t *testing.T) {
	src := "> quoted paragraph\n>\n> second paragraph\n>\n> - quoted item"
	st := newLiveState(src)
	// The two plain quoted paragraphs must keep the quote block context; the
	// nested list item stays a list line and renders without a visible "-".
	var quoted, listCount int
	for _, ln := range st.doc.Lines {
		switch ln.Block {
		case lvBlockQuote:
			quoted++
		case lvBlockList:
			listCount++
		}
	}
	if quoted != 2 {
		t.Fatalf("expected 2 quoted paragraphs, got %d", quoted)
	}
	if listCount != 1 {
		t.Fatalf("expected 1 quoted list line, got %d", listCount)
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "> quoted paragraph") || !strings.Contains(md, "> second paragraph") {
		t.Fatalf("quote serialization lost: %q", md)
	}
	if strings.Contains(st.doc.plainText(), "-") {
		t.Fatalf("plain text leaks the list bullet marker: %q", st.doc.plainText())
	}
}

func TestLiveParseCodeBlock(t *testing.T) {
	src := "```go\nfmt.Println(\"hi\")\n```"
	st := newLiveState(src)
	var codeLines []liveLine
	for _, ln := range st.doc.Lines {
		if ln.Block == lvBlockCode {
			codeLines = append(codeLines, ln)
		}
	}
	if len(codeLines) != 1 || codeLines[0].Lang != "go" {
		t.Fatalf("code block parse wrong: %+v", codeLines)
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "```go") || !strings.Contains(md, "fmt.Println(\"hi\")") {
		t.Fatalf("code block serialization lost: %q", md)
	}
}

func TestLiveParseTable(t *testing.T) {
	src := "| A | B |\n|---|---|\n| 1 | 2 |"
	st := newLiveState(src)
	if len(st.doc.Tables) != 1 {
		t.Fatalf("expected one preserved table, got %d", len(st.doc.Tables))
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "| A | B |") || !strings.Contains(md, "| 1 | 2 |") {
		t.Fatalf("table serialization lost: %q", md)
	}
}

func TestLiveInlineHiddenMarkers(t *testing.T) {
	src := "**bold** and *em* and ~~st~~ and `code` and [x](https://e.example)"
	st := newLiveState(src)
	plain := st.doc.plainText()
	for _, marker := range []string{"**", "~~", "`", "](", "["} {
		if strings.Contains(plain, marker) {
			t.Fatalf("visible text leaks marker %q: %q", marker, plain)
		}
	}
	if !strings.Contains(plain, "bold") || !strings.Contains(plain, "em") || !strings.Contains(plain, "st") || !strings.Contains(plain, "code") {
		t.Fatalf("plain text lost content: %q", plain)
	}
}

func TestLiveEnterSplitsParagraph(t *testing.T) {
	st := newLiveState("helloworld")
	st.caret = livePos{Line: 0, Col: 5}
	st.anchor = st.caret
	st.enterAtCaret()
	if len(st.doc.Lines) != 2 {
		t.Fatalf("expected 2 lines after enter, got %d", len(st.doc.Lines))
	}
	if st.doc.lineText(0) != "hello" || st.doc.lineText(1) != "world" {
		t.Fatalf("split wrong: %q / %q", st.doc.lineText(0), st.doc.lineText(1))
	}
	if md := st.doc.markdown(); md != "hello\n\nworld" {
		t.Fatalf("paragraph split must serialize as hello\\n\\nworld, got %q", md)
	}
}

func TestLiveEnterTrailingLeavesBlankPara(t *testing.T) {
	st := newLiveState("hello")
	st.caret = livePos{Line: 0, Col: len("hello")}
	st.anchor = st.caret
	st.enterAtCaret()
	if md := st.doc.markdown(); md != "hello\n\n" {
		t.Fatalf("trailing enter must serialize hello\\n\\n, got %q", md)
	}
}

func TestLiveEnterAfterHeadingMakesBodyPara(t *testing.T) {
	st := newLiveState("# H")
	st.caret = livePos{Line: 0, Col: len("# H")}
	st.anchor = st.caret
	st.enterAtCaret()
	if md := st.doc.markdown(); md != "# H\n\nbody" {
		// The new body paragraph starts empty; type "body" into it.
		st.caret = livePos{Line: 1, Col: 0}
		st.anchor = st.caret
		st.replaceSelectionText("body")
		if md := st.doc.markdown(); md != "# H\n\nbody" {
			t.Fatalf("heading enter did not make a body paragraph: %q", md)
		}
	}
}

func TestLiveEnterContinuesList(t *testing.T) {
	st := newLiveState("- item")
	st.caret = livePos{Line: 0, Col: len("item")}
	st.anchor = st.caret
	st.enterAtCaret()
	if len(st.doc.Lines) != 2 {
		t.Fatalf("expected 2 list lines, got %d", len(st.doc.Lines))
	}
	second := st.doc.Lines[1]
	if second.Block != lvBlockList || second.Kind != lvBullet {
		t.Fatalf("continuation is not a bullet: %+v", second)
	}
	if second.Checked {
		t.Fatal("continued task item must start unchecked")
	}
}

func TestLiveEnterEmptyListExits(t *testing.T) {
	st := newLiveState("- ")
	st.caret = livePos{Line: 0, Col: 0}
	st.anchor = st.caret
	st.enterAtCaret()
	if st.doc.Lines[0].Block != lvBlockPara {
		t.Fatalf("empty list item did not exit to paragraph: %+v", st.doc.Lines[0])
	}
}

func TestLiveBackspaceDemotesHeadingAtStart(t *testing.T) {
	st := newLiveState("# Heading")
	st.caret = livePos{Line: 0, Col: 0}
	st.anchor = st.caret
	st.deleteBackward()
	ln := st.doc.Lines[0]
	if ln.Block != lvBlockPara || ln.Level != 0 {
		t.Fatalf("heading not demoted at line start: %+v", ln)
	}
}

func TestLiveBackspaceMergesParagraphs(t *testing.T) {
	st := newLiveState("first\n\nsecond")
	st.caret = livePos{Line: 1, Col: 0}
	st.anchor = st.caret
	st.deleteBackward()
	if len(st.doc.Lines) != 1 {
		t.Fatalf("expected merged single line, got %d", len(st.doc.Lines))
	}
	if st.doc.lineText(0) != "firstsecond" {
		t.Fatalf("merge wrong: %q", st.doc.lineText(0))
	}
}

func TestLiveTabIndentsAndOutdents(t *testing.T) {
	st := newLiveState("- item")
	st.caret = livePos{Line: 0, Col: 0}
	st.anchor = st.caret
	st.indentLine()
	if st.doc.Lines[0].Depth != 1 {
		t.Fatalf("tab did not indent: %+v", st.doc.Lines[0])
	}
	st.outdentLine()
	if st.doc.Lines[0].Depth != 0 {
		t.Fatalf("shift-tab did not outdent: %+v", st.doc.Lines[0])
	}
	st.outdentLine()
	if st.doc.Lines[0].Block != lvBlockPara {
		t.Fatalf("outdent at depth 0 did not exit list: %+v", st.doc.Lines[0])
	}
}

func TestLiveInlineToggleBold(t *testing.T) {
	st := newLiveState("hello")
	st.caret = livePos{Line: 0, Col: 5}
	st.anchor = livePos{Line: 0, Col: 0}
	st.toggleInline(liveFmtBold)
	bold := false
	for _, r := range st.doc.Lines[0].Runs {
		if r.Style.Bold {
			bold = true
		}
	}
	if !bold {
		t.Fatal("bold toggle did not apply to selection")
	}
}

func TestLiveBlockToggleBullet(t *testing.T) {
	st := newLiveState("plain")
	st.caret = livePos{Line: 0, Col: 2}
	st.anchor = st.caret
	st.applyBlockFormat(liveFmtBullet)
	if st.doc.Lines[0].Block != lvBlockList || st.doc.Lines[0].Kind != lvBullet {
		t.Fatalf("paragraph not turned into bullet: %+v", st.doc.Lines[0])
	}
	st.applyBlockFormat(liveFmtBullet)
	if st.doc.Lines[0].Block != lvBlockPara {
		t.Fatalf("bullet toggle back to paragraph failed: %+v", st.doc.Lines[0])
	}
}

func TestLiveTaskToggleWritesBack(t *testing.T) {
	st := newLiveState("- [ ] todo")
	if !st.toggleTask(0) {
		t.Fatal("toggleTask rejected a task line")
	}
	if !st.doc.Lines[0].Checked {
		t.Fatal("task not checked after toggle")
	}
	if !strings.Contains(st.doc.markdown(), "[x] todo") {
		t.Fatalf("serialized task not checked: %q", st.doc.markdown())
	}
}

func TestLiveUndoRedo(t *testing.T) {
	st := newLiveState("hello")
	st.anchor = livePos{Line: 0, Col: 0}
	st.caret = livePos{Line: 0, Col: 5}
	st.replaceSelectionText("hello world")
	if st.doc.lineText(0) != "hello world" {
		t.Fatalf("insert wrong: %q", st.doc.lineText(0))
	}
	if !st.undoEdit() {
		t.Fatal("undo failed")
	}
	if st.doc.lineText(0) != "hello" {
		t.Fatalf("undo restored wrong text: %q", st.doc.lineText(0))
	}
	if !st.redoEdit() {
		t.Fatal("redo failed")
	}
	if st.doc.lineText(0) != "hello world" {
		t.Fatalf("redo restored wrong text: %q", st.doc.lineText(0))
	}
}

func TestLiveSelectAllReplace(t *testing.T) {
	st := newLiveState("one\ntwo")
	st.anchor = livePos{Line: 0, Col: 0}
	st.caret = livePos{Line: 1, Col: len("two")}
	if !st.hasSelection() {
		t.Fatal("select-all positions not a selection")
	}
	st.replaceSelectionText("replaced")
	if st.doc.plainText() != "replaced" {
		t.Fatalf("select-all replace wrong: %q", st.doc.plainText())
	}
}

func TestLiveMixedBlocksKeepBoundaries(t *testing.T) {
	src := "# A\n\n# B\n\np1\n\np2\n\n- item\n\n```go\nfmt.Println(\"x\")\n```\n\n> quoted\n\n| A | B |\n|---|---|\n| 1 | 2 |"
	st := newLiveState(src)
	md := st.doc.markdown()
	// Independent blocks must stay separated by blank lines; headings must not
	// be merged into one heading, and paragraphs must not be joined.
	if !strings.Contains(md, "# A\n\n# B") {
		t.Fatalf("two headings lost their block boundary: %q", md)
	}
	if !strings.Contains(md, "p1\n\np2") {
		t.Fatalf("two paragraphs lost their block boundary: %q", md)
	}
	for _, marker := range []string{"# A", "# B", "- item", "```go", "> quoted", "| A | B |", "| 1 | 2 |"} {
		if !strings.Contains(md, marker) {
			t.Fatalf("expected marker %q in round-trip: %q", marker, md)
		}
	}
}

func TestLiveNestedQuoteDepth(t *testing.T) {
	src := ">> deep\n\n> outer"
	st := newLiveState(src)
	md := st.doc.markdown()
	if !strings.Contains(md, ">> deep") {
		t.Fatalf("nested quote depth lost: %q", md)
	}
	if !strings.Contains(md, "> outer") {
		t.Fatalf("outer quote lost: %q", md)
	}
}

func TestLiveListItemContinuation(t *testing.T) {
	src := "- item one\n\n  continuation paragraph\n- second"
	st := newLiveState(src)
	if len(st.doc.Lines) != 3 {
		t.Fatalf("expected 3 lines, got %d: %+v", len(st.doc.Lines), st.doc.Lines)
	}
	if !st.doc.Lines[0].Item || !st.doc.Lines[1].Contin {
		t.Fatalf("first item / continuation flags wrong: %+v", st.doc.Lines[:2])
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "- item one\n\n  continuation paragraph") {
		t.Fatalf("list continuation not serialized under the item: %q", md)
	}
	if !strings.Contains(md, "- second") {
		t.Fatalf("second item lost: %q", md)
	}
}

func TestLiveOrderedEnterRenumbers(t *testing.T) {
	st := newLiveState("1. first\n2. second\n3. third")
	st.caret = livePos{Line: 0, Col: len("first")}
	st.anchor = st.caret
	st.enterAtCaret()
	numbers := []int{}
	for _, ln := range st.doc.Lines {
		if ln.Kind == lvNumbered {
			numbers = append(numbers, ln.Number)
		}
	}
	want := []int{1, 2, 3, 4}
	if len(numbers) != len(want) {
		t.Fatalf("expected %d numbered items, got %v", len(want), numbers)
	}
	for i, n := range numbers {
		if n != want[i] {
			t.Fatalf("ordered numbers = %v, want %v", numbers, want)
		}
	}
}

func TestLiveBackspaceDemotesFirstLineQuote(t *testing.T) {
	st := newLiveState("> quoted")
	st.caret = livePos{Line: 0, Col: 0}
	st.anchor = st.caret
	st.deleteBackward()
	ln := st.doc.Lines[0]
	if ln.Block != lvBlockPara || ln.QuoteDepth != 0 {
		t.Fatalf("first-line quote not demoted: %+v", ln)
	}
}

func TestLiveCodeGroupBodyPure(t *testing.T) {
	st := newLiveState("```go\nline one\nline two\n```")
	var body []string
	for _, ln := range st.doc.Lines {
		if ln.Block == lvBlockCode {
			body = append(body, ln.RunsText())
		}
	}
	joined := strings.Join(body, "\n")
	if joined != "line one\nline two" {
		t.Fatalf("code body wrong: %q", joined)
	}
	if strings.Contains(joined, "```") || strings.Contains(joined, "go") {
		t.Fatalf("code body leaked fence or language: %q", joined)
	}
}

func TestLiveTableCellEdit(t *testing.T) {
	st := newLiveState("| A | B |\n|---|---|\n| 1 | 2 |")
	if len(st.doc.Tables) != 1 {
		t.Fatalf("expected one table, got %d", len(st.doc.Tables))
	}
	st.activeTable = 0
	st.activeRow = 1
	st.activeCol = 1
	if runs := st.activeCellRuns(); runs == nil {
		t.Fatal("body cell not resolvable")
	} else {
		st.activeCellCol = len([]rune(cellRunsText(*runs)))
	}
	st.insertCellText("X")
	if got := cellRunsText(st.doc.Tables[0].Rows[0][1]); got != "2X" {
		t.Fatalf("cell edit not written back: %q", got)
	}
	st.moveCell(1, 0)
	if st.activeRow != 1 || st.activeCol != 0 {
		t.Fatalf("Tab did not wrap to next cell: row=%d col=%d", st.activeRow, st.activeCol)
	}
	md := st.doc.markdown()
	if !strings.Contains(md, "2X") {
		t.Fatalf("edited cell lost on serialize: %q", md)
	}
}

func TestLiveQuoteParagraphSeparator(t *testing.T) {
	st := newLiveState("> p1\n>\n> p2")
	md := st.doc.markdown()
	if !strings.Contains(md, "> p1\n>\n> p2") {
		t.Fatalf("quoted paragraph separator lost: %q", md)
	}
}

func TestLiveQuotedNestedList(t *testing.T) {
	st := newLiveState("> p1\n>\n> - a\n>   - b")
	md := st.doc.markdown()
	if !strings.Contains(md, "> - a\n>   - b") {
		t.Fatalf("quoted nested list items split apart: %q", md)
	}
	if strings.Contains(md, "> - a\n>\n") {
		t.Fatalf("quote separator inserted inside nested list: %q", md)
	}
}

func TestLiveQuotedCodeBlock(t *testing.T) {
	st := newLiveState("> ```go\n> x\n> ```")
	md := st.doc.markdown()
	if !strings.Contains(md, "> ```go") || !strings.Contains(md, "> x") {
		t.Fatalf("quoted code block prefix lost: %q", md)
	}
}

func TestLiveMultiParagraphListItem(t *testing.T) {
	st := newLiveState("- item\n\n  second paragraph")
	md := st.doc.markdown()
	if !strings.Contains(md, "- item\n\n  second paragraph") {
		t.Fatalf("multi-paragraph list item serialization lost: %q", md)
	}
}

func TestLiveTwoCodeBlocksStaySeparate(t *testing.T) {
	st := newLiveState("```go\nx\n```\n\n```py\ny\n```")
	var codes []liveLine
	for _, ln := range st.doc.Lines {
		if ln.Block == lvBlockCode {
			codes = append(codes, ln)
		}
	}
	if len(codes) < 2 {
		t.Fatalf("expected at least 2 code lines across two blocks, got %d", len(codes))
	}
	if codes[0].BlockID == codes[len(codes)-1].BlockID {
		t.Fatal("two distinct code blocks were merged into one BlockID group")
	}
	if md := st.doc.markdown(); strings.Count(md, "```") < 4 {
		t.Fatalf("expected two fenced blocks, markdown: %q", md)
	}
}

func TestLiveBulletToggleWritesMarkdown(t *testing.T) {
	st := newLiveState("plain")
	st.caret = livePos{Line: 0, Col: 2}
	st.anchor = st.caret
	st.applyBlockFormat(liveFmtBullet)
	if md := st.doc.markdown(); !strings.Contains(md, "- plain") {
		t.Fatalf("bullet not serialized: %q", md)
	}
	st.applyBlockFormat(liveFmtBullet)
	if md := st.doc.markdown(); strings.Contains(md, "- plain") {
		t.Fatalf("bullet toggle back did not remove marker: %q", md)
	}
}

func TestLiveQuoteToggleWritesMarkdown(t *testing.T) {
	st := newLiveState("text")
	st.caret = livePos{Line: 0, Col: 2}
	st.anchor = st.caret
	st.applyBlockFormat(liveFmtQuote)
	if md := st.doc.markdown(); !strings.Contains(md, "> text") {
		t.Fatalf("quote not serialized: %q", md)
	}
	st.applyBlockFormat(liveFmtQuote)
	if md := st.doc.markdown(); strings.Contains(md, ">") {
		t.Fatalf("quote toggle back did not remove prefix: %q", md)
	}
}

func TestLiveTableCellUndo(t *testing.T) {
	st := newLiveState("| A | B |\n|---|---|\n| 1 | 2 |")
	st.activeTable = 0
	st.activeRow = 1
	st.activeCol = 1
	st.activeCellCol = len([]rune(cellRunsText(*st.activeCellRuns())))
	st.insertCellText("X")
	if got := cellRunsText(st.doc.Tables[0].Rows[0][1]); got != "2X" {
		t.Fatalf("cell insert failed: %q", got)
	}
	if !st.undoEdit() {
		t.Fatal("undo failed")
	}
	if got := cellRunsText(st.doc.Tables[0].Rows[0][1]); got != "2" {
		t.Fatalf("undo did not revert cell: %q", got)
	}
}

func TestLiveTableCellEmptyInput(t *testing.T) {
	st := newLiveState("| A | B |\n|---|---|\n| 1 |  |")
	st.activeTable = 0
	st.activeRow = 1
	st.activeCol = 1
	st.activeCellCol = 0
	st.insertCellText("X")
	if got := cellRunsText(st.doc.Tables[0].Rows[0][1]); got != "X" {
		t.Fatalf("empty cell input failed: %q", got)
	}
}

func TestLiveTableCellReadOnlyBlocked(t *testing.T) {
	st := newLiveState("| A | B |\n|---|---|\n| 1 | 2 |")
	st.readOnly = true
	st.activeTable = 0
	st.activeRow = 1
	st.activeCol = 1
	st.insertCellText("X")
	if got := cellRunsText(st.doc.Tables[0].Rows[0][1]); got != "2" {
		t.Fatalf("readonly cell accepted edit: %q", got)
	}
}

func TestLiveSlashQuery(t *testing.T) {
	start, query, ok := liveSlashQueryInLine("hello /h1", 9)
	if !ok || start != 6 || query != "h1" {
		t.Fatalf("liveSlashQueryInLine = (%d, %q, %v); want (6, %q, true)", start, query, ok, "h1")
	}
	if _, _, ok := liveSlashQueryInLine("hello /h1 x", 11); ok {
		t.Fatal("token past caret should not be a slash query")
	}
}

// TestLivePaneSingleSurface renders the live preview through the headless
// tester and asserts it is one editable surface with no per-block editing
// card or "Editing Markdown block" title.
func TestLivePaneSingleSurface(t *testing.T) {
	w := New(Options{SkipOnboarding: true})
	t.Cleanup(w.shutdown)
	tab := makeEditorTab(1, "note.md", "**Hello** world")
	w.tabs = append(w.tabs, tab)
	w.active = tab.id
	tab.mdMode = mdModeLive
	tt := ui.NewTester(func(c *ui.Context) {
		w.markdownLivePane(c, theme.Of(c), tab)
	}, 1000, 800)
	tt.Frame()

	if tt.HasText(locales.MarkdownLiveEditing()) {
		t.Fatal("pane shows the per-block editing card title")
	}
	if tt.HasText(locales.MarkdownLiveHint()) {
		t.Fatal("pane still shows the legacy live hint bar")
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, "")
	if !ok {
		t.Fatal("single editable TextInputClient surface not found")
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Type(" appended")
	tt.Frame()

	// The visible rich surface must not expose raw Markdown markers; the buffer
	// keeps the legal Markdown source (including the original ** around Hello).
	if visible := tab.liveRich.doc.plainText(); strings.Contains(visible, "**") {
		t.Fatalf("visible text leaks bold markers: %q", visible)
	}
	if !strings.Contains(tab.st.Buffer.String(), "appended") {
		t.Fatalf("typed text did not write back to buffer: %q", tab.st.Buffer.String())
	}
	if !strings.Contains(tab.st.Buffer.String(), "**Hello**") {
		t.Fatalf("legal bold source was dropped on serialize: %q", tab.st.Buffer.String())
	}
}

func TestLiveQuoteThenParagraphNoIDCollision(t *testing.T) {
	st := newLiveState("> p1\n\np2")
	if md := st.doc.markdown(); md != "> p1\n\np2" {
		t.Fatalf("quote+paragraph roundtrip mismatch: %q", md)
	}
}

func TestLiveMixedQuoteParaHeadingListRoundTrip(t *testing.T) {
	src := "> q1\n\npara\n\n# Head\n\n- a\n- b"
	st := newLiveState(src)
	md1 := st.doc.markdown()
	st2 := newLiveState(md1)
	md2 := st2.doc.markdown()
	if md1 != md2 {
		t.Fatalf("mixed blocks not idempotent:\n=== md1 ===\n%s\n=== md2 ===\n%s", md1, md2)
	}
}

func TestLiveBulletToggleOnlyActiveItem(t *testing.T) {
	st := newLiveState("- one\n- two\n- three")
	st.caret = livePos{Line: 1, Col: len("two")}
	st.anchor = st.caret
	st.applyBlockFormat(liveFmtBullet)
	md := st.doc.markdown()
	if !strings.Contains(md, "- one") || !strings.Contains(md, "- three") {
		t.Fatalf("sibling items lost: %q", md)
	}
	if strings.Contains(md, "- two") {
		t.Fatalf("active item still a bullet: %q", md)
	}
	if !strings.Contains(md, "two") {
		t.Fatalf("active item text lost: %q", md)
	}
}

func TestLiveHeadingToggleOnlyActiveItem(t *testing.T) {
	st := newLiveState("- a\n- b\n- c")
	st.caret = livePos{Line: 1, Col: 1}
	st.anchor = st.caret
	st.applyBlockFormat(liveFmtHeading1)
	md := st.doc.markdown()
	if !strings.Contains(md, "- a") || !strings.Contains(md, "- c") {
		t.Fatalf("sibling items converted: %q", md)
	}
	if !strings.Contains(md, "# b") {
		t.Fatalf("active item not turned into heading: %q", md)
	}
}

func TestLiveDemoteLineClearsListFlags(t *testing.T) {
	st := newLiveState("- a\n- b")
	st.demoteLine(1)
	ln := st.doc.Lines[1]
	if ln.Block != lvBlockPara || ln.Item || ln.Contin || ln.Number != 0 || ln.Checked {
		t.Fatalf("demote did not clear list flags: %+v", ln)
	}
	if ln.BlockID == st.doc.Lines[0].BlockID {
		t.Fatal("demoted paragraph shares former list item BlockID")
	}
}

func TestLiveBlockFormatIgnoresCodeLine(t *testing.T) {
	st := newLiveState("```\ncode\n```")
	st.caret = livePos{Line: 0, Col: 0}
	st.anchor = st.caret
	st.applyBlockFormat(liveFmtHeading1)
	if st.doc.Lines[0].Block != lvBlockCode {
		t.Fatalf("code line was converted: %+v", st.doc.Lines[0])
	}
}

func TestLivePasteMultilineGetsNewBlockIDs(t *testing.T) {
	st := newLiveState("plain")
	st.anchor = livePos{Line: 0, Col: 0}
	st.caret = livePos{Line: 0, Col: len("plain")}
	st.replaceSelectionText("a\nb")
	if md := st.doc.markdown(); !strings.Contains(md, "a\n\nb") {
		t.Fatalf("pasted lines merged into one paragraph: %q", md)
	}
}

func TestLiveMarkdownRoundTripIdempotent(t *testing.T) {
	src := strings.Join([]string{
		"a\\*b and x\\_y",
		"",
		"[t](https://e.x)",
		"",
		"```go",
		"line `x` with backtick",
		"",
		"second",
		"```",
		"",
		"- item one",
		"  second paragraph",
		"- nested",
		"  - child",
		"",
		"> outer",
		"> > deep",
		"",
		"| A | B |",
		"| --- | --- |",
		"| **x** | `code` |",
	}, "\n")
	st := newLiveState(src)
	md1 := st.doc.markdown()
	st2 := newLiveState(md1)
	md2 := st2.doc.markdown()
	if md1 != md2 {
		t.Fatalf("roundtrip not idempotent:\n=== md1 ===\n%s\n=== md2 ===\n%s", md1, md2)
	}
}
