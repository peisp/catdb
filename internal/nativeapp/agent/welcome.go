package agent

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
	"catdb/resources"
)

func (w *AgentPanel) focusComposer() {
	if input := w.composerInput; input != nil {
		input.Focus()
		w.post(func() {
			if input == w.composerInput {
				end := len([]rune(w.Composer.Peek()))
				input.SetTextSelection(end, end)
			}
		})
	}
}

func (w *AgentPanel) replyLabel(reply string) {
	ui.Row().Style(s.Align(s.Center), widgets.Gap(6)).Children(func() {
		ui.Image(resources.AppLogo()).Style(s.Width(26), s.Height(26))
		ui.Text(locales.AgentTitle()).Style(widgets.Fs(13), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary), s.Grow(1))
		if reply != "" {
			w.headerButton(widgets.Icons.Copy, locales.AgentCopyReply(), func() { core.CopyWithToast(w.App, reply) })
		}
	})
}

func (w *AgentPanel) welcome() {
	ui.Column().Style(widgets.Pad(18, 6, 8), widgets.Gap(14)).Children(func() {
		ui.Column().Style(s.Align(s.Center), widgets.Gap(10)).Children(func() {
			ui.Image(resources.AppLogo()).Style(s.Width(54), s.Height(54))
			ui.Text(locales.AgentNoMessages()).Style(widgets.Fs(16), s.FontWeight(s.Semibold), s.TextAlign(s.Center), s.TextColor(widgets.ColorTextPrimary))
		})
		ui.Show(w.Ready.Get, func() {
			ui.Show(func() bool { return w.Composer.Get() == "" && !w.busy() }, func() {
				ui.Column().Style(widgets.Gap(8)).Children(func() {
					w.starter(widgets.Icons.GitBranch, locales.AgentExploreTables(), locales.AgentExplorePrompt())
					w.starter(widgets.Icons.Search, locales.AgentReviewIndexes(), locales.AgentIndexPrompt())
					w.starter(widgets.Icons.Code, locales.AgentWriteQuery(), locales.AgentQueryPrompt())
				})
			}, func() {})
		}, func() {
			ui.Column().Style(s.Align(s.Center), widgets.Gap(12)).Children(func() {
				ui.Show(w.hasModels.Get, func() { ui.Text(locales.AgentNeedProvider()).Style(widgets.WelcomeHint) }, func() {
					ui.Text(locales.AgentConfigureModel()).Style(widgets.WelcomeHint, s.TextAlign(s.Center))
					ui.PrimaryButton(locales.AgentOpenSettings()).OnClick(w.openSettings)
				})
			})
		})
	})
}

// Starters only fill an empty draft. They never send a request.
func (w *AgentPanel) starter(icon *ui.SVG, label, prompt string) {
	ui.Row().Style(widgets.Pad(10, 12), widgets.Gap(10), s.Align(s.Center), s.Radius(10), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator.Alpha(.8)),
		s.Hover(s.Background(widgets.ColorChrome)), s.Pressed(s.Background(widgets.ColorHoverFill))).Role(ui.RoleButton).Focusable().Label(label).Tooltip(prompt).
		OnClick(func() {
			if w.Composer.Peek() != "" || w.busy() {
				return
			}
			w.Composer.Set(prompt)
			w.focusComposer()
		}).Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(widgets.ColorAccent))
		ui.Text(label).Style(widgets.Fs(13), s.Grow(1), s.TextColor(widgets.ColorTextPrimary))
		ui.Icon(widgets.Icons.CornerDownLeft).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorTextTertiary))
	})
}
