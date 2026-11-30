package domain

import (
	"maps"
	"slices"
	"testing"
	"time"
)

func at(value string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestDeepSeekPeakWindowEdges(t *testing.T) {
	// Monday 7 December 2026 is an ordinary peak day.
	for clock, want := range map[string]bool{
		"00:00:00": false, "00:59:59": false, "00:59:59.999999999": false, "01:00:00": true, "02:30:00": true,
		"04:00:00": true, "04:00:00.000000001": false, "04:00:01": false, "05:59:59": false, "06:00:00": true,
		"08:00:00": true, "10:00:00": true, "10:00:01": false, "12:00:00": false, "23:59:59": false,
	} {
		if got := DeepSeekPeakAt(at("2026-12-07T" + clock + "Z")); got != want {
			t.Errorf("Monday %s UTC peak: %v", clock, got)
		}
	}
	// 09:30 in Beijing is 01:30 UTC.
	if !DeepSeekPeakAt(time.Date(2026, 12, 7, 9, 30, 0, 0, time.FixedZone("CST", 8*3600))) {
		t.Error("a time in another zone is not read in UTC")
	}
}

func TestDeepSeekPeakDays(t *testing.T) {
	check := func(date string, want, wantUnbridged bool, why string) {
		t.Helper()
		day := at(date + "T02:00:00Z")
		if got := DeepSeekPeakDay(day); got != want {
			t.Errorf("%s (%s, %s): peak day %v", date, day.Weekday(), why, got)
		}
		if got := DeepSeekPeakAt(day); got != want {
			t.Errorf("%s 02:00 UTC (%s): peak %v", date, why, got)
		}
		if got := deepSeekPeakDay(day, false); got != wantUnbridged {
			t.Errorf("%s (%s) without bridged peak days: peak day %v", date, why, got)
		}
	}
	for _, date := range []string{"2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2027-03-01", "2028-01-26"} {
		check(date, true, true, "ordinary weekday")
	}
	for _, date := range []string{"2026-12-12", "2026-12-13", "2028-03-04", "2028-03-05"} {
		check(date, false, false, "weekend")
	}
	// Make-up working days are weekends, so they are off-peak.
	for _, date := range []string{"2026-01-04", "2026-02-14", "2026-02-28", "2026-05-09", "2026-09-20", "2026-10-10",
		"2027-01-31", "2027-02-14", "2027-05-08", "2027-09-26", "2027-10-09"} {
		check(date, false, false, "make-up working weekend")
	}
	// Fixed statutory holidays, in a listed year and in one without lunar data.
	for _, date := range []string{"2026-01-01", "2026-05-01", "2026-05-02", "2026-10-01", "2026-10-02", "2026-10-03",
		"2027-01-01", "2028-05-01", "2028-05-02", "2028-10-02", "2028-10-03"} {
		check(date, false, false, "fixed holiday")
	}
	for _, date := range []string{"2026-02-16", "2026-02-17", "2026-02-18", "2026-02-19", "2026-04-05", "2026-06-19", "2026-09-25",
		"2027-02-05", "2027-02-08", "2027-04-05", "2027-06-09", "2027-09-15"} {
		check(date, false, false, "lunar holiday")
	}
	// Weekday rest days of a holiday period that are not statutory holidays.
	for _, date := range []string{"2026-01-02", "2026-02-20", "2026-02-23", "2026-04-06", "2026-05-04", "2026-05-05", "2026-10-05", "2026-10-06", "2026-10-07",
		"2027-02-09", "2027-02-10", "2027-02-11", "2027-02-12", "2027-05-03", "2027-05-04", "2027-05-05", "2027-10-04", "2027-10-05", "2027-10-06", "2027-10-07"} {
		check(date, true, false, "bridged rest day")
	}
	// 2028 has no verified lunar data: 春节 (除夕 25 January) bills at peak,
	// whatever the bridged-day rule.
	check("2028-01-25", true, true, "unlisted lunar holiday")
}

func TestDeepSeekPricePeriod(t *testing.T) {
	for _, c := range []struct {
		name, received, priced string
		want                   string
	}{
		{"E10 touches 01:00", "2026-12-07T00:59:30Z", "2026-12-07T01:00:20Z", PricePeriodPeak},
		{"E10b after 04:00", "2026-12-07T04:01:30Z", "2026-12-07T04:02:00Z", PricePeriodOffPeak},
		{"E10c after 10:00", "2026-12-07T10:01:05Z", "2026-12-07T10:04:00Z", PricePeriodOffPeak},
		{"E10c ends after 10:00", "2026-12-07T09:59:50Z", "2026-12-07T10:02:00Z", PricePeriodPeak},
		{"E10d New Year's Day", "2027-01-01T02:00:00Z", "2027-01-01T02:00:00Z", PricePeriodOffPeak},
		{"E10d Saturday", "2026-12-12T07:00:00Z", "2026-12-12T07:00:00Z", PricePeriodOffPeak},
		{"make-up working Saturday", "2026-02-14T07:00:00Z", "2026-02-14T07:00:00Z", PricePeriodOffPeak},
		{"make-up working Sunday", "2027-01-31T02:00:00Z", "2027-01-31T03:00:00Z", PricePeriodOffPeak},
		{"bridged weekday", "2026-02-20T02:00:00Z", "2026-02-20T02:00:00Z", PricePeriodPeak},
		{"statutory day", "2026-02-17T02:00:00Z", "2026-02-17T02:00:00Z", PricePeriodOffPeak},
		{"crosses 01:00 over 30 minutes", "2026-12-07T00:40:00Z", "2026-12-07T01:10:00Z", PricePeriodPeak},
		{"spans the whole morning gap", "2026-12-07T04:10:00Z", "2026-12-07T05:50:00Z", PricePeriodOffPeak},
		{"margin reaches 06:00", "2026-12-07T04:10:00Z", "2026-12-07T05:59:30Z", PricePeriodPeak},
		{"margin ends on 01:00", "2026-12-07T00:30:00Z", "2026-12-07T00:59:00Z", PricePeriodPeak},
		{"margin ends before 01:00", "2026-12-07T00:30:00Z", "2026-12-07T00:58:59.999999999Z", PricePeriodOffPeak},
		{"margin starts on 04:00", "2026-12-07T04:01:00Z", "2026-12-07T04:30:00Z", PricePeriodPeak},
		{"margin starts after 04:00", "2026-12-07T04:01:00.000000001Z", "2026-12-07T04:30:00Z", PricePeriodOffPeak},
		{"inside a window", "2026-12-07T07:00:00Z", "2026-12-07T07:00:05Z", PricePeriodPeak},
		{"Sunday night into Monday", "2026-12-06T23:30:00Z", "2026-12-07T01:30:00Z", PricePeriodPeak},
		{"Sunday night before Monday's peak", "2026-12-06T22:00:00Z", "2026-12-07T00:58:00Z", PricePeriodOffPeak},
		{"Friday evening into Saturday", "2026-12-11T10:01:30Z", "2026-12-12T09:00:00Z", PricePeriodOffPeak},
		{"statutory holiday into a bridged day", "2026-02-19T23:00:00Z", "2026-02-20T01:00:30Z", PricePeriodPeak},
		{"exactly 24 hours of weekend", "2026-12-12T00:30:00Z", "2026-12-13T00:30:00Z", PricePeriodOffPeak},
		{"more than 24 hours", "2026-12-12T00:30:00Z", "2026-12-13T00:30:00.000000001Z", PricePeriodPeak},
		{"priced before received", "2026-12-13T05:00:00Z", "2026-12-13T04:59:59Z", PricePeriodPeak},
	} {
		if got := DeepSeekPricePeriod(at(c.received), at(c.priced)); got != c.want {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	// With DeepSeekBridgedWeekdayPeak false, a bridged weekday is off-peak and
	// every other day keeps its period.
	for _, c := range []struct {
		name, received, priced string
		want                   string
	}{
		{"bridged weekday", "2026-02-20T02:00:00Z", "2026-02-20T02:00:00Z", PricePeriodOffPeak},
		{"in-lieu weekday", "2026-04-06T07:00:00Z", "2026-04-06T08:00:00Z", PricePeriodOffPeak},
		{"statutory holiday into a bridged day", "2026-02-19T23:00:00Z", "2026-02-20T01:00:30Z", PricePeriodOffPeak},
		{"last bridged day into a working day", "2026-02-23T23:00:00Z", "2026-02-24T01:00:30Z", PricePeriodPeak},
		{"ordinary weekday", "2026-12-07T02:00:00Z", "2026-12-07T02:00:00Z", PricePeriodPeak},
		{"make-up working Saturday", "2026-02-14T07:00:00Z", "2026-02-14T07:00:00Z", PricePeriodOffPeak},
		{"unlisted year", "2028-01-27T02:00:00Z", "2028-01-27T02:00:00Z", PricePeriodPeak},
	} {
		if got := deepSeekPricePeriod(at(c.received), at(c.priced), false); got != c.want {
			t.Errorf("without bridged peak days, %s: %s", c.name, got)
		}
	}
	sunday := at("2026-12-13T05:00:00Z")
	if DeepSeekPricePeriod(time.Time{}, sunday) != PricePeriodPeak || DeepSeekPricePeriod(sunday, time.Time{}) != PricePeriodPeak || DeepSeekPricePeriod(time.Time{}, time.Time{}) != PricePeriodPeak {
		t.Error("a missing time is not billed at peak")
	}
	// Clock readings from time.Now carry a monotonic reading and any zone.
	now := time.Now()
	if got := DeepSeekPricePeriod(now, now.Add(time.Second)); got != PricePeriodPeak && got != PricePeriodOffPeak {
		t.Errorf("period %q", got)
	}
	beijing := time.FixedZone("CST", 8*3600)
	if DeepSeekPricePeriod(time.Date(2026, 12, 7, 12, 1, 30, 0, beijing), time.Date(2026, 12, 7, 12, 2, 0, 0, beijing)) != PricePeriodOffPeak {
		t.Error("Beijing 12:01 (04:01 UTC) is not off-peak")
	}
}

func TestDeepSeekCalendarThrough(t *testing.T) {
	if got := DeepSeekCalendarThrough(); !got.Equal(time.Date(2027, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("calendar through %v", got)
	}
	for _, c := range []struct {
		years []int
		want  string
	}{
		{nil, ""},
		{[]int{2026}, "2026-12-31"},
		{[]int{2026, 2027}, "2027-12-31"},
		{[]int{2026, 2028}, "2026-12-31"},
		{[]int{2028, 2027}, "2028-12-31"},
	} {
		years := map[int]bool{}
		for _, y := range c.years {
			years[y] = true
		}
		got := deepSeekCalendarThrough(years)
		if c.want == "" && !got.IsZero() || c.want != "" && got.Format(time.DateOnly) != c.want {
			t.Errorf("years %v: through %v", c.years, got)
		}
	}
}

// TestDeepSeekHolidayTables checks the shape of the verified data and the
// bridged rest days it implies; the dates themselves are checked against the
// sources cited beside them.
func TestDeepSeekHolidayTables(t *testing.T) {
	if !slices.Equal(slices.Sorted(maps.Keys(deepSeekLunarHolidays)), slices.Sorted(maps.Keys(deepSeekHolidayPeriods))) {
		t.Fatal("the two tables cover different years")
	}
	parse := func(year int, date string) time.Time {
		t.Helper()
		d, err := time.Parse(time.DateOnly, date)
		if err != nil || d.Year() != year {
			t.Fatalf("%d: bad date %q", year, date)
		}
		return d
	}
	inPeriod := func(year int, date string) bool {
		for _, p := range deepSeekHolidayPeriods[year] {
			if p[0] <= date && date <= p[1] {
				return true
			}
		}
		return false
	}
	for year, dates := range deepSeekLunarHolidays {
		if len(dates) != 7 || !slices.IsSorted(dates) {
			t.Fatalf("%d: want 除夕, 初一-初三, 清明, 端午 and 中秋 in order, got %v", year, dates)
		}
		eve := parse(year, dates[0])
		for i, date := range dates {
			if d := parse(year, date); i < 4 && !d.Equal(eve.AddDate(0, 0, i)) {
				t.Errorf("%d: 春节 days are not consecutive: %v", year, dates[:4])
			}
			if slices.Contains(deepSeekFixedHolidays, date[5:]) {
				t.Errorf("%d: %s is also a fixed holiday", year, date)
			}
			// Every statutory day lies in the notice's holiday period.
			if !inPeriod(year, date) {
				t.Errorf("%d: %s is outside every holiday period", year, date)
			}
		}
		if d := parse(year, dates[4]); d.Month() != time.April || d.Day() < 4 || d.Day() > 6 {
			t.Errorf("%d: 清明 on %s", year, dates[4])
		}
		for _, fixed := range deepSeekFixedHolidays {
			if !inPeriod(year, fmt4(year)+"-"+fixed) {
				t.Errorf("%d: fixed holiday %s is outside every holiday period", year, fixed)
			}
		}
	}
	bridged := map[int][]string{}
	for year, periods := range deepSeekHolidayPeriods {
		if len(periods) != 7 {
			t.Errorf("%d: %d holiday periods", year, len(periods))
		}
		for i, p := range periods {
			first, last := parse(year, p[0]), parse(year, p[1])
			if last.Before(first) || i > 0 && p[0] <= periods[i-1][1] {
				t.Errorf("%d: period %v out of order", year, p)
			}
			for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
				date := d.Format(time.DateOnly)
				weekday := d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
				if weekday && !slices.Contains(deepSeekFixedHolidays, date[5:]) && !slices.Contains(deepSeekLunarHolidays[year], date) {
					bridged[year] = append(bridged[year], date)
				}
			}
		}
	}
	// The weekday rest days that are not statutory holidays, as the notices'
	// periods, weekdays and the statutory days imply them.
	want := map[int][]string{
		2026: {"2026-01-02", "2026-02-20", "2026-02-23", "2026-04-06", "2026-05-04", "2026-05-05", "2026-10-05", "2026-10-06", "2026-10-07"},
		2027: {"2027-02-09", "2027-02-10", "2027-02-11", "2027-02-12", "2027-05-03", "2027-05-04", "2027-05-05", "2027-10-04", "2027-10-05", "2027-10-06", "2027-10-07"},
	}
	if !maps.EqualFunc(bridged, want, slices.Equal) {
		t.Fatalf("bridged rest days %v", bridged)
	}
}

func fmt4(year int) string { return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006") }
