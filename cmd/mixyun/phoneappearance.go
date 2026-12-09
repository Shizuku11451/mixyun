package main

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/internal/settings"
	"github.com/fzn0x/mixmusic/locales"
)

const phoneThemesPath = "/settings/appearance/themes"

// Check at each local minute boundary, and whenever the window redraws,
// including the first frame after it returns from the background.
func (s *shell) followDarkModeSchedule(c *ui.Context) {
	if !s.set.ScheduleDarkMode {
		return
	}
	now := c.Now().Local()
	if s.set.ScheduledDark(now) != s.lk.systemDark {
		s.restyleAt(now)
	}
	c.After(time.Minute - time.Duration(now.Second())*time.Second - time.Duration(now.Nanosecond()))
}

func (s *shell) phoneAppearance(c *ui.Context) {
	mode := locales.AppearanceDisplayMode()
	s.group(c, locales.AppearanceThemeTitle(), func() {
		manual := locales.AppearanceManualMode()
		system := locales.AppearanceFollowSystem()
		scheduled := locales.AppearanceScheduledDarkMode()
		if s.findable(mode, "", system, scheduled, manual) {
			s.show(c, func() {
				chosen := manual
				switch {
				case s.set.ScheduleDarkMode:
					chosen = scheduled
				case s.set.FollowSystem:
					chosen = system
				}
				s.phoneMenuButton(c, "appearance-mode", chosen, mode).MarginY(12).Menu(func(m *ui.Menu) {
					for _, option := range []string{system, scheduled, manual} {
						if m.Item(option).Checked(chosen == option).Chosen() && chosen != option {
							s.set.FollowSystem, s.set.ScheduleDarkMode = option == system, option == scheduled
							s.save()
							s.restyle()
						}
					}
				})
			})
		}
		if s.set.ScheduleDarkMode {
			s.darkModeTime(c, "dark-mode-start", locales.AppearanceDarkModeStart(), &s.set.DarkModeStart)
			s.darkModeTime(c, "dark-mode-end", locales.AppearanceDarkModeEnd(), &s.set.DarkModeEnd)
		}
		title := locales.AppearanceThemes()
		keywords := []string{locales.AppearanceInLightMode(), locales.AppearanceInDarkMode()}
		if s.find.on() {
			for _, t := range s.inv.Themes {
				keywords = append(keywords, t.Name, themeBy(t), t.Scheme)
			}
		}
		if s.findable(title, "", keywords...) {
			s.show(c, func() { s.listRow(c, "appearance-themes", title, icon("palette"), phoneThemesPath) })
		}
	})
}

func (s *shell) darkModeTime(c *ui.Context, key, label string, value *string) {
	s.found(c, label, "", func() {
		ui.Column(c).PaddingY(12).Gap(6).Children(func() {
			ui.Text(c, label).FontSize(s.lk.bodySize())
			in, draft := s.settingInput(c, key, *value, func(v string) {
				if settings.ValidDarkModeTime(v) {
					*value = v
					s.save()
					s.restyle()
				}
			})
			keyboard(in, fieldCode).ReturnKey(ui.ReturnDone).Width(120).MinHeight(44).
				Placeholder("HH:MM").Label(label)
			if !settings.ValidDarkModeTime(draft.text) {
				ui.Text(c, locales.AppearanceDarkModeTimeFormat()).FontSize(s.lk.smallSize()).TextColor(s.lk.danger)
			}
		})
	})
}

func (s *shell) themesPage(c *ui.Context) {
	s.pageScroll(c, func() {
		s.pageHeader(c, locales.AppearanceThemes(), nil, nil)
		s.groupWith(c, locales.AppearanceThemeTitle(), func() { s.themeLinks(c) }, func() {
			s.automaticThemeSettings(c)
			s.themeCards(c)
		})
		s.themeOptionSettings(c)
	})
}
