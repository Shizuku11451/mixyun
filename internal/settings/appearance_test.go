package settings

import (
	"testing"
	"time"
)

func TestAndroidAppearanceDefault(t *testing.T) {
	a := defaultAppearance("android")
	if !a.FollowSystem || a.ScheduleDarkMode || a.ActiveTheme(false) != "daylight" || a.ActiveTheme(true) != "mix" {
		t.Fatalf("Android defaults: %+v", a)
	}
}

func TestDailyDarkModeSchedule(t *testing.T) {
	for _, tc := range []struct {
		start, end, clock string
		want              bool
	}{
		{"22:00", "07:00", "21:59", false},
		{"22:00", "07:00", "22:00", true},
		{"22:00", "07:00", "00:00", true},
		{"22:00", "07:00", "06:59", true},
		{"22:00", "07:00", "07:00", false},
		{"14:00", "20:00", "14:00", true},
		{"14:00", "20:00", "20:00", false},
		{"07:00", "07:00", "07:00", false},
	} {
		a := Appearance{DarkModeStart: tc.start, DarkModeEnd: tc.end}
		at, err := time.ParseInLocation("15:04", tc.clock, time.FixedZone("local", 8*60*60))
		if err != nil {
			t.Fatal(err)
		}
		if got := a.ScheduledDark(at); got != tc.want {
			t.Errorf("%s–%s at %s: dark = %v, want %v", tc.start, tc.end, tc.clock, got, tc.want)
		}
	}
}

func TestDarkModeScheduleSettingsMigration(t *testing.T) {
	st, err := Decode([]byte(`{"followSystem":false,"theme":"sakura","darkModeStart":"25:00","darkModeEnd":"00:00"}`))
	if err != nil {
		t.Fatal(err)
	}
	if st.FollowSystem || st.ScheduleDarkMode || st.ActiveTheme(true) != "sakura" || st.DarkModeStart != "22:00" || st.DarkModeEnd != "00:00" {
		t.Fatalf("legacy manual theme or schedule defaults changed: %+v", st.Appearance)
	}
}
