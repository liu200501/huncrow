package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/locales"
)

func TestApplyLiveFormatInline(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		start, end int
		format     liveFormat
		want       string
		wantStart  int
		wantEnd    int
	}{
		{"bold wrap", "hello", 0, 5, liveFmtBold, "**hello**", 2, 7},
		{"bold unwrap", "**hello**", 2, 7, liveFmtBold, "hello", 0, 5},
		{"bold empty", "ab", 1, 1, liveFmtBold, "a****b", 3, 3},
		{"italic wrap", "hi", 0, 2, liveFmtItalic, "*hi*", 1, 3},
		{"strike wrap", "old", 0, 3, liveFmtStrike, "~~old~~", 2, 5},
		{"inline code wrap", "x", 0, 1, liveFmtCode, "`x`", 1, 2},
		{"inline code empty", "", 0, 0, liveFmtCode, "``", 1, 1},
		{"link selection", "site", 0, 4, liveFmtLink, "[site](url)", 7, 10},
		{"link empty", "", 0, 0, liveFmtLink, "[](url)", 3, 6},
	}
	for _, tc := range cases {
		got, start, end := applyLiveFormat(tc.src, tc.start, tc.end, tc.format)
		if got != tc.want || start != tc.wantStart || end != tc.wantEnd {
			t.Errorf("%s: applyLiveFormat(%q, %d, %d) = %q, %d, %d; want %q, %d, %d",
				tc.name, tc.src, tc.start, tc.end, got, start, end, tc.want, tc.wantStart, tc.wantEnd)
		}
	}
}

func TestApplyLiveFormatBlocks(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		format liveFormat
		want   string
	}{
		{"heading1", "Title", liveFmtHeading1, "# Title"},
		{"heading1 toggle off", "# Title", liveFmtHeading1, "Title"},
		{"heading2 converts h1", "# Title", liveFmtHeading2, "## Title"},
		{"bullet lines", "a\nb", liveFmtBullet, "- a\n- b"},
		{"bullet toggle", "- a", liveFmtBullet, "a"},
		{"numbered converts bullet", "- item", liveFmtNumbered, "1. item"},
		{"task adds checkbox", "todo", liveFmtTask, "- [ ] todo"},
		{"task toggle off", "- [ ] todo", liveFmtTask, "todo"},
		{"quote", "text", liveFmtQuote, "> text"},
		{"code block wrap", "foo", liveFmtCodeBlock, "```\nfoo\n```"},
		{"code block unwrap", "```\nfoo\n```", liveFmtCodeBlock, "foo"},
	}
	for _, tc := range cases {
		end := 0
		if tc.name == "bullet lines" {
			end = len([]rune(tc.src))
		}
		got, _, _ := applyLiveFormat(tc.src, 0, end, tc.format)
		if got != tc.want {
			t.Errorf("%s: applyLiveFormat(%q) = %q; want %q", tc.name, tc.src, got, tc.want)
		}
	}
}

func TestLiveSlashQuery(t *testing.T) {
	line, query, ok := liveSlashQuery("# head\n/h1", 10, 10)
	if !ok || line != 7 || query != "h1" {
		t.Fatalf("liveSlashQuery = (%d, %q, %v); want (7, %q, true)", line, query, ok, "h1")
	}
	if _, _, ok := liveSlashQuery("/h1 x", 5, 5); ok {
		t.Fatal("slash query with spaces should not open")
	}
}

func TestMarkdownLivePreviewClickEditToolbarAndTask(t *testing.T) {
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

	// Clicking rendered text must open the inline editor in place. The markdown
	// renderer's default selectable root used to swallow this click.
	rect, ok := tt.Find("Title")
	if !ok {
		t.Fatal("rendered title not found in live preview")
	}
	tt.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
	tt.Frame()
	if !tab.liveActive || tab.mdMode != mdModeLive {
		t.Fatalf("clicking block did not enter live editing: active=%v mode=%v", tab.liveActive, tab.mdMode)
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, locales.MarkdownLiveEditing()); !ok {
		t.Fatal("inline Markdown editor did not appear")
	}

	// Toolbar action applies to the draft and writes through to the document.
	bold, ok := tt.AccessByRole(ui.RoleButton, locales.MarkdownLiveBold())
	if !ok {
		t.Fatal("live preview toolbar bold button missing")
	}
	tt.ClickAt(bold.Bounds.X+bold.Bounds.W/2, bold.Bounds.Y+bold.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if !strings.Contains(tab.liveDraft, "**") || !strings.Contains(tab.st.Buffer.String(), "**") {
		t.Fatalf("toolbar bold did not update draft and buffer: draft=%q buffer=%q", tab.liveDraft, tab.st.Buffer.String())
	}

	// Done exits inline editing and keeps the edited text.
	if err := tt.Click(locales.ActionDone()); err != nil {
		t.Fatalf("click Done: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if tab.liveActive {
		t.Fatal("Done did not close inline editing")
	}
	if !strings.Contains(tab.st.Buffer.String(), "**") {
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

	// Task checkbox toggles straight back to the shared buffer.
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
