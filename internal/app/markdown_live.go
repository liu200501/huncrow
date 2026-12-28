package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	mygomd "github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/Licoy/huncrow/internal/icons"
	mdpkg "github.com/Licoy/huncrow/internal/markdown"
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

type livePendingEdit struct {
	format     liveFormat
	slashStart int
	slashEnd   int
}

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

// startLiveEdit opens the clicked Markdown block as a rich, single-surface
// in-place editor. The rendered block is replaced by an editable rich view of
// the same text; no source textarea or second draft preview is shown.
func (w *Workbench) startLiveEdit(t *docTab, start, end int) {
	if t == nil || t.st == nil || t.st.ReadOnly {
		return
	}
	if t.liveActive {
		w.syncLiveRich(t)
	}
	src := t.st.Buffer.String()
	if start < 0 || end > len(src) || start > end {
		return
	}
	doc := parseLiveRichDoc(src[start:end])
	t.liveActive = true
	t.liveStart = start
	t.liveEnd = end
	t.livePending = livePendingEdit{}
	t.liveRich = liveRichState{
		doc:          doc,
		pendingFocus: true,
		readOnly:     t.st.ReadOnly,
	}
	last := len(doc.Lines) - 1
	if last >= 0 {
		t.liveRich.caret = livePos{Line: last, Col: len(doc.lineRunes(last))}
		t.liveRich.anchor = t.liveRich.caret
	}
}

// syncLiveRich serializes the rich block back into the shared buffer and
// adjusts the active source range so the preview around it stays current.
func (w *Workbench) syncLiveRich(t *docTab) {
	if t == nil || t.st == nil || t.st.ReadOnly || !t.liveActive {
		return
	}
	old := t.st.Buffer.String()
	if t.liveStart < 0 || t.liveEnd < t.liveStart || t.liveEnd > len(old) {
		t.liveActive = false
		t.livePending = livePendingEdit{}
		t.liveRich = liveRichState{}
		return
	}
	md := t.liveRich.doc.markdown()
	updated := old[:t.liveStart] + md + old[t.liveEnd:]
	t.liveEnd = t.liveStart + len(md)
	if updated != old {
		t.st.Buffer.Edit(textEdit(old, updated))
		t.preview = false
	}
}

// syncLiveDraft is kept as the mode-switch hook; it now syncs the rich editor.
func (w *Workbench) syncLiveDraft(t *docTab) {
	w.syncLiveRich(t)
}

func (w *Workbench) finishLiveEdit(t *docTab) {
	if t == nil {
		return
	}
	if t.liveActive {
		w.syncLiveRich(t)
	}
	t.liveActive = false
	t.livePending = livePendingEdit{}
	t.liveFocus = false
	t.liveRich = liveRichState{}
}

// markdownLivePane is the editable live preview between source editing and
// fullscreen preview. Each top-level Markdown block renders with the native
// preview renderer; clicking a block replaces that block in place with a single
// rich editable surface whose Markdown markers are hidden and whose text is
// edited directly.
func (w *Workbench) markdownLivePane(c *ui.Context, p *theme.Palette, t *docTab) {
	if t.st.ReadOnly {
		t.liveActive = false
		t.livePending = livePendingEdit{}
		t.liveRich = liveRichState{}
	}
	src := t.st.Buffer.String()
	if t.liveActive && (t.liveStart < 0 || t.liveEnd < t.liveStart || t.liveEnd > len(src)) {
		t.liveActive = false
		t.livePending = livePendingEdit{}
		t.liveRich = liveRichState{}
	}
	scroll := ui.Scroll(c.Key("md-live-scroll-"+strconv.Itoa(t.id))).Bind(&t.mdScrollHandle).
		TrackScroll(&t.mdScroll).Grow(1).MinHeight(0).MinWidth(0).
		Padding(0, theme.ScrollbarGutter, 0, 0).Background(p.InsetFill())
	scroll.Children(func() {
		ui.Column(c).WidthPercent(100).AlignItems(ui.Center).
			Padding(theme.MarkdownPadY, theme.MarkdownPadX).Children(func() {
			content := ui.Column(c).WidthPercent(100).MaxWidth(theme.MarkdownMaxWidth).
				AlignItems(ui.Stretch).Gap(theme.Space6)
			content.Children(func() {
				// Quiet hint bar explaining the mode.
				ui.Row(c.Key("md-live-hint")).Gap(theme.Space8).AlignItems(ui.Center).
					Padding(theme.Space6, theme.Space10).Radius(theme.RadiusM).
					Background(p.InsetChrome()).Border(theme.Hairline, p.Line).Children(func() {
					ui.Icon(c, icons.LivePreview).FontSize(theme.IconSmall).TextColor(p.Accent)
					ui.Text(c, locales.MarkdownLiveHint()).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine()
				})

				doc := parser.Parse(src)
				if doc.Len() == 0 {
					ui.Column(c.Key("md-live-empty")).AlignItems(ui.Center).Gap(theme.Space8).
						Padding(theme.Space24, theme.Space12).Children(func() {
						ui.Icon(c, icons.LivePreview).FontSize(theme.RailIconLarge).TextColor(p.Text3)
						ui.Text(c, locales.MarkdownLiveEmpty()).FontSize(theme.FontSmall).TextColor(p.Text3)
					})
					return
				}
				renderedActive := false
				// Block 0 is the parser's document root; start at its first child.
				for i := 1; i < doc.Len(); {
					b := doc.Block(i)
					start, end := b.Start, b.End
					if start < 0 {
						start = 0
					}
					if end > len(src) {
						end = len(src)
					}
					if start >= end {
						i = b.Next
						continue
					}
					if t.liveActive && start < t.liveEnd && end > t.liveStart {
						if !renderedActive {
							w.markdownLiveActiveBlock(c, p, t)
							renderedActive = true
						}
						i = b.Next
						continue
					}
					seg := src[start:end]
					baseLine := 1 + strings.Count(src[:start], "\n")
					blockOpts := w.markdownLiveOptions(p, t, func(line int, checked bool) {
						w.finishLiveEdit(t)
						w.applyMarkdownTask(t, baseLine+line-1, checked)
					})
					idx := i
					el := ui.Box(c.Key("md-live-block-"+strconv.Itoa(t.id)+"-"+strconv.Itoa(idx))).
						Padding(theme.Space4, theme.Space8).Margin(0, -theme.Space8, 0, -theme.Space8).
						Radius(theme.RadiusS).Cursor(ui.CursorPointer)
					if el.Hovered() {
						el.Background(p.Hover)
					}
					el.OnClick(func() {
						w.startLiveEdit(t, start, end)
					})
					el.Children(func() {
						mygomd.View(c, seg, blockOpts)
					})
					i = b.Next
				}
				if t.liveActive && !renderedActive {
					w.markdownLiveActiveBlock(c, p, t)
				}
			})
		})
	})
}

