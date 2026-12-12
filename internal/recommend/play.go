package recommend

import (
	"slices"
	"time"
)

type Origin uint8

const (
	UnknownOrigin Origin = iota
	Search
	Selection
	Queue
	Roam
	OtherListener
)

type EndReason uint8

const (
	Interrupted EndReason = iota
	NaturalEnd
	UserSkip
	PlaybackError
	RemoteSkip
)

type Event struct {
	PlayID   uint64
	TrackID  string
	Origin   Origin
	Reason   EndReason
	Duration time.Duration
	Covered  time.Duration
}

func (event Event) SkippedByUser() bool {
	return event.Reason == UserSkip && event.Covered > 0 && event.Origin != OtherListener
}

func (event Event) Coverage() (float64, bool) {
	if event.Duration <= 0 {
		return 0, false
	}
	return float64(event.Covered) / float64(event.Duration), true
}

type interval struct {
	start, end time.Duration
}

type Play struct {
	id      uint64
	trackID string
	origin  Origin
	heard   []interval
}

func Start(playID uint64, trackID string, origin Origin, learning bool) *Play {
	if !learning || playID == 0 || trackID == "" || origin == OtherListener {
		return &Play{}
	}
	return &Play{id: playID, trackID: trackID, origin: origin}
}

func (play *Play) Heard(start, end time.Duration) {
	if play.id == 0 || start < 0 || end <= start {
		return
	}
	first := 0
	for first < len(play.heard) && play.heard[first].end < start {
		first++
	}
	last := first
	for last < len(play.heard) && play.heard[last].start <= end {
		start = min(start, play.heard[last].start)
		end = max(end, play.heard[last].end)
		last++
	}
	play.heard = slices.Replace(play.heard, first, last, interval{start, end})
}

func (play *Play) Discard() {
	*play = Play{}
}

func (play *Play) Finish(reason EndReason, duration time.Duration) (Event, bool) {
	if play.id == 0 {
		return Event{}, false
	}
	event := Event{
		PlayID: play.id, TrackID: play.trackID, Origin: play.origin,
		Reason: reason, Duration: max(duration, 0),
	}
	for _, span := range play.heard {
		end := span.end
		if duration > 0 {
			end = min(end, duration)
		}
		if end > span.start {
			event.Covered += end - span.start
		}
	}
	play.Discard()
	if event.Covered == 0 {
		return Event{}, false
	}
	return event, true
}
