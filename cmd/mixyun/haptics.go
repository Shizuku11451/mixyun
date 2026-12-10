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
	feelMedium    = "medium"
	feelSelection = "selection"
	feelSuccess   = "success"
)

// feel plays a haptic of kind; tests replace it.
var feel = func(kind string) {
	switch kind {
	case feelSelection:
		mygo.Haptics.Selection()
	case feelMedium:
		mygo.Haptics.Medium()
	case feelSuccess:
		mygo.Haptics.Success()
	default:
		mygo.Haptics.Light()
	}
}

// tick plays kind under the finger on a phone or a tablet while haptic
// feedback is enabled in Settings.
func (s *shell) tick(kind string) {
	if onPhone && s.set.Haptics {
		feel(kind)
	}
}
