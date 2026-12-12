package recommend

import (
	"testing"
	"time"
)

func TestReplayCoverage(t *testing.T) {
	for _, test := range []struct {
		name    string
		spans   [][2]int
		covered int
	}{
		{"pause and resume", [][2]int{{0, 40}, {40, 40}, {40, 100}}, 100},
		{"seek to end", [][2]int{{0, 3}, {99, 100}}, 4},
		{"repeat a section", [][2]int{{0, 40}, {10, 30}, {10, 50}}, 50},
		{"bridge a gap", [][2]int{{60, 100}, {0, 20}, {15, 70}}, 100},
		{"invalid and past end", [][2]int{{-1, 40}, {60, 30}, {90, 110}, {120, 130}}, 10},
	} {
		t.Run(test.name, func(t *testing.T) {
			play := Start(1, "track", Roam, true)
			for _, span := range test.spans {
				play.Heard(time.Duration(span[0])*time.Second, time.Duration(span[1])*time.Second)
			}
			event, ok := play.Finish(NaturalEnd, 100*time.Second)
			ratio, known := event.Coverage()
			if !ok || !known || ratio != float64(test.covered)/100 || event.SkippedByUser() {
				t.Fatalf("event = %+v, coverage = %v, want %d%%", event, ratio, test.covered)
			}
		})
	}
}

func TestEndReasons(t *testing.T) {
	for _, reason := range []EndReason{UserSkip, RemoteSkip, NaturalEnd, PlaybackError, Interrupted} {
		play := Start(42, "song", Search, true)
		play.Heard(0, 5*time.Second)
		event, ok := play.Finish(reason, 0)
		if !ok || event.PlayID != 42 || event.TrackID != "song" || event.Origin != Search || event.Reason != reason || event.Covered != 5*time.Second {
			t.Fatalf("reason %d: %+v", reason, event)
		}
		if event.SkippedByUser() != (reason == UserSkip) {
			t.Fatalf("wrong skip attribution: %+v", event)
		}
		if _, known := event.Coverage(); known {
			t.Fatal("unknown duration produced a completion ratio")
		}
		play.Heard(0, time.Minute)
		if _, ok := play.Finish(UserSkip, time.Minute); ok {
			t.Fatal("duplicate event")
		}
	}
}

func TestNoLearning(t *testing.T) {
	for _, play := range []*Play{Start(1, "private", Queue, false), Start(2, "guest", OtherListener, true), Start(3, "private halfway", Selection, true)} {
		play.Heard(0, time.Second)
		if play.id == 3 {
			play.Discard()
		}
		play.Heard(time.Second, time.Minute)
		if _, ok := play.Finish(UserSkip, time.Minute); ok {
			t.Fatal("excluded playback emitted an event")
		}
	}
	if _, ok := Start(4, "never started", Roam, true).Finish(UserSkip, time.Minute); ok {
		t.Fatal("skipping before audio started produced feedback")
	}
}
