package widgets

import (
	s "github.com/egoist/mygo/style"
)

// Supplement the native focus ring on compact, borderless controls.
var KeyboardFocus = s.FocusVisible(s.Background(ColorAccent.Alpha(.13)), s.TextColor(ColorTextPrimary))

var IconButton = s.Of(KeyboardFocus, s.Width(24), s.Height(24), s.NoShrink(true), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
	s.TextColor(ColorTextSecondary), s.Hover(s.Background(ColorHoverFill)),
	s.Pressed(s.Background(ColorPressedFill)), s.Disabled(s.Opacity(0.4)))

var PrimaryIconButton = s.Of(IconButton, s.Background(ColorAccent), s.TextColor(ColorTextOnAccent),
	s.FocusVisible(s.Background(ColorAccent), s.TextColor(ColorTextOnAccent)), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))

var ActiveTool = s.Of(s.Background(ColorAccentSoft), s.TextColor(ColorAccent),
	s.Hover(s.Background(ColorAccent.Alpha(.22))), s.Pressed(s.Background(ColorAccent.Alpha(.30))))

var StatusDot = s.Of(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(4))

var GroupTitle = s.Of(Fs(11), s.FontWeight(s.Semibold), s.TextColor(ColorTextSecondary), s.NoWrap(true))
var DialogTitle = s.Of(Fs(16), s.FontWeight(s.Semibold), s.TextColor(ColorTextPrimary), s.LineHeight(1.35))
var DialogActions = s.Of(Gap(8), s.Align(s.Center), s.Justify(s.End), s.Wrap(true), s.PaddingTop(Space(4)))
var DangerAction = s.Of(s.TextColor(ColorDanger), s.Hover(s.Background(ColorDanger.Alpha(.10))),
	s.Pressed(s.Background(ColorDanger.Alpha(.18))))

var WelcomeHint = s.Of(Fs(12), s.TextColor(ColorTextSecondary), s.LineHeight(1.5))

var GridCell = s.Of(Fs(12), s.Font("monospace"), s.TextColor(ColorTextPrimary), s.NoWrap(true))

var GridPreview = s.Of(GridCell, s.NoWrap(false), s.SingleLine(true), s.MinWidth(0))

var GridRowNum = s.Of(Fs(11), s.Font("monospace"), s.TextColor(ColorTextSecondary), s.NoWrap(true))

var FieldTypeStyle = s.Of(Fs(10), s.TextColor(ColorTextTertiary), s.NoWrap(true), s.MaxLines(1))

var StatusSep = s.Of(s.Width(1), s.Height(12), s.Background(ColorSeparator), s.NoShrink(true))

var QueryBar = s.Of(s.Height(36), s.NoShrink(true), Pad(0, 8), Gap(4), s.Align(s.Center),
	s.Background(ColorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(ColorSeparator))

var ViewStatus = s.Of(Fs(11), s.TextColor(ColorTextSecondary), s.NoWrap(true))

var ResultFooterStyle = s.Of(s.Height(28), s.NoShrink(true), Pad(0, 10), Gap(8), s.Align(s.Center),
	s.Background(ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(ColorSeparator))

// The data grids' footer strip: the compact pager and status at the start,
// the page size (and the query footer's export) at its end.
var (
	ResultFooterBar         = s.Of(ResultFooterStyle, s.Height(30), Pad(0, 8), Gap(6))
	ResultFooterPagerButton = s.Of(IconButton, s.Width(18), s.Height(18), s.Radius(4))
	ResultFooterPageField   = s.Of(s.Width(30), s.MinWidth(0), s.Height(18), s.MinHeight(0),
		Fs(10), s.Padding(0, 2), s.TextAlign(s.Center))
	ResultFooterTotalText = s.Of(Fs(11), s.TextColor(ColorTextSecondary), s.NoWrap(true))
	ResultFooterAction    = s.Of(ButtonStyle, s.Height(18), Pad(0, 4), s.NoShrink(true), Fs(10))
	ResultFooterSizePick  = s.Of(s.Width(80), s.MinWidth(80), s.Height(22), Fs(11))
	ResultFooterExport    = s.Of(DropdownStyle, s.Height(22), Pad(0, 6), Fs(11))
	// The footer's SQL preview: one clipped line with the whole statement on
	// hover and a Copy action, as the legacy result footer had.
	FooterSQLBox   = s.Of(s.Width(0), s.Grow(1), s.MinWidth(56), s.Align(s.Center), Gap(6), s.PaddingLeft(Space(8)), s.BorderWidth(0, 0, 0, 1), s.BorderColor(ColorSeparator))
	FooterSQLLines = s.Of(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Direction(s.Vertical), Gap(1))
	FooterSQLLine  = s.Of(s.Align(s.Center), Gap(4), s.MinWidth(0))
	FooterSQLTag   = s.Of(Fs(10), s.TextColor(ColorTextSecondary), s.NoWrap(true), s.NoShrink(true))
	FooterSQLText  = s.Of(Fs(11), s.Font("monospace"), s.TextColor(ColorTextSecondary),
		s.LineHeight(1.1), s.SingleLine(true), s.MinWidth(0))
	FooterSQLCopy = s.Of(ButtonStyle, s.Height(22), Pad(0, 4), s.NoShrink(true), Fs(11))
)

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

var TreeBadge = s.Of(Fs(10), s.TextColor(ColorTextSecondary), s.NoWrap(true))

var SectionTitle = s.Of(Fs(13), s.FontWeight(s.Semibold), s.TextColor(ColorTextPrimary))

var StructEmpty = s.Of(Fs(12), s.TextColor(ColorTextSecondary))

var SidebarTitle = s.Of(GroupTitle, s.Grow(1))

var GroupEmpty = s.Of(Fs(11), s.TextColor(ColorTextTertiary), s.PaddingLeft(Space(12)), s.NoWrap(true))
