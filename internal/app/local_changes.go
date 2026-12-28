package app

import (
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// recentProjectModified returns the filesystem modification time of a recent
// project when it is a local path, falling back to the time it was last
// opened for missing, remote and virtual workspaces.
func recentProjectModified(e session.RecentEntry) time.Time {
	if !e.Missing && e.Path != "" {
		if info, err := os.Stat(e.Path); err == nil {
			return info.ModTime()
		}
	}
	return e.Opened
}

// sortedRecentProjects returns entries ordered by the local-only sorting
// preference (name or modification time, ascending or descending).
func (w *Workbench) sortedRecentProjects(entries []session.RecentEntry) []session.RecentEntry {
	out := slices.Clone(entries)
	by := w.set.LocalRecentProjectSortBy
	if by != settings.RecentProjectSortName {
		by = settings.RecentProjectSortModified
	}
	desc := w.set.LocalRecentProjectSortOrder != settings.RecentProjectSortAsc
	slices.SortStableFunc(out, func(a, b session.RecentEntry) int {
		cmp := 0
		if by == settings.RecentProjectSortName {
			an := strings.ToLower(projectBaseName(a.Path))
			bn := strings.ToLower(projectBaseName(b.Path))
			cmp = strings.Compare(an, bn)
			if cmp == 0 {
				cmp = strings.Compare(a.Path, b.Path)
			}
		} else {
			am, bm := recentProjectModified(a), recentProjectModified(b)
			switch {
			case am.Before(bm):
				cmp = -1
			case am.After(bm):
				cmp = 1
			default:
				cmp = strings.Compare(strings.ToLower(projectBaseName(a.Path)), strings.ToLower(projectBaseName(b.Path)))
			}
		}
		if desc {
			cmp = -cmp
		}
		return cmp
	})
	return out
}

// recentSortControls renders the compact sort-by and sort-order segmented
// controls shown above the recent projects list and kept in sync with the
// "独有改动 › 最近项目" settings page.
func (w *Workbench) recentSortControls(c *ui.Context, p *theme.Palette) {
	by := 0
	if w.set.LocalRecentProjectSortBy == settings.RecentProjectSortName {
		by = 0
	} else {
		by = 1
	}
	Pills(c.Key("recent-sort-by"), locales.LocalRecentSortBy(), &by, []Pill{
		{Text: locales.LocalSortByName()},
		{Text: locales.LocalSortByModified()},
	})
	nextBy := settings.RecentProjectSortModified
	if by == 0 {
		nextBy = settings.RecentProjectSortName
	}
	if w.set.LocalRecentProjectSortBy != nextBy {
		w.set.LocalRecentProjectSortBy = nextBy
		w.commitSettings()
	}

	order := 1
	if w.set.LocalRecentProjectSortOrder == settings.RecentProjectSortAsc {
		order = 0
	}
	Pills(c.Key("recent-sort-order"), locales.LocalRecentSortOrder(), &order, []Pill{
		{Text: locales.LocalSortAscending()},
		{Text: locales.LocalSortDescending()},
	})
	nextOrder := settings.RecentProjectSortDesc
	if order == 0 {
		nextOrder = settings.RecentProjectSortAsc
	}
	if w.set.LocalRecentProjectSortOrder != nextOrder {
		w.set.LocalRecentProjectSortOrder = nextOrder
		w.commitSettings()
	}
}

func localSettingKey(key string) (settings.KeyInfo, bool) {
	for _, k := range settings.Keys() {
		if k.Key == key {
			return k, true
		}
	}
	return settings.KeyInfo{}, false
}

// localGroupHead paints a titled group of local-only settings.
func localGroupHead(c *ui.Context, p *theme.Palette, title, kind string, count int) {
	ui.Row(c.Key("head-"+title)).Gap(theme.Space8).AlignItems(ui.Center).Margin(theme.Space16, 0, theme.Space4, 0).Children(func() {
		ui.Text(c, title).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text)
		badge := ui.Text(c, kind).FontSize(theme.FontCaption).TextColor(p.AccentText).
			Background(p.Select).Padding(theme.Space2, theme.Space6).Radius(theme.RadiusS)
		_ = badge
		ui.Box(c).Height(theme.Hairline).Grow(1).Background(p.Line)
		ui.Text(c, locales.LocalGroupCount(count)).FontSize(theme.FontCaption).TextColor(p.Text3)
	})
}

