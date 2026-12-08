package main

import (
	"slices"
	"testing"
	"time"

	"github.com/fzn0x/mixmusic/internal/cast"
	"github.com/fzn0x/mixmusic/locales"
)

// TestPhoneSettingsTabs shows no On the desktop section on a phone (#893):
// its tab is gone, and a link to it shows the first section. A computer
// shows it.
func TestPhoneSettingsTabs(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, phone := range []bool{false, true} {
		onPhone = phone
		s := newTestShell(t)
		tt := tester(t, s)
		show(s, tt, "/settings")
		if got := slices.Contains(tt.Texts(), settingsTabName("desktop")); got == phone {
			t.Errorf("on a phone %v, the settings show On the desktop's tab %v", phone, got)
		}
		show(s, tt, "/settings/desktop")
		if got := tt.HasText(locales.DesktopSettingsMediaKeysTitle()); got == phone {
			t.Errorf("on a phone %v, a link to On the desktop shows the tray %v", phone, got)
		}
	}
}

// TestPhoneSettingsList lists every section a phone shows once, in
// phoneSettingsGroups, each with an icon, and opens one from its row.
func TestPhoneSettingsList(t *testing.T) {
	asDevice(t, "android", 390, 844)
	var listed []string
	for _, g := range phoneSettingsGroups {
		listed = append(listed, g...)
	}
	for _, tab := range shownSettingsTabs() {
		if n := len(slices.DeleteFunc(slices.Clone(listed), func(t string) bool { return t != tab })); n != 1 || settingsIcons[tab] == "" {
			t.Errorf("a phone lists %q %d times, with the icon %q", tab, n, settingsIcons[tab])
		}
	}
	s := newTestShell(t)
	tt := testerOf(t, s, 390, 844)
	show(s, tt, "/settings")
	tapOn(t, s, tt, s.lk.words(s.lk.sentence(settingsTabName("playback"))))
	if s.router.Path() != settingsPath("playback", "") || !s.router.CanGoBack() {
		t.Errorf("Playback's row went to %q, back %v", s.router.Path(), s.router.CanGoBack())
	}
	// The system's bar names the section, not the settings.
	if got, want := s.router.Title(), s.lk.sentence(settingsTabName("playback")); got != want {
		t.Errorf("Playback's page is named %q, want %q", got, want)
	}
}

// TestPhoneSettingsFind finds none of On the desktop's rows, nor the global
// shortcuts, in a phone's search of the settings: what nothing holds there.
// A computer finds each.
func TestPhoneSettingsFind(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, q := range []string{"tray", "discord", "backup", "assistants", "listen with friends", "from any app", "settings.json"} {
		for _, phone := range []bool{false, true} {
			onPhone = phone
			s := newTestShell(t)
			none := slices.Contains(paneTexts(t, s, settingsPath("", q)), locales.SettingsNoMatch(q))
			if none != phone {
				t.Errorf("on a phone %v, a search of the settings for %q finds nothing %v", phone, q, none)
			}
		}
	}
}

// TestPhoneSettingsReset resets the settings from General on a phone too,
// where settings.json, which no editor opens there, shows no row.
func TestPhoneSettingsReset(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, phone := range []bool{false, true} {
		onPhone = phone
		s := newTestShell(t)
		tt := tester(t, s)
		show(s, tt, settingsPath("", "settings.json"))
		if _, got := tt.Find(locales.DesktopSettingsOpen()); got == phone {
			t.Errorf("on a phone %v, settings.json opens %v", phone, got)
		}
		show(s, tt, settingsPath("", "defaults"))
		if !tt.HasText(locales.DesktopSettingsReset()) {
			t.Errorf("on a phone %v, the settings find no reset", phone)
		}
		if !phone {
			continue
		}
		s.set.Theme = "daylight"
		s.save()
		click(t, s, tt, locales.DesktopSettingsResetButton())
		click(t, s, tt, locales.DesktopSettingsResetButton())
		s.drain()
		if got := s.svc.Preferences.Get().Theme; got == "daylight" {
			t.Errorf("the reset left the theme %q", got)
		}
	}
}

