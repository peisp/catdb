package widgets

import (
	s "github.com/egoist/mygo/style"
)

var IconButton = s.Of(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
	s.TextColor(ColorTextSecondary), s.Hover(s.Background(ColorHoverFill)),
	s.Pressed(s.Background(ColorPressedFill)), s.Disabled(s.Opacity(0.4)))

var WelcomeHint = s.Of(Fs(12), s.TextColor(ColorTextSecondary), s.LineHeight(1.5))

var GridCell = s.Of(Fs(12), s.Font("monospace"), s.TextColor(ColorTextPrimary), s.NoWrap(true))

var GridRowNum = s.Of(Fs(11), s.Font("monospace"), s.TextColor(ColorTextTertiary), s.NoWrap(true))

var FieldTypeStyle = s.Of(Fs(10), s.TextColor(ColorTextTertiary), s.NoWrap(true), s.MaxLines(1))

var DDLText = s.Of(Fs(12), s.Font("monospace"), s.TextColor(ColorTextPrimary))
