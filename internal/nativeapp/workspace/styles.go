package workspace

import (
	s "github.com/egoist/mygo/style"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
)

var // Workspace tab strip: 36px, chrome, the selected tab has the same accent
// underline as the section tabs.
tabStrip = s.Of(s.Height(core.WorkspaceTabHeight), s.NoShrink(true), s.Align(s.Center), s.Background(widgets.ColorChrome),
	s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))

var tabBase = s.Of(s.Height(core.WorkspaceTabHeight), s.MinWidth(100), s.MaxWidth(220), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(6), s.Align(s.Center))

var // Only what the chosen tab adds to tabBase: s.When takes constants alone.
tabActive = s.Of(s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 2, 0), s.BorderColor(widgets.ColorAccent))

var tabIcon = s.Of(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(widgets.ColorTextSecondary))

// tabDivider is the hairline between neighbouring tabs, drawn at each tab's
// right edge so it scrolls and moves with the tab.
var tabDivider = s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(0), s.Width(1),
	s.Background(widgets.ColorSeparator))