// localChangesSettings renders the "独有改动" page, grouped by kind.
func (w *Workbench) localChangesSettings(c *ui.Context, p *theme.Palette, matches func(...string) bool) bool {
	localText := func() []string {
		parts := []string{locales.SettingsCatLocal(), locales.LocalSettingsDescription()}
		for _, title := range []string{
			locales.LocalGroupTabs(), locales.LocalGroupEditor(), locales.LocalGroupMarkdown(),
			locales.LocalGroupRecent(), locales.LocalGroupUpdate(),
		} {
			parts = append(parts, title)
		}
		for _, key := range []string{
			"local.doubleClickCloseTab", "local.commentStyle", "local.recentProjectSortBy",
			"local.recentProjectSortOrder", "update.autoCheck",
		} {
			parts = append(parts, key, settingName(key), settingHint(key))
		}
		parts = append(parts, locales.LocalLivePreviewTitle(), locales.LocalLivePreviewDesc(),
			locales.LocalAutoUpdateLocked(), locales.LocalAutoUpdateDesc())
		return parts
	}
	showAll := matches(localText()...)
	any := false
	rowMatches := func(key string, extra ...string) bool {
		texts := append([]string{key, settingName(key), settingHint(key)}, extra...)
		return showAll || matches(texts...)
	}
	addSetting := func(key string) {
		k, ok := localSettingKey(key)
		if !ok || !rowMatches(key) {
			return
		}
		w.settingItem(c.Key(key), p, k)
		any = true
	}
	ui.Text(c, locales.SettingsCatLocal()).FontSize(theme.FontTitle).FontWeight(theme.WeightSemibold).
		TextColor(p.Text).Padding(theme.Space16, 0, theme.Space3, 0)
	ui.Text(c, locales.LocalSettingsDescription()).FontSize(theme.FontSmall).TextColor(p.Text2).
		Padding(0, 0, theme.Space12, 0)

	// 标签页
	if showAll || matches(locales.LocalGroupTabs(), "local.doubleClickCloseTab", locales.LocalSettingDoubleClickCloseTab()) {
		localGroupHead(c, p, locales.LocalGroupTabs(), locales.LocalKindFeature(), 1)
		addSetting("local.doubleClickCloseTab")
	}

	// 编辑器
	if showAll || matches(locales.LocalGroupEditor(), "local.commentStyle", locales.LocalSettingCommentStyle()) {
		localGroupHead(c, p, locales.LocalGroupEditor(), locales.LocalKindChange(), 1)
		addSetting("local.commentStyle")
	}

	// Markdown
	if showAll || matches(locales.LocalGroupMarkdown(), locales.LocalLivePreviewTitle(), locales.LocalLivePreviewDesc()) {
		localGroupHead(c, p, locales.LocalGroupMarkdown(), locales.LocalKindFeature(), 1)
		w.localLivePreviewRow(c, p)
		any = true
	}

	// 最近项目
	if showAll || matches(locales.LocalGroupRecent(), "local.recentProjectSortBy", "local.recentProjectSortOrder",
		locales.LocalSettingRecentSortBy()) {
		localGroupHead(c, p, locales.LocalGroupRecent(), locales.LocalKindFeature(), 2)
		addSetting("local.recentProjectSortBy")
		addSetting("local.recentProjectSortOrder")
	}

	// 更新
	if showAll || matches(locales.LocalGroupUpdate(), "update.autoCheck", locales.LocalAutoUpdateLocked()) {
		localGroupHead(c, p, locales.LocalGroupUpdate(), locales.LocalKindChange(), 1)
		w.localAutoUpdateRow(c, p)
		any = true
	}
	return any
}

func (w *Workbench) localLivePreviewRow(c *ui.Context, p *theme.Palette) {
	ui.Column(c.Key("local-live-preview")).Padding(theme.Space12, 0).Gap(theme.Space8).AlignItems(ui.Stretch).
		BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
		ui.Row(c).Gap(theme.Space16).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space3).Children(func() {
				ui.Text(c, locales.LocalLivePreviewTitle()).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text)
				ui.Text(c, locales.LocalLivePreviewDesc()).FontSize(theme.FontSmall).TextColor(p.Text2)
			})
			textButton(c.Key("go"), p, locales.LocalTryIt(), buttonSmallPrimary).OnClick(func() {
				w.openLivePreviewFromSettings()
			})
		})
	})
}

func (w *Workbench) openLivePreviewFromSettings() {
	t := w.activeTabIn(w.activeGroup)
	if isMarkdownTab(t) {
		t.preview = false
		w.setMarkdownMode(t, mdModeLive)
		w.toast(locales.ActionMarkdownLive())
		return
	}
	w.toast(locales.LocalLivePreviewNeedDoc())
}

func (w *Workbench) localAutoUpdateRow(c *ui.Context, p *theme.Palette) {
	off := false
	ui.Column(c.Key("local-auto-update")).Padding(theme.Space12, 0).Gap(theme.Space8).AlignItems(ui.Stretch).
		BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line).Children(func() {
		ui.Row(c).Gap(theme.Space16).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(theme.Space3).Children(func() {
				ui.Row(c).Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.LocalAutoUpdateTitle()).FontSize(theme.FontBody).FontWeight(theme.WeightSemibold).TextColor(p.Text)
					ui.Text(c, locales.LocalAutoUpdateLocked()).FontSize(theme.FontCaption).TextColor(p.AccentText).
						Background(p.Select).Padding(theme.Space2, theme.Space6).Radius(theme.RadiusS)
				})
				ui.Text(c, "update.autoCheck").Font(theme.CodeFont).FontSize(theme.FontCaption).TextColor(p.Text3).SingleLine()
				ui.Text(c, locales.LocalAutoUpdateDesc()).FontSize(theme.FontSmall).TextColor(p.Text2)
			})
			setButtonDisabled(ui.Switch(c.Key("locked-switch"), &off).Label(locales.SettingUpdateAutoCheck()), true)
		})
	})
}
