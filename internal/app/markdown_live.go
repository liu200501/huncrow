package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type liveFormat int

const (
	liveFmtNone liveFormat = iota
	liveFmtBold
	liveFmtItalic
	liveFmtStrike
	liveFmtCode
	liveFmtLink
	liveFmtHeading1
	liveFmtHeading2
	liveFmtBullet
	liveFmtNumbered
	liveFmtTask
	liveFmtQuote
	liveFmtCodeBlock
)

type liveSlashCommand struct {
	slug   string
	label  string
	format liveFormat
}

type liveToolButtonSpec struct {
	slug   string
	symbol string
	label  string
	format liveFormat
}

// ensureLiveDoc parses the buffer into the whole-document rich model the first
// time the live preview opens, and wires the change callback that writes every
// edit straight back to the shared buffer.
func (w *Workbench) ensureLiveDoc(t *docTab) {
	ed := &t.liveRich
	if len(ed.doc.Lines) == 0 {
		src := ""
		if t.st != nil {
			src = t.st.Buffer.String()
		}
		ed.doc = parseLiveRichDoc(src)
		last := len(ed.doc.Lines) - 1
		ed.caret = livePos{Line: last, Col: len(ed.doc.lineRunes(last))}
		ed.anchor = ed.caret
	}
	ed.readOnly = t.st != nil && t.st.ReadOnly
	ed.onChange = func() { w.syncLiveRich(t) }
}

// syncLiveRich serializes the whole rich document back into the shared buffer.
// The live preview owns the entire document; there are no per-block source
// ranges.
func (w *Workbench) syncLiveRich(t *docTab) {
	if t == nil || t.st == nil || t.st.ReadOnly {
		return
	}
	old := t.st.Buffer.String()
	md := t.liveRich.doc.markdown()
	if md != old {
		t.st.Buffer.Edit(textEdit(old, md))
		t.preview = false
	}
}

// syncLiveDraft is the mode-switch hook used by the Markdown mode toggles.
func (w *Workbench) syncLiveDraft(t *docTab) {
	w.syncLiveRich(t)
}

// markdownLivePane renders the live preview as one continuous rich editing
// surface: a single fixed toolbar on top, one TextInputClient canvas for the
// whole document, and no per-block cards, block titles, completion buttons or
// hint bar.
func (w *Workbench) markdownLivePane(c *ui.Context, p *theme.Palette, t *docTab) {
	w.ensureLiveDoc(t)
	ed := &t.liveRich
	ed.readOnly = t.st != nil && t.st.ReadOnly

	scroll := ui.Scroll(c.Key("md-live-scroll-"+strconv.Itoa(t.id))).Bind(&t.mdScrollHandle).
		TrackScroll(&t.mdScroll).Grow(1).MinHeight(0).MinWidth(0).
		Padding(0, theme.ScrollbarGutter, 0, 0).Background(p.InsetFill())
	scroll.Children(func() {
		ui.Column(c).WidthPercent(100).AlignItems(ui.Center).
			Padding(theme.MarkdownPadY, theme.MarkdownPadX).Children(func() {
			content := ui.Column(c).WidthPercent(100).MaxWidth(theme.MarkdownMaxWidth).
				AlignItems(ui.Stretch).Gap(theme.Space6)
			content.Children(func() {
				w.markdownLiveToolbar(c, p, t)

				// Slash command menu appears only while typing /query on the
				// current line.
				if !ed.hasSelection() {
					caret := ed.doc.clampPos(ed.caret)
					lineText := ed.doc.lineText(caret.Line)
					if startCol, query, ok := liveSlashQueryInLine(lineText, caret.Col); ok {
						matches := liveSlashMatches(query)
						if len(matches) > 0 {
							ui.Column(c.Key("md-live-slash-"+strconv.Itoa(t.id))).FillWidth().MinWidth(0).
								Padding(theme.Space6).Radius(theme.RadiusM).
								Background(p.InsetChrome()).Border(theme.Hairline, p.Line).Children(func() {
								ui.Row(c).Wrap().Gap(theme.Space4).AlignItems(ui.Center).Children(func() {
									for _, cmd := range matches {
										cmd := cmd
										textButton(c.Key("md-live-slash-"+cmd.slug+"-"+strconv.Itoa(t.id)), p, cmd.label, buttonSmall).
											OnClick(func() {
												applySlashCommand(ed, caret.Line, startCol, caret.Col, cmd.format)
												ed.pendingFocus = true
												if w.win != nil {
													w.win.Invalidate()
												}
											})
									}
								})
							})
						}
					}
				}

				winW, _ := c.Size()
				estW := winW - 2*theme.MarkdownPadX - theme.ScrollbarGutter
				if ed.actualW > 1 {
					estW = ed.actualW
				}
				width := min(theme.MarkdownMaxWidth, max(240, estW))
				ed.rebuildLayout(p, width)

				box := ui.Box(c.Key("md-live-rich-input-" + strconv.Itoa(t.id))).
					FillWidth().MinWidth(0).Height(max(24, ed.geom.height)).
					Background(ui.Transparent).
					Role(ui.RoleTextField).Label("").
					HandleTextInput(ed).
					HandleInput(func(ev ui.InputEvent) bool {
						return w.handleLiveRichInput(c, p, t, ev)
					}).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						w.drawLiveRich(pt, r, p, t)
					})
				// Request focus once (on mount or after a toolbar action),
				// then mirror the real focus state; we must not call Focus()
				// every frame or the surface would lock the focus.
				if ed.pendingFocus {
					box.Focus()
					ed.pendingFocus = false
				}
				ed.focused = box.Focused()
			})
		})
	})
}

