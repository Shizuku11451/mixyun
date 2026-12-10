package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fzn0x/mixmusic/locales"
)

const phoneThemesPath = "/settings/appearance/themes"

const (
	timeWheelItemH float32 = 36
	timeWheelRows          = 5
)

var timeWheelSnap = ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}

type timeWheelAxis struct {
	scroll ui.ScrollState
	target int
}

type timeWheelState struct {
	hour, minute timeWheelAxis
	synced       string
}

func parseClock(v string) (hour, minute int) {
	if t, err := time.Parse("15:04", v); err == nil {
		return t.Hour(), t.Minute()
	}
	return 0, 0
}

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
				s.phoneMenuButton(c, "appearance-mode", chosen, mode, func(m *ui.Menu) {
					for _, option := range []string{system, scheduled, manual} {
						if m.Item(option).Checked(chosen == option).Chosen() && chosen != option {
							s.tick(feelSelection)
							s.set.FollowSystem, s.set.ScheduleDarkMode = option == system, option == scheduled
							if option == scheduled {
								s.phone.darkWheelOpen = "dark-mode-start"
							} else {
								s.phone.darkWheelOpen = ""
							}
							s.save()
							s.restyle()
						}
					}
				}).MarginY(12)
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
		k := &s.lk
		h, m := parseClock(*value)
		formatted := fmt.Sprintf("%02d:%02d", h, m)
		open := s.phone.darkWheelOpen == key
		ui.Column(c.Key(key + "-row")).Children(func() {
			row := s.buttonBase(c.Key(key)).Height(52).FillWidth().Justify(ui.SpaceBetween).AlignItems(ui.Center).
				Label(label + " " + formatted).Expanded(open).Cursor(ui.CursorPointer)
			if row.Clicked() {
				if open {
					s.phone.darkWheelOpen = ""
				} else {
					s.phone.darkWheelOpen = key
				}
				open = !open
			}
			row.Children(func() {
				ui.Text(c, label).FontSize(k.bodySize()).Grow(1).MinWidth(0).SingleLine()
				pillBg, pillInk := k.surface2, k.text
				if open {
					pillBg, pillInk = k.selected, k.selectedText
				}
				ui.Row(c).Height(34).PaddingX(14).Radius(k.round(34)).Background(pillBg).Center().Shrink(0).Children(func() {
					ui.Text(c, formatted).FontSize(k.bodySize()).FontWeight(600).FontFeatures("tnum").TextColor(pillInk).SingleLine()
				})
			})
			if open {
				s.darkModeTimeWheel(c, key, h, m, formatted, value)
			}
		})
	})
}

func (s *shell) darkModeTimeWheel(c *ui.Context, key string, h, m int, formatted string, value *string) {
	k := &s.lk
	if s.phone.darkWheels == nil {
		s.phone.darkWheels = map[string]*timeWheelState{}
	}
	st := s.phone.darkWheels[key]
	if st == nil {
		st = &timeWheelState{
			hour:   timeWheelAxis{target: -1},
			minute: timeWheelAxis{target: -1},
		}
		s.phone.darkWheels[key] = st
	}
	if st.synced != formatted {
		st.hour.scroll.Y = float32(h) * timeWheelItemH
		st.minute.scroll.Y = float32(m) * timeWheelItemH
		st.hour.target, st.minute.target = -1, -1
		st.synced = formatted
	}
	wheelH := timeWheelRows * timeWheelItemH
	var nextH, nextM int
	ui.Box(c.Key(key+"-wheel")).Height(wheelH).FillWidth().Margin(4, 0, 12).Clip().Children(func() {
		ui.Box(c).Absolute().Left(0).Right(0).Top(2 * timeWheelItemH).Height(timeWheelItemH).
			Radius(k.radiusSm + 4).Background(k.text.Alpha(0.08)).PassThrough()
		ui.Row(c).Absolute().Top(0).Right(0).Bottom(0).Left(0).Justify(ui.Center).AlignItems(ui.Center).Gap(8).Children(func() {
			nextH = s.timeWheelColumn(c, key+"-hour", 24, h, &st.hour)
			ui.Text(c, ":").FontSize(k.subtitleSize()).FontWeight(600).TextColor(k.text).Padding(0, 2).SingleLine()
			nextM = s.timeWheelColumn(c, key+"-minute", 60, m, &st.minute)
		})
	})
	if next := fmt.Sprintf("%02d:%02d", nextH, nextM); next != formatted {
		s.tick(feelSelection)
		*value = next
		st.synced = next
		s.save()
		s.restyle()
	}
}

