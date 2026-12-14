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

var StatusSep = s.Of(s.Width(1), s.Height(12), s.Background(ColorSeparator), s.NoShrink(true))

var QueryBar = s.Of(s.Height(36), s.NoShrink(true), Pad(0, 8), Gap(2), s.Align(s.Center),
	s.Background(ColorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(ColorSeparator))

var ViewStatus = s.Of(Fs(11), s.TextColor(ColorTextSecondary), s.NoWrap(true))

var ResultFooterStyle = s.Of(s.Height(28), s.NoShrink(true), Pad(0, 10), Gap(8), s.Align(s.Center),
	s.Background(ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(ColorSeparator))

var ResultHintBox = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), Gap(8), Pad(20))

var ResultHint = s.Of(Fs(12), s.TextColor(ColorTextSecondary), s.LineHeight(1.45), s.MaxWidth(420), s.TextAlign(s.Center))

var ResultError = s.Of(ResultHint, s.TextColor(ColorDanger))

// ErrorCard is a pane's failure state: a quiet danger-tinted callout, wide
// enough for a driver message to read, with the code beside its title.
var ErrorCard = s.Of(s.Width(s.Fill), s.MaxWidth(560), s.MinWidth(0), Gap(8), Pad(14, 16), s.Radius(10),
	s.Background(ColorDanger.Alpha(0.06)), s.BorderWidth(1), s.BorderColor(ColorDanger.Alpha(0.18)))

var ErrorCardTitle = s.Of(Fs(12), s.FontWeight(s.Semibold), s.TextColor(ColorTextPrimary), s.NoWrap(true))

var ErrorCardCode = s.Of(Fs(10.5), s.Font("monospace"), s.TextColor(ColorDanger), s.Opacity(0.85), s.NoWrap(true))

var ErrorCardText = s.Of(Fs(12), s.TextColor(ColorTextPrimary), s.LineHeight(1.55))

var // NULLs are italic and faded rather than a color of their own, so a
// chosen cell shows them in its text color too.
GridNull = s.Of(GridCell, s.Italic(true), s.Opacity(0.6))

var // GridNullBadge sets an actual NULL apart from the string "NULL": a quiet
// pill, so the word alone never reads as a value.
GridNullBadge = s.Of(Fs(10), s.Font("monospace"), s.Italic(true),
	s.TextColor(ColorTextTertiary), s.Background(ColorSeparator.Alpha(0.5)),
	s.Padding(0, 4), s.Radius(3), s.NoWrap(true))

var GridEditInput = s.Of(Fs(12), s.Font("monospace"), s.TextColor(ColorTextPrimary),
	s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	s.Padding(0), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent))

var TreeBadge = s.Of(Fs(9), s.TextColor(ColorTextTertiary), s.NoWrap(true))

var SectionTitle = s.Of(Fs(13), s.FontWeight(s.Semibold), s.TextColor(ColorTextPrimary))

var StructEmpty = s.Of(Fs(12), s.TextColor(ColorTextTertiary))

var SidebarTitle = s.Of(Fs(11), Tracking(0.5), s.TextColor(ColorTextSecondary), s.Opacity(0.75), s.NoWrap(true), s.Grow(1))

var GroupEmpty = s.Of(Fs(11), s.TextColor(ColorTextTertiary), s.PaddingLeft(Space(12)), s.NoWrap(true))
