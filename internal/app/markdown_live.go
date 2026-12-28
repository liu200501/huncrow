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

// startLiveEdit opens the Markdown source of [start,end) in the inline editor
// of the live preview pane.
func (w *Workbench) startLiveEdit(t *docTab, start, end int) {
	if t == nil || t.st == nil || t.st.ReadOnly {
		return
	}
	src := t.st.Buffer.String()
	if start < 0 || end > len(src) || start > end {
		return
	}
	t.liveActive = true
	t.liveStart = start
	t.liveEnd = end
	t.liveDraft = src[start:end]
	t.liveFocus = true
}

// syncLiveDraft writes the inline editor's draft back into the shared buffer,
// keeping the active source range in sync so the preview updates live.
func (w *Workbench) syncLiveDraft(t *docTab) {
	if t == nil || t.st == nil || t.st.ReadOnly || !t.liveActive {
		return
	}
	old := t.st.Buffer.String()
	if t.liveStart < 0 || t.liveEnd < t.liveStart || t.liveEnd > len(old) {
		t.liveActive = false
		return
	}
	if old[t.liveStart:t.liveEnd] == t.liveDraft {
		return
	}
	updated := old[:t.liveStart] + t.liveDraft + old[t.liveEnd:]
	t.liveEnd = t.liveStart + len(t.liveDraft)
	t.st.Buffer.Edit(textEdit(old, updated))
	t.preview = false
}

// markdownLivePane is the editable live preview between source editing and
// fullscreen preview. Top-level Markdown blocks render with the native preview
// renderer; clicking a block edits its source in place, and task checkboxes
// toggle straight back into the shared document.
func (w *Workbench) markdownLivePane(c *ui.Context, p *theme.Palette, t *docTab) {
	src := t.st.Buffer.String()
	if t.liveActive && (t.liveStart < 0 || t.liveEnd < t.liveStart || t.liveEnd > len(src)) {
		t.liveActive = false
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
					ui.Spacer(c)
					if t.liveActive {
						textButton(c.Key("md-live-done"), p, locales.ActionDone(), buttonSmall).OnClick(func() {
							w.syncLiveDraft(t)
							t.liveActive = false
						})
					}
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
				for i := 0; i < doc.Len(); {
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
						w.applyMarkdownTask(t, baseLine+line-1, checked)
						t.liveActive = false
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
	return opts
}

func (w *Workbench) markdownLiveActiveBlock(c *ui.Context, p *theme.Palette, t *docTab) {
	blockOpts := w.markdownLiveOptions(p, t, nil)
	ui.Column(c.Key("md-live-active-"+strconv.Itoa(t.id))).AlignItems(ui.Stretch).Gap(theme.Space8).
		Padding(theme.Space10).Radius(theme.RadiusL).Background(p.Elev).
		Border(theme.Hairline, p.Focus()).Children(func() {
		ui.Row(c).Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.LivePreview).FontSize(theme.IconSmall).TextColor(p.Accent)
			ui.Text(c, locales.MarkdownLiveEditing()).FontSize(theme.FontCaption).
				FontWeight(theme.WeightSemibold).TextColor(p.Text2).SingleLine()
			ui.Spacer(c)
			textButton(c.Key("done"), p, locales.ActionDone(), buttonSmall).OnClick(func() {
				w.syncLiveDraft(t)
				t.liveActive = false
			})
		})
		// Rendered preview of the draft updates as the inline editor changes.
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			mygomd.View(c, t.liveDraft, blockOpts)
		})
		ta := ui.TextAreaBase(c.Key("md-live-input-"+strconv.Itoa(t.id)), &t.liveDraft).
			Bind(&t.liveInput).FillWidth().MinWidth(0).Lines(3, 16).
			Padding(theme.Space8, theme.Space10).Radius(theme.RadiusM).
			Font(theme.CodeFont).FontSize(theme.FontSmall).TextColor(p.Text).
			CaretColor(p.Accent).Background(p.Base).Border(theme.Hairline, p.Line).
			Label(locales.MarkdownLiveEditing())
		if ta.Changed() {
			w.syncLiveDraft(t)
		}
		ta.OnChange(func() {
			w.syncLiveDraft(t)
		})
		t.liveInput.OnShortcut(c, 0, ui.KeyEscape, func() {
			w.syncLiveDraft(t)
			t.liveActive = false
		})
		if t.liveFocus {
			t.liveFocus = false
			t.liveInput.Focus(c)
		}
	})
}
