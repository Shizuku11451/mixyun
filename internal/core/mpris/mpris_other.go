//go:build !linux

// Package mpris is a no-op outside Linux (MPRIS2 is Linux D-Bus only).
package mpris

import "time"

type State struct {
	Playing  bool
	HasTrack bool
	TrackID  string
	Title    string
	Artists  []string
	Album    string
	Position time.Duration
	Duration time.Duration
	Volume   float64
	Muted    bool
	Shuffle  bool
	Repeat   string
}

type Handlers struct {
	Play        func()
	Pause       func()
	PlayPause   func()
	Stop        func()
	Next        func()
	Previous    func()
	Seek        func(offset time.Duration)
	SetPosition func(pos time.Duration)
	SetVolume   func(vol float64)
	SetShuffle  func(on bool)
	SetRepeat   func(mode string)
	Quit        func()
	State       func() State
}

type Server struct{}

func Start(Handlers) (*Server, error) { return nil, nil }
func (*Server) Update(State)          {}
func (*Server) Close() error          { return nil }
