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

// startLiveEdit opens the Markdown source of [start,end) in the inline editor
// of the live preview pane.
func (w *Workbench) startLiveEdit(t *docTab, start, end int) {
	if t == nil || t.st == nil || t.st.ReadOnly {
		return
	}
	if t.liveActive {
		w.syncLiveDraft(t)
	}
	src := t.st.Buffer.String()
	if start < 0 || end > len(src) || start > end {
		return
	}
	t.liveActive = true
	t.liveStart = start
	t.liveEnd = end
	t.liveDraft = src[start:end]
	t.liveSelStart = -1
	t.liveSelEnd = -1
	t.livePending = livePendingEdit{}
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
		t.livePending = livePendingEdit{}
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

func (w *Workbench) finishLiveEdit(t *docTab) {
	if t == nil {
		return
	}
	if t.liveActive {
		w.syncLiveDraft(t)
	}
	t.liveActive = false
	t.livePending = livePendingEdit{}
	t.liveFocus = false
}

// markdownLivePane is the editable live preview between source editing and
// fullscreen preview. Top-level Markdown blocks render with the native preview
// renderer; clicking a block replaces it in place with an inline Markdown editor,
// formatting toolbar and live draft preview. Task checkboxes write straight back
// into the shared document.
func (w *Workbench) markdownLivePane(c *ui.Context, p *theme.Palette, t *docTab) {
	if t.st.ReadOnly {
		t.liveActive = false
		t.livePending = livePendingEdit{}
	}
	src := t.st.Buffer.String()
	if t.liveActive && (t.liveStart < 0 || t.liveEnd < t.liveStart || t.liveEnd > len(src)) {
		t.liveActive = false
		t.livePending = livePendingEdit{}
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

func (w *Workbench) liveShortcutMod() ui.Modifiers {
	if w.goos == "darwin" {
		return ui.Super
	}
	return ui.Ctrl
}

func (w *Workbench) markdownLiveActiveBlock(c *ui.Context, p *theme.Palette, t *docTab) {
	previewOpts := w.markdownLiveOptions(p, t, func(line int, checked bool) {
		if !t.liveActive || t.st.ReadOnly {
			return
		}
		updated, ok := toggleMarkdownTask(t.liveDraft, line, checked)
		if !ok || updated == t.liveDraft {
			return
		}
		t.liveDraft = updated
		w.syncLiveDraft(t)
	})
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

		ta := ui.TextAreaBase(c.Key("md-live-input-"+strconv.Itoa(t.id)), &t.liveDraft).
			Bind(&t.liveInput).FillWidth().MinWidth(0).Lines(3, 16).
			Padding(theme.Space8, theme.Space10).Radius(theme.RadiusM).
			Font(theme.CodeFont).FontSize(theme.FontSmall).TextColor(p.Text).
			CaretColor(p.Accent).Background(p.Base).Border(theme.Hairline, p.Line).
			Label(locales.MarkdownLiveEditing())
		ta.OnChange(func() {
			w.syncLiveDraft(t)
		})
		w.applyLivePending(ta, t)
		if t.liveFocus {
			t.liveFocus = false
			t.liveInput.Focus(c)
		}
		selStart, selEnd := ta.TextSelection()
		if selStart < 0 {
			selStart = 0
		}
		if selEnd < selStart {
			selEnd = selStart
		}
		t.liveSelStart, t.liveSelEnd = selStart, selEnd

		if slashLine, query, ok := liveSlashQuery(t.liveDraft, selStart, selEnd); ok {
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
									t.livePending = livePendingEdit{
										format:     cmd.format,
										slashStart: slashLine,
										slashEnd:   selStart,
									}
									t.liveFocus = true
								})
						}
					})
				})
			}
		}

		w.markdownLiveToolbar(c, p, t)

		// Rendered preview of the current draft updates as the inline editor changes.
		ui.Column(c.Key("md-live-preview-"+strconv.Itoa(t.id))).FillWidth().MinWidth(0).
			AlignItems(ui.Stretch).Padding(theme.Space8).Radius(theme.RadiusM).
			Background(p.Base).Border(theme.Hairline, p.Line).Children(func() {
			mygomd.View(c, t.liveDraft, previewOpts)
		})

		t.liveInput.OnShortcut(c, 0, ui.KeyEscape, func() {
			w.finishLiveEdit(t)
		})
		mod := w.liveShortcutMod()
		t.liveInput.OnShortcut(c, mod, ui.KeyB, func() {
			t.livePending = livePendingEdit{format: liveFmtBold}
			t.liveFocus = true
		})
		t.liveInput.OnShortcut(c, mod, ui.KeyI, func() {
			t.livePending = livePendingEdit{format: liveFmtItalic}
			t.liveFocus = true
		})
		t.liveInput.OnShortcut(c, mod, ui.KeyE, func() {
			t.livePending = livePendingEdit{format: liveFmtCode}
			t.liveFocus = true
		})
		t.liveInput.OnShortcut(c, mod, ui.KeyK, func() {
			t.livePending = livePendingEdit{format: liveFmtLink}
			t.liveFocus = true
		})
		t.liveInput.OnShortcut(c, mod|ui.Shift, ui.KeyX, func() {
			t.livePending = livePendingEdit{format: liveFmtStrike}
			t.liveFocus = true
		})
	})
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
				t.livePending = livePendingEdit{format: tool.format}
				t.liveFocus = true
			})
			b.Children(func() {
				ui.Text(c, tool.symbol).Font(theme.CodeFont).FontSize(theme.FontCaption).
					FontWeight(theme.WeightSemibold).TextColor(p.Text).SingleLine()
			})
		}
	})
}

