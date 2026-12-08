package main

import (
	"runtime"
	_ "unsafe" // go:linkname

	_ "github.com/egoist/mygo/ui"
)

// mygoOverscroll is how MyGo's scroll views go past their ends under a
// finger (ui.overscrollKind): 0 not at all, 1 iOS's bounce, 2 Android's
// stretch.
//
// shortcut: MyGo has no setting of its own for it; a MyGo that renames
// the variable fails to link, one that changes its values needs this
// changed with it.
//
//go:linkname mygoOverscroll github.com/egoist/mygo/ui.overscrollKind
var mygoOverscroll uint8

const overscrollBounce = 1

func init() {
	// Android's stretch scales the whole page each frame, which took a
	// phone's GPU 150 to 480 ms a frame where scrolling takes 3: the bounce
	// moves the page as scrolling does, and pull to refresh keeps working.
	if runtime.GOOS == "android" {
		mygoOverscroll = overscrollBounce
	}
}
