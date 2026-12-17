package nativeapp

import "github.com/egoist/mygo"

// fitWindowToWorkArea keeps the main window inside the work area of the
// display it overlaps most. Windows restores a saved window at its pixel size
// without fitting it to the current display, so on a smaller or scaled screen
// the window's bottom, with the workspace footer and the status bar, can sit
// behind the taskbar.
func fitWindowToWorkArea(w *mygo.Window) {
	if w == nil || w.IsMaximized() || w.IsFullScreen() {
		return
	}
	bounds := w.Bounds()
	if fitted := fitBoundsToWorkArea(bounds, mygo.Screen.Displays()); fitted != bounds {
		w.SetBounds(fitted)
	}
}

// fitBoundsToWorkArea shrinks window to the work area of the display it
// overlaps most, or to the primary display's when it overlaps none, and moves
// it inside that work area.
func fitBoundsToWorkArea(window mygo.Rectangle, displays []mygo.Display) mygo.Rectangle {
	work, ok := windowWorkArea(window, displays)
	if !ok {
		return window
	}
	width := min(window.Width, work.Width)
	height := min(window.Height, work.Height)
	x := max(work.X, min(window.X, work.X+work.Width-width))
	y := max(work.Y, min(window.Y, work.Y+work.Height-height))
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

// windowWorkArea is the work area of the display window overlaps most, or of
// the primary display when it overlaps none.
func windowWorkArea(window mygo.Rectangle, displays []mygo.Display) (mygo.Rectangle, bool) {
	best := -1
	var work mygo.Rectangle
	for _, d := range displays {
		if d.WorkArea.Width <= 0 || d.WorkArea.Height <= 0 {
			continue
		}
		w := min(window.X+window.Width, d.WorkArea.X+d.WorkArea.Width) - max(window.X, d.WorkArea.X)
		h := min(window.Y+window.Height, d.WorkArea.Y+d.WorkArea.Height) - max(window.Y, d.WorkArea.Y)
		if w <= 0 || h <= 0 {
			continue
		}
		if area := w * h; area > best {
			best, work = area, d.WorkArea
		}
	}
	if best >= 0 {
		return work, true
	}
	for _, d := range displays {
		if d.Primary && d.WorkArea.Width > 0 && d.WorkArea.Height > 0 {
			return d.WorkArea, true
		}
	}
	return mygo.Rectangle{}, false
}