func (w *Workbench) applyLivePending(ta ui.Element, t *docTab) {
	pending := t.livePending
	if pending.format == liveFmtNone {
		return
	}
	t.livePending = livePendingEdit{}
	oldDraft := t.liveDraft
	workDraft := oldDraft
	start, end := t.liveSelStart, t.liveSelEnd
	runes := []rune(workDraft)
	if start < 0 || start > len(runes) {
		start = len(runes)
	}
	if end < start || end > len(runes) {
		end = start
	}
	if pending.slashEnd > pending.slashStart && pending.slashEnd <= len(runes) {
		rs := append(append([]rune{}, runes[:pending.slashStart]...), runes[pending.slashEnd:]...)
		workDraft = string(rs)
		start, end = pending.slashStart, pending.slashStart
	}
	newDraft, newStart, newEnd := applyLiveFormat(workDraft, start, end, pending.format)
	if newDraft != oldDraft {
		ta.ReplaceText(0, len([]rune(oldDraft)), newDraft)
		w.syncLiveDraft(t)
	}
	ta.SetTextSelection(newStart, newEnd)
	t.liveFocus = true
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

func liveSlashQuery(draft string, selStart, selEnd int) (lineStart int, query string, ok bool) {
	if selStart != selEnd {
		return 0, "", false
	}
	rs := []rune(draft)
	if selStart < 0 || selStart > len(rs) {
		return 0, "", false
	}
	lineStart = selStart
	for lineStart > 0 && rs[lineStart-1] != '\n' {
		lineStart--
	}
	prefix := string(rs[lineStart:selStart])
	if !strings.HasPrefix(prefix, "/") || strings.ContainsAny(prefix, " \t\n") || len([]rune(prefix)) > 24 {
		return 0, "", false
	}
	return lineStart, strings.ToLower(strings.TrimPrefix(prefix, "/")), true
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

// applyLiveFormat performs an inline or block Markdown edit on a block draft.
// Selections are rune offsets, as the text area API uses.
func applyLiveFormat(src string, selStart, selEnd int, format liveFormat) (string, int, int) {
	rs := []rune(src)
	selStart = min(max(selStart, 0), len(rs))
	selEnd = min(max(selEnd, 0), len(rs))
	if selEnd < selStart {
		selStart, selEnd = selEnd, selStart
	}
	switch format {
	case liveFmtBold:
		out, start, end := liveWrapRunes(rs, selStart, selEnd, "**", "**")
		return string(out), start, end
	case liveFmtItalic:
		out, start, end := liveWrapRunes(rs, selStart, selEnd, "*", "*")
		return string(out), start, end
	case liveFmtStrike:
		out, start, end := liveWrapRunes(rs, selStart, selEnd, "~~", "~~")
		return string(out), start, end
	case liveFmtCode:
		out, start, end := liveWrapRunes(rs, selStart, selEnd, "`", "`")
		return string(out), start, end
	case liveFmtLink:
		out, start, end := liveLinkRunes(rs, selStart, selEnd)
		return string(out), start, end
	case liveFmtHeading1, liveFmtHeading2, liveFmtBullet, liveFmtNumbered, liveFmtTask, liveFmtQuote, liveFmtCodeBlock:
		return applyLiveBlockFormat(src, selStart, selEnd, format)
	default:
		return src, selStart, selEnd
	}
}

func liveWrapRunes(rs []rune, start, end int, open, close string) ([]rune, int, int) {
	openR := []rune(open)
	closeR := []rune(close)
	if start == end {
		out := append([]rune{}, rs[:start]...)
		out = append(out, openR...)
		caret := len(out)
		out = append(out, closeR...)
		out = append(out, rs[start:]...)
		return out, caret, caret
	}
	if start >= len(openR) && end+len(closeR) <= len(rs) &&
		runesAt(rs, start-len(openR), openR) && runesAt(rs, end, closeR) {
		out := append([]rune{}, rs[:start-len(openR)]...)
		newStart := len(out)
		out = append(out, rs[start:end]...)
		newEnd := len(out)
		out = append(out, rs[end+len(closeR):]...)
		return out, newStart, newEnd
	}
	out := append([]rune{}, rs[:start]...)
	out = append(out, openR...)
	newStart := len(out)
	out = append(out, rs[start:end]...)
	newEnd := len(out)
	out = append(out, closeR...)
	out = append(out, rs[end:]...)
	return out, newStart, newEnd
}

func liveLinkRunes(rs []rune, start, end int) ([]rune, int, int) {
	urlText := "url"
	out := append([]rune{}, rs[:start]...)
	out = append(out, '[')
	out = append(out, rs[start:end]...)
	out = append(out, ']', '(', ')')
	urlStart := len(out) - 1
	// Insert the placeholder URL and select it so typing replaces it.
	out = out[:len(out)-1]
	out = append(out, []rune(urlText)...)
	out = append(out, ')')
	out = append(out, rs[end:]...)
	return out, urlStart, urlStart + len([]rune(urlText))
}

func runesAt(rs []rune, at int, want []rune) bool {
	if at < 0 || at+len(want) > len(rs) {
		return false
	}
	for i := range want {
		if rs[at+i] != want[i] {
			return false
		}
	}
	return true
}

func applyLiveBlockFormat(src string, start, end int, format liveFormat) (string, int, int) {
	rs := []rune(src)
	lineStart, lineEnd := liveLineRange(rs, start, end)
	seg := string(rs[lineStart:lineEnd])

	if format == liveFmtCodeBlock {
		lines := strings.Split(src, "\n")
		openIdx, closeIdx := -1, -1
		for i, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if openIdx < 0 {
				openIdx = i
			}
			closeIdx = i
		}
		if openIdx >= 0 && closeIdx > openIdx &&
			strings.HasPrefix(strings.TrimSpace(lines[openIdx]), "```") &&
			strings.TrimSpace(lines[closeIdx]) == "```" {
			var outLines []string
			outLines = append(outLines, lines[:openIdx]...)
			inner := lines[openIdx+1 : closeIdx]
			outLines = append(outLines, inner...)
			outLines = append(outLines, lines[closeIdx+1:]...)
			unwrapped := strings.Join(outLines, "\n")
			caret := len([]rune(strings.Join(lines[:openIdx], "\n")))
			if openIdx > 0 {
				caret++
			}
			caret += len([]rune(strings.Join(inner, "\n")))
			return unwrapped, caret, caret
		}
		wrapped := "```\n" + seg + "\n```"
		out := append([]rune{}, rs[:lineStart]...)
		out = append(out, []rune(wrapped)...)
		out = append(out, rs[lineEnd:]...)
		caret := lineStart + len([]rune("```\n"))
		return string(out), caret, caret
	}

	lines := strings.Split(seg, "\n")
	nonEmpty := 0
	allMatch := true
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		nonEmpty++
		if !liveLineMatchesFormat(line, format) {
			allMatch = false
		}
	}
	if nonEmpty == 0 {
		lines = []string{""}
	}
	prefix := liveBlockPrefix(format)
	if nonEmpty > 0 && allMatch {
		for i, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			lines[i] = liveStripBlockPrefix(line)
		}
	} else {
		for i, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			lines[i] = prefix + liveStripBlockPrefix(line)
		}
		if nonEmpty == 0 {
			lines[0] = prefix
		}
	}
	newText := strings.Join(lines, "\n")
	out := append([]rune{}, rs[:lineStart]...)
	out = append(out, []rune(newText)...)
	out = append(out, rs[lineEnd:]...)
	caret := lineStart + len([]rune(newText))
	return string(out), caret, caret
}

