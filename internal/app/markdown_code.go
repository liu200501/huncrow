package app

import (
	"github.com/egoist/mygo/ui"
	mygomd "github.com/egoist/mygo/ui/markdown"

	"github.com/Licoy/huncrow/internal/theme"
)

// deepSeekCodeBlock renders Markdown code blocks in the style of the DeepSeek
// web client: a softly rounded card with a header strip showing the language
// on the left and the copy control on the right, followed by highlighted code.
func (w *Workbench) deepSeekCodeBlock(p *theme.Palette) func(c *ui.Context, b *mygomd.CodeBlockView) {
	return func(c *ui.Context, b *mygomd.CodeBlockView) {
		lang := b.Language
		if lang == "" {
			lang = "text"
		}
		box := ui.Column(c).Background(p.InsetChrome()).Border(theme.Hairline, p.Line).
			Radius(theme.RadiusL).AlignSelf(ui.Stretch).Clip().Role(ui.RoleGroup).Label("Code, " + lang)
		box.Children(func() {
			head := ui.Row(c).AlignItems(ui.Center).Gap(theme.Space8).
				Padding(theme.Space6, theme.Space12).Background(p.Elev).
				BorderWidth(0, 0, theme.Hairline, 0).BorderColor(p.Line)
			head.Children(func() {
				ui.Text(c, lang).Font(theme.CodeFont).FontSize(theme.FontCaption).TextColor(p.Text3).SingleLine()
				ui.Spacer(c)
				b.CopyButton(c)
			})
			b.Body(c)
		})
	}
}
