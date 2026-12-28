package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/locales"
)

func TestLiveRichParseAndSerialize(t *testing.T) {
	cases := []struct {
		src      string
		kind     liveDocKind
		level    int
		text     string
		markdown string
	}{
		{"# Title", liveDocHeading, 1, "Title", "# Title"},
		{"hello **bold** and *em*", liveDocPara, 0, "hello bold and em", "hello **bold** and *em*"},
		{"- [ ] task\n- [x] done", liveDocList, 0, "task", "- [ ] task\n- [x] done"},
		{"> quoted", liveDocQuote, 0, "quoted", "> quoted"},
		{"```go\nfmt.Println()\n```", liveDocCode, 0, "fmt.Println()", "```go\nfmt.Println()\n```"},
	}
	for _, tc := range cases {
		doc := parseLiveRichDoc(tc.src)
		if doc.Kind != tc.kind || doc.Level != tc.level {
			t.Errorf("%q: kind=%v level=%d; want %v %d", tc.src, doc.Kind, doc.Level, tc.kind, tc.level)
		}
		if got := doc.lineText(0); tc.kind != liveDocCode && got != tc.text {
			t.Errorf("%q: first line text=%q; want %q", tc.src, got, tc.text)
		}
		if got := doc.markdown(); got != tc.markdown {
			t.Errorf("%q: markdown()=%q; want %q", tc.src, got, tc.markdown)
		}
	}
}

func TestLiveRichInlineEditingDoesNotExposeMarkers(t *testing.T) {
	doc := parseLiveRichDoc("hello world")
	doc.replaceRangeUTF16(6, 11, "there", liveRunStyle{})
	if got := doc.markdown(); got != "hello there" {
		t.Fatalf("direct text replacement = %q; want %q", got, "hello there")
	}
	st := liveRichState{doc: parseLiveRichDoc("hello world")}
	st.anchor = livePos{Line: 0, Col: 6}
	st.caret = livePos{Line: 0, Col: 11}
	st.toggleInline(liveFmtBold)
	if got := st.doc.markdown(); got != "hello **world**" {
		t.Fatalf("toggle bold = %q; want %q", got, "hello **world**")
	}
	// Bold is stored as a run style: the visible text still has no markers.
	if got := st.doc.lineText(0); got != "hello world" {
		t.Fatalf("visible text after bold = %q; want %q", got, "hello world")
	}
}

func TestLiveRichTaskAndLineSplit(t *testing.T) {
	st := liveRichState{doc: parseLiveRichDoc("- [ ] a\n- [x] b")}
	if !st.toggleTask(0) {
		t.Fatal("toggleTask(0) returned false")
	}
	if got := st.doc.markdown(); got != "- [x] a\n- [x] b" {
		t.Fatalf("task toggle = %q", got)
	}
	st2 := liveRichState{doc: parseLiveRichDoc("- [ ] a")}
	st2.caret = livePos{Line: 0, Col: 1}
	st2.anchor = st2.caret
	st2.insertNewline()
	if got := st2.doc.markdown(); got != "- [ ] a\n- [ ] " {
		t.Fatalf("new task line = %q", got)
	}
}

func TestLiveRichBlockFormatting(t *testing.T) {
	st := liveRichState{doc: parseLiveRichDoc("Title")}
	st.applyBlockFormat(liveFmtHeading1)
	if got := st.doc.markdown(); got != "# Title" {
		t.Fatalf("heading1 = %q", got)
	}
	st.applyBlockFormat(liveFmtHeading2)
	if got := st.doc.markdown(); got != "## Title" {
		t.Fatalf("heading2 = %q", got)
	}
	st2 := liveRichState{doc: parseLiveRichDoc("todo")}
	st2.applyBlockFormat(liveFmtTask)
	if got := st2.doc.markdown(); got != "- [ ] todo" {
		t.Fatalf("task format = %q", got)
	}
	st3 := liveRichState{doc: parseLiveRichDoc("foo")}
	st3.applyBlockFormat(liveFmtCodeBlock)
	if got := st3.doc.markdown(); got != "```\nfoo\n```" {
		t.Fatalf("code block = %q", got)
	}
}

