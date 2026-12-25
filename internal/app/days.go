package app

import (
	"strings"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/ics"
)

const iso = "2006-01-02"

func zone(name string) *time.Location {
	if name != "" && name != "Local" {
		if l, err := time.LoadLocation(name); err == nil {
			return l
		}
	}
	return time.UTC
}

func goodZone(name string) bool {
	if name == "" || name == "Local" || len(name) > 60 {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// dayOf gives the journal day of a moment. A day ends at the hour turn of the next
// morning, so that a note at one in the night belongs to the evening before.
func dayOf(t time.Time, loc *time.Location, turn int) string {
	w := t.In(loc)
	d := time.Date(w.Year(), w.Month(), w.Day(), 12, 0, 0, 0, time.UTC)
	if w.Hour() < turn {
		d = d.AddDate(0, 0, -1)
	}
	return d.Format(iso)
}

// moment turns a journal day and a clock time into a moment. Early hours before turn are
// the night that follows. A clock time that is skipped in spring moves forward.
func moment(day, clock string, loc *time.Location, turn int) (time.Time, bool) {
	d, ok := parseDay(day)
	c, err := time.Parse("15:04", clock)
	if !ok || err != nil {
		return time.Time{}, false
	}
	if c.Hour() < turn {
		d = d.AddDate(0, 0, 1)
	}
	return ics.At(time.Date(d.Year(), d.Month(), d.Day(), c.Hour(), c.Minute(), 0, 0, time.UTC), loc), true
}

func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(iso, s)
	return t, err == nil && t.Year() >= 1900 && t.Year() <= 2200
}

func shift(day string, n int) string {
	t, _ := parseDay(day)
	return t.AddDate(0, 0, n).Format(iso)
}

func between(from, to string) int {
	a, _ := parseDay(from)
	b, _ := parseDay(to)
	return int(b.Sub(a).Hours() / 24)
}

func long(day string) string  { return say(day, "Monday, 2 January 2006") }
func short(day string) string { return say(day, "2 January 2006") }

func say(day, layout string) string {
	t, ok := parseDay(day)
	if !ok {
		return ""
	}
	return t.Format(layout)
}

// near names a day the way people do.
func near(day, today string) string {
	switch n := between(day, today); {
	case n == 0:
		return "today"
	case n == 1:
		return "yesterday"
	case n == -1:
		return "tomorrow"
	case n > 1 && n < 7:
		return say(day, "Monday")
	case n < 0 && n > -7:
		return "on " + say(day, "Monday")
	}
	if day[:4] == today[:4] {
		return say(day, "2 January")
	}
	return short(day)
}

// monday is the first day of the week that holds day.
func monday(day string) string {
	t, _ := parseDay(day)
	return shift(day, -((int(t.Weekday()) + 6) % 7))
}

func monthEnd(day string) string {
	t, _ := parseDay(day)
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format(iso)
}

// city turns Asia/Dhaka into Dhaka.
func city(z string) string {
	return strings.ReplaceAll(z[strings.LastIndex(z, "/")+1:], "_", " ")
}
