package main

// Ticks under the finger (#910): a phone or a tablet plays the feel of a
// track liked and a row of the queue moved, through
// MyGo's Haptics, UIKit's feedback generators on iOS and Android's haptic
// constants, as the user's settings allow them. iPads have none, nor do
// computers: nothing plays there.

import "github.com/egoist/mygo"

// The feels a tick plays, as MyGo names them.
const (
	feelLight     = "light"
	feelSelection = "selection"
)

// feel plays a haptic of kind; tests replace it.
var feel = func(kind string) {
	switch kind {
	case feelSelection:
		mygo.Haptics.Selection()
	default:
		mygo.Haptics.Light()
	}
}

// tick plays kind under the finger on a phone or a tablet.
func tick(kind string) {
	if onPhone {
		feel(kind)
	}
}