func TestMarkdownLivePreviewInlineRichEditing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "README.md")
	tab := makeEditorTab(1, path, "# Title\n\n- [ ] task\n")
	tab.mdMode = mdModeLive

	w := New(Options{SkipOnboarding: true})
	t.Cleanup(w.shutdown)
	w.tabs = []*docTab{tab}
	w.active = tab.id
	w.groupActive[0] = tab.id

	tt := ui.NewTester(w.View, 1000, 800)
	tt.Frame()

	rect, ok := tt.Find("Title")
	if !ok {
		t.Fatal("rendered title not found in live preview")
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	tt.Frame()
	if !tab.liveActive || tab.mdMode != mdModeLive {
		t.Fatalf("clicking block did not enter live editing: active=%v mode=%v", tab.liveActive, tab.mdMode)
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, locales.MarkdownLiveEditing()); !ok {
		t.Fatal("inline rich Markdown editor did not appear")
	}
	// The active block is a rich document, not raw Markdown source.
	if tab.liveRich.doc.Kind != liveDocHeading || tab.liveRich.doc.lineText(0) != "Title" {
		t.Fatalf("active block kept raw source instead of rich text: %#v", tab.liveRich.doc)
	}
	if !tab.liveRich.focused {
		t.Fatal("inline rich editor did not take keyboard focus")
	}

	mod := w.liveShortcutMod()
	tt.Key(mod, ui.KeyA)
	tt.Frame()
	if !tab.liveRich.hasSelection() {
		t.Fatalf("Mod+A did not select the rich document: anchor=%+v caret=%+v", tab.liveRich.anchor, tab.liveRich.caret)
	}
	bold, ok := tt.AccessByRole(ui.RoleButton, locales.MarkdownLiveBold())
	if !ok {
		t.Fatal("live preview toolbar bold button missing")
	}
	tt.ClickAt(bold.Bounds.X+bold.Bounds.W/2, bold.Bounds.Y+bold.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if !strings.Contains(tab.st.Buffer.String(), "# **Title**") {
		t.Fatalf("toolbar bold did not update rich document and buffer: %q", tab.st.Buffer.String())
	}
	if strings.Contains(tab.liveRich.doc.lineText(0), "**") {
		t.Fatalf("live editor shows raw bold markers: %q", tab.liveRich.doc.lineText(0))
	}

	// Typing replaces the selected rich text directly, keeping bold styling.
	tt.Type("X")
	tt.Frame()
	if !strings.Contains(tab.st.Buffer.String(), "# **X**") {
		t.Fatalf("typing in rich editor did not write back: %q", tab.st.Buffer.String())
	}

	if err := tt.Click(locales.ActionDone()); err != nil {
		t.Fatalf("click Done: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if tab.liveActive {
		t.Fatal("Done did not close inline editing")
	}
	if !strings.Contains(tab.st.Buffer.String(), "# **X**") {
		t.Fatalf("edited text lost after leaving live editor: %q", tab.st.Buffer.String())
	}
}

func TestMarkdownLivePreviewTaskToggle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "README.md")
	tab := makeEditorTab(1, path, "- [ ] task\n")
	tab.mdMode = mdModeLive

	w := New(Options{SkipOnboarding: true})
	t.Cleanup(w.shutdown)
	w.tabs = []*docTab{tab}
	w.active = tab.id
	w.groupActive[0] = tab.id

	tt := ui.NewTester(w.View, 900, 600)
	tt.Frame()
	tt.Frame()

	// Non-active task checkboxes still toggle straight back to the shared buffer.
	cb, ok := tt.AccessByRole(ui.RoleCheckBox, "task")
	if !ok {
		t.Fatalf("task checkbox missing in live preview: buffer=%q texts=%q", tab.st.Buffer.String(), tt.Texts())
	}
	tt.ClickAt(cb.Bounds.X+cb.Bounds.W/2, cb.Bounds.Y+cb.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if !strings.Contains(tab.st.Buffer.String(), "- [x] task") {
		t.Fatalf("task checkbox did not update buffer: %q", tab.st.Buffer.String())
	}
}

func TestLiveSlashQueryInLine(t *testing.T) {
	start, query, ok := liveSlashQueryInLine("hello /h1", 9)
	if !ok || start != 6 || query != "h1" {
		t.Fatalf("liveSlashQueryInLine = (%d, %q, %v); want (6, %q, true)", start, query, ok, "h1")
	}
	if _, _, ok := liveSlashQueryInLine("hello /h1 x", 11); ok {
		t.Fatal("slash query after a space should not open")
	}
}
