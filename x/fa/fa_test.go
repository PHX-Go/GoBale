package fa

import (
	"testing"
	"time"
)

func TestJalaliAnchors(t *testing.T) {
	cases := []struct {
		g    time.Time
		want Date
	}{
		{time.Date(2021, 3, 21, 0, 0, 0, 0, time.UTC), Date{1400, 1, 1}},
		{time.Date(2024, 3, 20, 0, 0, 0, 0, time.UTC), Date{1403, 1, 1}},
		{time.Date(2025, 3, 21, 0, 0, 0, 0, time.UTC), Date{1404, 1, 1}},
		{time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), Date{1405, 9, 16}},
		{time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), Date{1378, 10, 11}},
		{time.Date(2025, 3, 20, 0, 0, 0, 0, time.UTC), Date{1403, 12, 30}}, // leap day
	}
	for _, c := range cases {
		if got := From(c.g); got != c.want {
			t.Fatalf("%s: got %v want %v", c.g.Format("2006-01-02"), got, c.want)
		}
		if back := c.want.Time(time.UTC); back.Format("2006-01-02") != c.g.Format("2006-01-02") {
			t.Fatalf("round trip %v -> %s", c.want, back.Format("2006-01-02"))
		}
	}
	// every day of four years survives a round trip
	for d := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() < 2026; d = d.AddDate(0, 0, 1) {
		if From(d).Time(time.UTC).Format("2006-01-02") != d.Format("2006-01-02") {
			t.Fatalf("round trip failed on %s", d.Format("2006-01-02"))
		}
	}
	if !IsLeap(1403) || IsLeap(1404) || DaysIn(1403, 12) != 30 || DaysIn(1404, 12) != 29 {
		t.Fatal("leap rules")
	}
}

func TestFormatting(t *testing.T) {
	d := time.Date(2026, 12, 7, 15, 4, 0, 0, time.UTC)
	if got := Format(d, true); got != "دوشنبه ۱۶ آذر ۱۴۰۵ ۱۵:۰۴" {
		t.Fatalf("%q", got)
	}
	if Digits("a1405-09") != "a۱۴۰۵-۰۹" || Money(1234567) != "۱٬۲۳۴٬۵۶۷" || Money(-1000) != "-۱٬۰۰۰" {
		t.Fatal("digits/money")
	}
}

func TestWords(t *testing.T) {
	for n, want := range map[int64]string{
		0: "صفر", 5: "پنج", 11: "یازده", 20: "بیست", 21: "بیست و یک", 100: "صد", 1000: "هزار",
		1405: "هزار و چهارصد و پنج", 2000: "دو هزار", 12345: "دوازده هزار و سیصد و چهل و پنج",
		1000000: "یک میلیون", -7: "منفی هفت",
	} {
		if got := Words(n); got != want {
			t.Fatalf("%d: %q != %q", n, got, want)
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for dur, want := range map[time.Duration]string{
		-3 * time.Hour: "۳ ساعت پیش", -2 * 24 * time.Hour: "۲ روز پیش", 5 * time.Minute: "۵ دقیقه دیگر", -10 * time.Second: "لحظاتی پیش",
	} {
		if got := Ago(now.Add(dur), now); got != want {
			t.Fatalf("%v: %q != %q", dur, got, want)
		}
	}
}