func (s *shell) timeWheelColumn(c *ui.Context, key string, total, current int, axis *timeWheelAxis) int {
	k := &s.lk
	wheelH := timeWheelRows * timeWheelItemH
	clicked := -1
	sc := ui.Scroll(c.Key(key)).Height(wheelH).Width(84).Scrollbars(false).ScrollSnap(ui.SnapMandatory).TrackScroll(&axis.scroll)
	sc.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputScroll || (ev.Kind == ui.InputPointerMove && ev.Button >= 0) {
			axis.target = -1
		}
		return s.scrollsInside(ev)
	})
	pos := axis.scroll.Y / timeWheelItemH
	sc.Children(func() {
		ui.Box(c).Height(2 * timeWheelItemH).Shrink(0)
		for i := range total {
			text := fmt.Sprintf("%02d", i)
			absDist := float32(math.Abs(float64(float32(i) - pos)))
			size, weight, ink := k.bodySize(), 400, k.muted
			opacity := max(float32(0.22), 1-0.38*absDist)
			switch {
			case absDist < 0.5:
				size, weight, ink, opacity = k.subtitleSize(), 600, k.text, 1
			case absDist < 1.5:
				size, weight = k.size(1.125), 500
			}
			item := s.buttonBase(c.Key(key + "-" + text)).Height(timeWheelItemH).FillWidth().Shrink(0).
				SnapAlignY(ui.Center).Center().Label(text).Cursor(ui.CursorPointer)
			if item.Clicked() {
				clicked = i
				axis.target = i
				axis.scroll.ScrollTo(0, float32(i)*timeWheelItemH, timeWheelSnap)
			}
			item.Children(func() {
				ui.Text(c, text).FontSize(size).FontWeight(weight).FontFeatures("tnum").TextColor(ink).Opacity(opacity).SingleLine()
			})
		}
		ui.Box(c).Height(2 * timeWheelItemH).Shrink(0)
	})
	if clicked >= 0 {
		return clicked
	}
	snapped := min(max(int(math.Round(float64(axis.scroll.Y/timeWheelItemH))), 0), total-1)
	if axis.target >= 0 {
		if !axis.scroll.Scrolling() || snapped == axis.target {
			axis.target = -1
		} else {
			return current
		}
	}
	return snapped
}

func (s *shell) themesPage(c *ui.Context) {
	k := &s.lk
	s.pageScroll(c, func() {
		s.pageHeader(c, locales.AppearanceThemes(), nil, nil)
		if s.set.FollowSystem || s.set.ScheduleDarkMode {
			s.group(c, locales.AppearanceDisplayMode(), func() {
				s.automaticThemeSettings(c)
			})
		} else if !s.wornColors().Empty() {
			s.hint(c, locales.AppearanceColourFileSetsColours())
		}
		ui.Row(c).Margin(0, 0, 8).PaddingX(12).Gap(16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, k.words(locales.AppearanceThemeTitle())).FontSize(k.smallSize()).FontWeight(600).TextColor(k.muted).Grow(1).MinWidth(0)
			ui.Row(c).Gap(16).Shrink(0).Children(func() { s.themeLinks(c) })
		})
		s.themeCards(c)
		s.themeOptionSettings(c)
	})
}
