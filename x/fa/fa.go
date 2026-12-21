// Package fa has Persian helpers: Jalali dates, digits, number words and relative time (stdlib only)
package fa

import (
	"fmt"
	"strings"
	"time"
)

// Month names of the Jalali calendar
var Months = [12]string{"فروردین", "اردیبهشت", "خرداد", "تیر", "مرداد", "شهریور", "مهر", "آبان", "آذر", "دی", "بهمن", "اسفند"}

// Weekdays starts at Saturday
var Weekdays = [7]string{"شنبه", "یکشنبه", "دوشنبه", "سه‌شنبه", "چهارشنبه", "پنجشنبه", "جمعه"}

var persianDigits = strings.NewReplacer("0", "۰", "1", "۱", "2", "۲", "3", "۳", "4", "۴", "5", "۵", "6", "۶", "7", "۷", "8", "۸", "9", "۹")

// Digits converts ASCII digits to Persian digits
func Digits(s string) string { return persianDigits.Replace(s) }

// Itoa formats an integer with Persian digits
func Itoa(n int64) string { return Digits(fmt.Sprint(n)) }

// Money formats an integer with thousands separators and Persian digits
func Money(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	var out []rune
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, '٬')
		}
		out = append(out, ch)
	}
	r := Digits(string(out))
	if neg {
		return "-" + r
	}
	return r
}

// Date is a Jalali calendar date
type Date struct{ Year, Month, Day int }

// IsLeap reports whether a Jalali year has 366 days (33-year arithmetic cycle)
func IsLeap(y int) bool {
	switch ((y % 33) + 33) % 33 {
	case 1, 5, 9, 13, 17, 22, 26, 30:
		return true
	}
	return false
}

// DaysIn returns the length of a Jalali month
func DaysIn(y, m int) int {
	switch {
	case m <= 6:
		return 31
	case m <= 11:
		return 30
	case IsLeap(y):
		return 30
	}
	return 29
}

// From converts a Gregorian time to a Jalali date
func From(t time.Time) Date {
	gy, gm, gd := t.Date()
	gdm := [12]int{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}
	gy2 := gy
	if gm > 2 {
		gy2 = gy + 1
	}
	days := 355666 + 365*gy + (gy2+3)/4 - (gy2+99)/100 + (gy2+399)/400 + gd + gdm[gm-1]
	jy := -1595 + 33*(days/12053)
	days %= 12053
	jy += 4 * (days / 1461)
	days %= 1461
	if days > 365 {
		jy += (days - 1) / 365
		days = (days - 1) % 365
	}
	var jm, jd int
	if days < 186 {
		jm, jd = 1+days/31, 1+days%31
	} else {
		jm, jd = 7+(days-186)/30, 1+(days-186)%30
	}
	return Date{jy, jm, jd}
}

// Time converts a Jalali date to a Gregorian time at midnight in loc
func (d Date) Time(loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	// Farvardin 1 of 1400 is 2021-03-21; walk by days from there using the year lengths
	days := 0
	if d.Year >= 1400 {
		for y := 1400; y < d.Year; y++ {
			days += yearLen(y)
		}
	} else {
		for y := d.Year; y < 1400; y++ {
			days -= yearLen(y)
		}
	}
	for m := 1; m < d.Month; m++ {
		days += DaysIn(d.Year, m)
	}
	days += d.Day - 1
	return time.Date(2021, 3, 21+days, 0, 0, 0, 0, loc)
}

func yearLen(y int) int {
	if IsLeap(y) {
		return 366
	}
	return 365
}

// String renders 1405/09/16 with ASCII digits
func (d Date) String() string { return fmt.Sprintf("%04d/%02d/%02d", d.Year, d.Month, d.Day) }

// Persian renders «۱۶ آذر ۱۴۰۵»
func (d Date) Persian() string {
	return Itoa(int64(d.Day)) + " " + Months[d.Month-1] + " " + Itoa(int64(d.Year))
}

// Weekday returns the Persian weekday name of a Gregorian time (Saturday first)
func Weekday(t time.Time) string { return Weekdays[(int(t.Weekday())+1)%7] }

// Format renders a time as «شنبه ۱۶ آذر ۱۴۰۵» (with "15:04" appended when withClock is true)
func Format(t time.Time, withClock bool) string {
	s := Weekday(t) + " " + From(t).Persian()
	if withClock {
		s += " " + Digits(t.Format("15:04"))
	}
	return s
}

var ones = []string{"", "یک", "دو", "سه", "چهار", "پنج", "شش", "هفت", "هشت", "نه", "ده", "یازده", "دوازده", "سیزده", "چهارده", "پانزده", "شانزده", "هفده", "هجده", "نوزده"}
var tens = []string{"", "", "بیست", "سی", "چهل", "پنجاه", "شصت", "هفتاد", "هشتاد", "نود"}
var hundreds = []string{"", "صد", "دویست", "سیصد", "چهارصد", "پانصد", "ششصد", "هفتصد", "هشتصد", "نهصد"}
var scales = []string{"", "هزار", "میلیون", "میلیارد", "تریلیون"}

func below1000(n int) string {
	var parts []string
	if h := n / 100; h > 0 {
		parts = append(parts, hundreds[h])
	}
	n %= 100
	switch {
	case n >= 20:
		parts = append(parts, tens[n/10])
		if n%10 > 0 {
			parts = append(parts, ones[n%10])
		}
	case n > 0:
		parts = append(parts, ones[n])
	}
	return strings.Join(parts, " و ")
}

// Words spells an integer in Persian, for example 1405 becomes «هزار و چهارصد و پنج»
func Words(n int64) string {
	if n == 0 {
		return "صفر"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var groups []string
	for i := 0; n > 0; i++ {
		g := int(n % 1000)
		n /= 1000
		if g == 0 {
			continue
		}
		w := below1000(g)
		if i == 1 && g == 1 {
			w = ""
		}
		if i > 0 {
			if w != "" {
				w += " "
			}
			w += scales[i]
		}
		groups = append([]string{w}, groups...)
	}
	res := strings.Join(groups, " و ")
	if neg {
		res = "منفی " + res
	}
	return res
}

// Ago renders a relative time such as «۳ ساعت پیش» or «۲ روز دیگر»
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	suffix := "پیش"
	if d < 0 {
		d, suffix = -d, "دیگر"
	}
	type unit struct {
		d    time.Duration
		name string
	}
	for _, u := range []unit{{365 * 24 * time.Hour, "سال"}, {30 * 24 * time.Hour, "ماه"}, {7 * 24 * time.Hour, "هفته"}, {24 * time.Hour, "روز"}, {time.Hour, "ساعت"}, {time.Minute, "دقیقه"}} {
		if d >= u.d {
			return Itoa(int64(d/u.d)) + " " + u.name + " " + suffix
		}
	}
	return "لحظاتی " + suffix
}