// TestPhoneCommands leaves out of a phone's command palette, and of its
// shortcuts, what belongs to computers: the mini player, keeping the
// window on top, settings.json and the backups. A computer has them.
func TestPhoneCommands(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, phone := range []bool{false, true} {
		onPhone = phone
		s := newTestShell(t)
		for _, cmd := range s.commands() {
			if computerCommands[cmd.id] && phone {
				t.Errorf("a phone's palette has %s", cmd.id)
			}
		}
		ids := map[string]bool{}
		for _, cmd := range s.commands() {
			ids[cmd.id] = true
		}
		if !phone && (!ids["view.mini"] || !ids["view.keepOnTop"] || !ids["settings.openFile"] || !ids["backup.export"]) {
			t.Errorf("a computer's palette lacks what phones leave out: %v", ids)
		}
		tt := tester(t, s)
		show(s, tt, "/settings/shortcuts")
		if got := tt.HasText(s.lk.words(locales.GlobalKeysGroup())); got == phone {
			t.Errorf("on a phone %v, Shortcuts lists the global ones %v", phone, got)
		}
		if got := tt.HasText(locales.CmdViewMini()); got == phone {
			t.Errorf("on a phone %v, Shortcuts lists the mini player %v", phone, got)
		}
	}
}

// TestPhoneOpensNoFolders offers on a phone, which shows no app's folders,
// none of MixMusic's: the downloads', the offline cache's, the themes',
// the plugins' and the logs'. A computer offers each.
func TestPhoneOpensNoFolders(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, phone := range []bool{false, true} {
		onPhone = phone
		s := newTestShell(t)
		tt := testerOf(t, s, 1280, 9000)
		for path, labels := range map[string][]string{
			"/settings/storage":    {locales.DownloadSettingsOpenLabel()},
			"/settings/appearance": {locales.AppearanceOpenThemesFolder()},
			"/settings/plugins":    {locales.PluginSettingsOpenFolder()},
			"/settings/about":      {locales.AboutOpenLogs()},
		} {
			show(s, tt, path)
			for _, label := range labels {
				if _, got := tt.Find(label); got == phone {
					t.Errorf("on a phone %v, %s shows %q %v", phone, path, label, got)
				}
			}
		}
	}
}

// TestPhoneSharesFiles names Share what shows a file on a computer: a
// phone's system shares it, having no file manager.
func TestPhoneSharesFiles(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, phone := range []bool{false, true} {
		onPhone = phone
		if got := showInFolderLabel() == locales.ShareMenu(); got != phone {
			t.Errorf("on a phone %v, showing a file is Share %v", phone, got)
		}
	}
}

// TestPhoneNoRooms shows a phone no cast button, whose menu holds the rooms
// of Listen with friends, and tells on the rooms' page, which a link to a
// room opens, that they aren't on phones yet.
func TestPhoneNoRooms(t *testing.T) {
	defer func(was bool) { onPhone = was }(onPhone)
	for _, phone := range []bool{false, true} {
		onPhone = phone
		s := newTestShell(t)
		tt := tester(t, s)
		for _, path := range []string{roomsPath, roomPath("someone")} {
			show(s, tt, path)
			if got := tt.HasText(locales.RoomPageNotOnPhones()); got != phone {
				t.Errorf("on a phone %v, %s says rooms aren't on phones %v", phone, path, got)
			}
		}
	}
	// With a cast device on the network, which a computer casts to.
	for _, phone := range []bool{false, true} {
		onPhone = phone
		s := newCastShell(t, cast.Device{ID: "tv", Name: "Living Room TV", Model: "Chromecast", Host: "192.0.2.1", Port: 8009})
		s.svc.Player.FindCastDevices()
		for deadline := time.Now().Add(5 * time.Second); len(s.svc.Player.CastDevices()) == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the device wasn't found")
			}
		}
		tt := tester(t, s)
		if _, got := tt.Find("Cast to a device"); got == phone {
			t.Errorf("on a phone %v, the cast button shows %v", phone, got)
		}
	}
}
