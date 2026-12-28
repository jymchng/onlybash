package core

import (
	"fmt"
	"strings"
	"time"
)

// Cron is the schedule as a cron expression in this machine's time, or ""
// for an interval that none can say, such as 90 seconds or 7 minutes.
func (s *Schedule) Cron() string {
	switch {
	case s.At != nil:
		at := s.At.Local()
		return fmt.Sprintf("%d %d %d %d *", at.Minute(), at.Hour(), at.Day(), int(at.Month()))
	case s.EverySeconds > 0:
		every := time.Duration(s.EverySeconds) * time.Second
		minutes, hours := int(every/time.Minute), int(every/time.Hour)
		switch {
		case every == time.Minute:
			return "* * * * *"
		case every%time.Minute == 0 && minutes < 60 && 60%minutes == 0:
			return fmt.Sprintf("*/%d * * * *", minutes)
		case every == time.Hour:
			return "0 * * * *"
		case every%time.Hour == 0 && hours < 24 && 24%hours == 0:
			return fmt.Sprintf("0 */%d * * *", hours)
		}
		return ""
	}
	clock, on := s.Daily, "*"
	if s.Weekly != "" {
		days, at, err := parseWeekly(s.Weekly)
		if err != nil {
			return ""
		}
		var list []string
		for d, yes := range days {
			if yes {
				list = append(list, fmt.Sprint(d))
			}
		}
		clock, on = at, strings.Join(list, ",")
	}
	hour, minute, err := parseTimeOfDay(clock)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d %d * * %s", minute, hour, on)
}
