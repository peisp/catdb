package bridge

import (
	"sync"
	"sync/atomic"
)

// dirtyTabs is the count of unsaved tabs the workspace cannot restore (table
// edits). The window's close handler reads it to decide whether to ask before
// closing; unsaved query tabs come back from the workspace snapshot instead.
var dirtyTabs atomic.Int32

// SetDirtyTabs records the unsaved-tab count. Negative values clamp to zero.
func SetDirtyTabs(n int) {
	if n < 0 {
		n = 0
	}
	dirtyTabs.Store(int32(n))
}

// DirtyTabs returns the current unsaved-tab count.
func DirtyTabs() int { return int(dirtyTabs.Load()) }

// closeOverride is set when the user confirmed discarding unsaved work, so the
// next close attempt succeeds.
var (
	closeOverrideMu sync.Mutex
	closeOverride   bool
)

// AllowNextClose makes the next window close succeed even with dirty tabs.
func AllowNextClose() {
	closeOverrideMu.Lock()
	defer closeOverrideMu.Unlock()
	closeOverride = true
}

// ConsumeCloseOverride checks and clears the override flag atomically.
func ConsumeCloseOverride() bool {
	closeOverrideMu.Lock()
	defer closeOverrideMu.Unlock()
	if closeOverride {
		closeOverride = false
		return true
	}
	return false
}