func liveBlockPrefix(format liveFormat) string {
	switch format {
	case liveFmtHeading1:
		return "# "
	case liveFmtHeading2:
		return "## "
	case liveFmtBullet:
		return "- "
	case liveFmtNumbered:
		return "1. "
	case liveFmtTask:
		return "- [ ] "
	case liveFmtQuote:
		return "> "
	default:
		return ""
	}
}

func liveLineMatchesFormat(line string, format liveFormat) bool {
	trimmed := strings.TrimLeft(line, " \t")
	switch format {
	case liveFmtHeading1:
		return strings.HasPrefix(trimmed, "# ") && !strings.HasPrefix(trimmed, "## ")
	case liveFmtHeading2:
		return strings.HasPrefix(trimmed, "## ")
	case liveFmtBullet:
		return (strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ")) &&
			!isLiveTaskLine(trimmed) && !isLiveOrderedLine(trimmed)
	case liveFmtNumbered:
		return isLiveOrderedLine(trimmed)
	case liveFmtTask:
		return isLiveTaskLine(trimmed)
	case liveFmtQuote:
		return strings.HasPrefix(trimmed, "> ")
	default:
		return false
	}
}

func isLiveTaskLine(line string) bool {
	for _, marker := range []string{"- ", "* ", "+ "} {
		if strings.HasPrefix(line, marker+"[ ] ") || strings.HasPrefix(line, marker+"[x] ") || strings.HasPrefix(line, marker+"[X] ") {
			return true
		}
	}
	return false
}

func isLiveOrderedLine(line string) bool {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 0 && strings.HasPrefix(line[i:], ". ")
}

func liveStripBlockPrefix(line string) string {
	trimmed := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(trimmed, "#") {
		j := 0
		for j < len(trimmed) && trimmed[j] == '#' {
			j++
		}
		if j > 0 && j <= 6 && strings.HasPrefix(trimmed[j:], " ") {
			return trimmed[j+1:]
		}
	}
	if strings.HasPrefix(trimmed, "> ") {
		return trimmed[2:]
	}
	for _, marker := range []string{"- [ ] ", "- [x] ", "- [X] ", "* [ ] ", "* [x] ", "* [X] ", "+ [ ] ", "+ [x] ", "+ [X] "} {
		if strings.HasPrefix(trimmed, marker) {
			return trimmed[len(marker):]
		}
	}
	for _, marker := range []string{"- ", "* ", "+ "} {
		if strings.HasPrefix(trimmed, marker) {
			return trimmed[len(marker):]
		}
	}
	if i := orderedMarkerLen(trimmed); i > 0 {
		return trimmed[i:]
	}
	return trimmed
}

func orderedMarkerLen(line string) int {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i > 0 && strings.HasPrefix(line[i:], ". ") {
		return i + 2
	}
	return 0
}

func liveLineRange(rs []rune, start, end int) (int, int) {
	lineStart := start
	for lineStart > 0 && rs[lineStart-1] != '\n' {
		lineStart--
	}
	last := end
	if last > start {
		last--
	} else {
		last = start
	}
	if last > len(rs) {
		last = len(rs)
	}
	lineEnd := last
	for lineEnd < len(rs) && rs[lineEnd] != '\n' {
		lineEnd++
	}
	return lineStart, lineEnd
}
