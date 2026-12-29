package i18n

import (
	"fmt"
	"strings"
	"time"
)

// Numbers, money and dates for a person's eyes, in the way of the interface's
// language. English is written exactly as fmt and time write it. What a
// program, a model or a setting reads never goes through here.

// locale is how a language writes them.
type locale struct {
	comma    string // between the whole and the rest
	money    string // around an amount in dollars
	days     [7]string
	months   [12]string
	day      string // time layouts: a date, with the time, and the date of the near future
	dayClock string
	near     string
}

var locales = map[string]*locale{"de": {
	comma: ",", money: "%s $",
	days:   [7]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"},
	months: [12]string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"},
	day:    "02.01.2006", dayClock: "02.01.2006 15:04", near: "2.1. 15:04",
}}

func here() *locale {
	if c := current.Load(); c != nil {
		return locales[c.Code]
	}
	return nil
}

// Number is v with so many digits after the point.
func Number(v float64, digits int) string {
	s := fmt.Sprintf("%.*f", digits, v)
	if l := here(); l != nil {
		s = strings.Replace(s, ".", l.comma, 1)
	}
	return s
}

// Dollars is an amount with so many digits after the point: "$1.50".
func Dollars(v float64, digits int) string {
	if l := here(); l != nil {
		return fmt.Sprintf(l.money, Number(v, digits))
	}
	return "$" + Number(v, digits)
}

// Day is a date without its time: "2006-01-02".
func Day(t time.Time) string {
	if l := here(); l != nil {
		return t.Format(l.day)
	}
	return t.Format(time.DateOnly)
}

// DayClock is a date and its time: "2006-01-02 15:04".
func DayClock(t time.Time) string {
	if l := here(); l != nil {
		return t.Format(l.dayClock)
	}
	return t.Format("2006-01-02 15:04")
}

// Near is a day not far away and its time: "Mon Jan 2 15:04".
func Near(t time.Time) string {
	if l := here(); l != nil {
		return l.days[t.Weekday()] + " " + t.Format(l.near)
	}
	return t.Format("Mon Jan 2 15:04")
}

// Weekday is the short name of a day: "Mon".
func Weekday(d time.Weekday) string {
	if l := here(); l != nil {
		return l.days[d]
	}
	return d.String()[:3]
}

// Month is the short name of a month: "Jan".
func Month(m time.Month) string {
	if l := here(); l != nil {
		return l.months[m-1]
	}
	return m.String()[:3]
}

// Slot is a day of the week, a date and a time: "Mon 2006-01-02 15:04".
func Slot(t time.Time) string { return Weekday(t.Weekday()) + " " + DayClock(t) }
