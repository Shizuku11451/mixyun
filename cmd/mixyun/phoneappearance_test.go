package main

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/internal/settings"
	"github.com/fzn0x/mixmusic/locales"
)

func TestPhoneAppearance(t *testing.T) {
	asDevice(t, "android", 360, 800)
	s := newTestShell(t)
	if _, err := s.svc.Preferences.Update(func(st *settings.Settings) { st.FollowSystem = true }); err != nil {
		t.Fatal(err)
	}
	s.refresh()
	tt := testerOf(t, s, 360, 800)
	show(s, tt, settingsPath("appearance", ""))
	if tt.HasText(s.lk.words(locales.AppearanceLayoutTitle())) || tt.HasText("Daylight") || !tt.HasText(s.lk.sentence(locales.AppearanceFollowSystem())) {
		t.Fatalf("unexpected Appearance items: %q", tt.Texts())
	}
	choose := func(mode string) {
		t.Helper()
		tapOn(t, s, tt, s.lk.sentence(locales.AppearanceDisplayMode()))
		if err := tt.ChooseMenuItem(mode); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	choose(locales.AppearanceScheduledDarkMode())
	if st := s.svc.Preferences.Get(); !st.ScheduleDarkMode || st.FollowSystem {
		t.Fatalf("choosing schedule saved follow=%v, scheduled=%v", st.FollowSystem, st.ScheduleDarkMode)
	}
	label := locales.AppearanceDarkModeStart()
	// The field is below its label inside the row.
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no start time in %q", tt.Texts())
	}
	tap(s, tt, r.X+40, r.Y+r.H+24)
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("the tap did not focus the time input")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("21:30")
	tt.Key(0, ui.KeyEnter)
	if got := s.svc.Preferences.Get().DarkModeStart; got != "21:30" {
		t.Fatalf("start time saved as %q, draft %q", got, s.drafts["dark-mode-start"].text)
	}
	if dir := os.Getenv("MIXMUSIC_RENDER"); dir != "" {
		renderTo(t, s, tt, dir, "phone-appearance-scheduled")
	}
	tapOn(t, s, tt, s.lk.words(locales.AppearanceThemes()))
	if path := s.router.Path(); path != phoneThemesPath || !tt.HasText(locales.AppearanceInLightMode()) || !tt.HasText(locales.AppearanceInDarkMode()) || !tt.HasText("Daylight") {
		t.Fatalf("Themes opened %q with %q", path, tt.Texts())
	}
	if dir := os.Getenv("MIXMUSIC_RENDER"); dir != "" {
		renderTo(t, s, tt, dir, "phone-appearance-themes")
	}
	tapOn(t, s, tt, locales.TopbarBack())
	choose(locales.AppearanceManualMode())
	if st := s.svc.Preferences.Get(); st.FollowSystem || st.ScheduleDarkMode || st.DarkModeStart != "21:30" {
		t.Fatalf("manual saved follow=%v, scheduled=%v, start=%s", st.FollowSystem, st.ScheduleDarkMode, st.DarkModeStart)
	}
	tapOn(t, s, tt, s.lk.words(locales.AppearanceThemes()))
	tapOn(t, s, tt, "Aurora")
	if got := s.svc.Preferences.Get().Theme; got != "aurora" {
		t.Fatalf("theme selection saved %q, want aurora", got)
	}
}

func TestPhoneScheduleSwitchesThemeAtMinuteBoundary(t *testing.T) {
	asDevice(t, "android", 360, 800)
	s := newTestShell(t)
	tt := testerOf(t, s, 360, 800)
	now := tt.Now().Local()
	start := now.Truncate(time.Minute).Add(time.Minute)
	s.set.FollowSystem, s.set.ScheduleDarkMode = false, true
	s.set.DarkModeStart, s.set.DarkModeEnd = start.Format("15:04"), start.Add(time.Minute).Format("15:04")
	s.set.DarkTheme, s.set.LightTheme = "midnight", "daylight"
	s.restyleAt(now)
	tt.Frame()
	check := func(want string) {
		t.Helper()
		if theme, ok := s.activeTheme(); !ok || theme.ID != want {
			t.Fatalf("at %v, active theme %q, want %q", tt.Now(), theme.ID, want)
		}
	}
	check("daylight")
	tt.Advance(start.Sub(now) + time.Second)
	check("midnight")
	tt.Advance(time.Minute)
	check("daylight")
}