func applySlashCommand(ed *liveRichState, line, startCol, endCol int, format liveFormat) {
	if line < 0 || line >= len(ed.doc.Lines) {
		return
	}
	ed.pushUndo()
	ed.doc.replaceRangePos(livePos{Line: line, Col: startCol}, livePos{Line: line, Col: endCol}, "", liveRunStyle{})
	ed.doc.normalizeLines()
	caretLine := min(line, len(ed.doc.Lines)-1)
	caretCol := min(startCol, len(ed.doc.lineRunes(caretLine)))
	ed.caret = livePos{Line: caretLine, Col: caretCol}
	ed.anchor = ed.caret
	ed.applyBlockFormat(format)
}

func (w *Workbench) markdownLiveToolbar(c *ui.Context, p *theme.Palette, t *docTab) {
	tools := []liveToolButtonSpec{
		{"bold", "B", locales.MarkdownLiveBold(), liveFmtBold},
		{"italic", "I", locales.MarkdownLiveItalic(), liveFmtItalic},
		{"strike", "S", locales.MarkdownLiveStrike(), liveFmtStrike},
		{"code", "`", locales.MarkdownLiveCode(), liveFmtCode},
		{"link", "Link", locales.MarkdownLiveLink(), liveFmtLink},
		{"h1", "H1", locales.MarkdownLiveHeading1(), liveFmtHeading1},
		{"h2", "H2", locales.MarkdownLiveHeading2(), liveFmtHeading2},
		{"bullet", "•", locales.MarkdownLiveBulletList(), liveFmtBullet},
		{"number", "1.", locales.MarkdownLiveNumberedList(), liveFmtNumbered},
		{"task", "☑", locales.MarkdownLiveTaskList(), liveFmtTask},
		{"quote", "❝", locales.MarkdownLiveQuote(), liveFmtQuote},
		{"codeblock", "{ }", locales.MarkdownLiveCodeBlock(), liveFmtCodeBlock},
	}
	ui.Row(c.Key("md-live-toolbar-" + strconv.Itoa(t.id))).FillWidth().Wrap().
		GapX(theme.Space4).GapY(theme.Space4).AlignItems(ui.Center).Children(func() {
		for _, tool := range tools {
			tool := tool
			b := ui.ButtonBase(c.Key("md-live-tool-"+tool.slug+"-"+strconv.Itoa(t.id))).
				Height(theme.ButtonSmallHeight).Padding(0, theme.Space6).Radius(theme.RadiusS).
				Border(theme.Hairline, p.Line).Background(p.Elev).Label(tool.label).
				Tooltip(tool.label).Cursor(ui.CursorPointer)
			if b.Hovered() || b.Pressed() {
				b.Background(p.Hover.Over(p.Elev))
			}
			b.OnClick(func() {
				ed := &t.liveRich
				switch tool.format {
				case liveFmtBold, liveFmtItalic, liveFmtStrike, liveFmtCode, liveFmtLink:
					ed.toggleInline(tool.format)
				default:
					ed.applyBlockFormat(tool.format)
				}
				ed.pendingFocus = true
				if w.win != nil {
					w.win.Invalidate()
				}
			})
			b.Children(func() {
				ui.Text(c, tool.symbol).Font(theme.CodeFont).FontSize(theme.FontCaption).
					FontWeight(theme.WeightSemibold).TextColor(p.Text).SingleLine()
			})
		}
	})
}

func liveSlashCommands() []liveSlashCommand {
	return []liveSlashCommand{
		{"h1", locales.MarkdownLiveHeading1(), liveFmtHeading1},
		{"h2", locales.MarkdownLiveHeading2(), liveFmtHeading2},
		{"bullet", locales.MarkdownLiveBulletList(), liveFmtBullet},
		{"number", locales.MarkdownLiveNumberedList(), liveFmtNumbered},
		{"task", locales.MarkdownLiveTaskList(), liveFmtTask},
		{"quote", locales.MarkdownLiveQuote(), liveFmtQuote},
		{"code", locales.MarkdownLiveCodeBlock(), liveFmtCodeBlock},
	}
}

func liveSlashMatches(query string) []liveSlashCommand {
	query = strings.ToLower(strings.TrimSpace(query))
	var out []liveSlashCommand
	for _, cmd := range liveSlashCommands() {
		if query == "" || strings.Contains(strings.ToLower(cmd.slug), query) ||
			strings.Contains(strings.ToLower(cmd.label), query) {
			out = append(out, cmd)
		}
	}
	return out
}

// liveSlashQueryInLine scans backward from the caret for a leading "/" on the
// current token. It returns the slash column and the token after it.
func liveSlashQueryInLine(line string, col int) (int, string, bool) {
	runes := []rune(line)
	if col > len(runes) {
		col = len(runes)
	}
	slash := -1
	for i := col - 1; i >= 0; i-- {
		if runes[i] == ' ' || runes[i] == '\t' {
			break
		}
		if runes[i] == '/' {
			slash = i
			break
		}
	}
	if slash < 0 {
		return 0, "", false
	}
	token := strings.TrimSpace(string(runes[slash+1 : col]))
	return slash, token, true
}