func (w *Workbench) markdownLiveOptions(p *theme.Palette, t *docTab, onTask func(int, bool)) *mygomd.Options {
	opts := &mygomd.Options{}
	w.populateMarkdownOptions(opts, p, t, 1, 0, mdpkg.HTMLAlignNone, 0, "")
	opts.Anchor = ""
	opts.AnchorBlock = nil
	opts.OnTask = onTask
	// Live preview blocks sit inside their own clickable container. Without this
	// the renderer makes its root selectable, which captures pointer-down before
	// the block's OnClick can run and makes clicking a block appear dead.
	opts.ShareSelection = true
	return opts
}

// markdownLiveActiveBlock renders the active block as a single rich editable
// surface. There is deliberately no source TextArea and no separate preview
// below it: text is drawn formatted and edited directly in place.
func (w *Workbench) markdownLiveActiveBlock(c *ui.Context, p *theme.Palette, t *docTab) {
	ed := &t.liveRich
	ed.readOnly = t.st.ReadOnly
	ed.onChange = func() { w.syncLiveRich(t) }

	winW, _ := c.Size()
	estW := winW - 2*theme.MarkdownPadX - theme.ScrollbarGutter - 2*theme.Space10
	if ed.actualW > 1 {
		estW = ed.actualW
	}
	width := min(theme.MarkdownMaxWidth, max(240, estW))
	ed.rebuildLayout(p, width)

	ui.Column(c.Key("md-live-active-"+strconv.Itoa(t.id))).FillWidth().MinWidth(0).
		AlignItems(ui.Stretch).Gap(theme.Space8).Padding(theme.Space10).
		Radius(theme.RadiusL).Background(p.Elev).Border(theme.Hairline, p.Focus()).Children(func() {
		ui.Row(c).Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.LivePreview).FontSize(theme.IconSmall).TextColor(p.Accent)
			ui.Text(c, locales.MarkdownLiveEditing()).FontSize(theme.FontCaption).
				FontWeight(theme.WeightSemibold).TextColor(p.Text2).SingleLine()
			ui.Spacer(c)
			textButton(c.Key("done"), p, locales.ActionDone(), buttonSmall).OnClick(func() {
				w.finishLiveEdit(t)
			})
		})

		w.markdownLiveToolbar(c, p, t)

		// Slash command menu appears only while typing /query on the current line.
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

		// The rich editor itself. Code blocks get the same inset card framing as
		// the Markdown preview, but the code inside is directly editable.
		makeEditor := func() {
			ed.onChange = func() {
				w.syncLiveRich(t)
				if w.win != nil {
					w.win.Invalidate()
				}
			}
			box := ui.Box(c.Key("md-live-rich-input-" + strconv.Itoa(t.id))).
				FillWidth().MinWidth(0).Height(max(24, ed.geom.height)).
				Background(ui.Transparent).
				Role(ui.RoleTextField).Label(locales.MarkdownLiveEditing()).
				HandleTextInput(ed).
				HandleInput(func(ev ui.InputEvent) bool {
					return w.handleLiveRichInput(c, p, t, ev)
				}).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					w.drawLiveRich(pt, r, p, t)
				})
			if ed.doc.Kind == liveDocCode {
				box.Background(p.InsetChrome())
			}
			if ed.pendingFocus {
				ed.pendingFocus = false
				ed.focused = true
			}
			if ed.focused {
				// Keep keyboard focus on the inline editor across frames so
				// shortcuts (Mod+A/B/I/...) and typing reach the rich document
				// even while toolbar buttons are clicked.
				box.Focus()
			} else if box.Focused() {
				ed.focused = true
			}
		}

		if ed.doc.Kind == liveDocCode {
			lang := ed.doc.Lang
			if lang == "" {
				lang = "text"
			}
			ui.Column(c.Key("md-live-code-card-"+strconv.Itoa(t.id))).FillWidth().MinWidth(0).
				Padding(theme.Space8).Radius(theme.RadiusM).Background(p.InsetChrome()).
				Border(theme.Hairline, p.Line).Gap(theme.Space6).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(theme.Space8).Children(func() {
					ui.Text(c, lang).Font(theme.CodeFont).FontSize(theme.FontCaption).TextColor(p.Text2).SingleLine()
					ui.Spacer(c)
					textButton(c.Key("md-live-code-copy-"+strconv.Itoa(t.id)), p, locales.ActionCopy(), buttonSmall).
						OnClick(func() {
							c.WriteClipboard(ed.doc.plainText())
						})
				})
				makeEditor()
			})
		} else {
			makeEditor()
		}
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
