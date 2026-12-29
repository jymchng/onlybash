package server

import "golang.org/x/sys/windows"

// zoneNow asks Windows. TZ means nothing here, to Go neither; Git Bash sets it.
func zoneNow() []byte {
	var i windows.Timezoneinformation
	if _, err := windows.GetTimeZoneInformation(&i); err != nil {
		return nil
	}
	day := func(d windows.Systemtime) changeDay {
		if d.Year != 0 { // a day of one year only: no rule
			return changeDay{}
		}
		c := changeDay{int(d.Month), int(d.Day), int(d.DayOfWeek), int(d.Hour), int(d.Minute), int(d.Second)}
		if d.Milliseconds > 0 { // 23:59:59.999 is midnight
			c.second++
		}
		return c
	}
	return zoneData(int(i.Bias+i.StandardBias), int(i.Bias+i.DaylightBias), day(i.StandardDate), day(i.DaylightDate))
}
