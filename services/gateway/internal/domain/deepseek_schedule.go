package domain

import (
	"slices"
	"time"
)

// DeepSeek bills a request at half price off-peak. Its price page says: "Peak
// hours are 01:00 - 04:00 and 06:00 - 10:00 UTC, Monday through Friday,
// excluding Chinese public holidays. All other hours are off-peak, including
// weekends and Chinese public holidays in full." It does not say which instant
// of a request decides, nor how it treats the weekday rest days the State
// Council adds around a public holiday. The gateway reads it so that a
// recorded cost is never below DeepSeek's bill:
//   - a request is off-peak only when every instant of its interval, widened by
//     DeepSeekBoundaryMargin on both sides, lies outside the peak windows, and
//     both ends of each window are peak;
//   - every Saturday and Sunday is off-peak, make-up working days (调休上班)
//     included;
//   - a statutory public holiday (法定节假日) is off-peak all day;
//   - a weekday rest day of an official holiday period that is not a statutory
//     holiday (调休放假, 补假) is a peak day while DeepSeekBridgedWeekdayPeak
//     holds;
//   - a year whose dates are not listed below bills its lunar holidays at peak.
//
// https://api-docs.deepseek.com/quick_start/pricing

// DeepSeekBoundaryMargin widens a request's interval on both sides before its
// price period is decided. It covers every timestamp DeepSeek could use
// (arrival, start of inference, completion) and clock skew between DeepSeek
// and the gateway.
const DeepSeekBoundaryMargin = time.Minute

// DeepSeekBridgedWeekdayPeak bills the weekday rest days of an official
// holiday period that are not statutory holidays, such as Friday 20 February
// 2026 in that year's Spring Festival break, at peak. DeepSeek's text leaves
// them open, so they are peak until DeepSeek's usage records show it bills
// them off-peak.
const DeepSeekBridgedWeekdayPeak = true

// deepSeekPeakWindows are the peak hours of a peak day as offsets from
// midnight UTC; both ends are peak. They lie between 09:00 and 18:00 Beijing
// time, so the UTC date of a peak instant is also its date in China.
var deepSeekPeakWindows = [...][2]time.Duration{{1 * time.Hour, 4 * time.Hour}, {6 * time.Hour, 10 * time.Hour}}

// deepSeekFixedHolidays are the statutory public holidays with a fixed date
// (MM-DD), every year: 元旦 1 January, 劳动节 1 and 2 May, 国庆节 1 to 3
// October. Article 2 of 《全国年节及纪念日放假办法》, as amended by State
// Council Decree No. 795, in force since 1 January 2025:
// https://www.gov.cn/gongbao/2024/issue_11726/202411/content_6989774.html
var deepSeekFixedHolidays = []string{"01-01", "05-01", "05-02", "10-01", "10-02", "10-03"}

// deepSeekLunarHolidays are, per year, the statutory public holidays whose
// date follows the lunar calendar or the 清明 solar term (Article 2 of the same
// law): 春节 on 除夕 and 正月初一 to 初三, and one day each for 清明, 端午
// (五月初五) and 中秋 (八月十五), in that order. The dates come from the Hong
// Kong Observatory's Gregorian-lunar conversion table of the year, in UTC+8
// like Beijing time, and agree with the State Council notice of the year
// (deepSeekHolidayPeriods). A reviewer re-checks every date; a year that
// cannot be verified is left out.
var deepSeekLunarHolidays = map[int][]string{
	// https://www.hko.gov.hk/en/gts/time/calendar/text/files/T2026e.txt
	// The 1st lunar month starts on 17 February, so 除夕, the 29th day of the
	// 12th month, is 16 February; 清明 ("Bright & Clear") is 5 April; the 5th
	// month starts on 15 June and the 8th on 11 September.
	2026: {"2026-02-16", "2026-02-17", "2026-02-18", "2026-02-19", "2026-04-05", "2026-06-19", "2026-09-25"},
	// https://www.hko.gov.hk/en/gts/time/calendar/text/files/T2027e.txt
	// The 1st lunar month starts on 6 February, so 除夕, the 29th day of the
	// 12th month, is 5 February; 清明 is 5 April; the 5th month starts on
	// 5 June and the 8th on 1 September.
	2027: {"2027-02-05", "2027-02-06", "2027-02-07", "2027-02-08", "2027-04-05", "2027-06-09", "2027-09-15"},
}

// deepSeekHolidayPeriods are, per year, the official holiday periods of the
// State Council's notice for that year, first and last day as the notice
// states them. A weekday in a period that is not a statutory holiday is a
// bridged rest day (DeepSeekBridgedWeekdayPeak). The make-up working days the
// notices list are weekends, which are off-peak anyway.
var deepSeekHolidayPeriods = map[int][][2]string{
	// 《国务院办公厅关于2026年部分节假日安排的通知》（国办发明电〔2025〕7号）
	// https://www.gov.cn/gongbao/2025/issue_12406/202511/content_7048922.html
	// 元旦 1月1日至3日; 春节 2月15日（农历腊月二十八）至23日（农历正月初七）;
	// 清明节 4月4日至6日; 劳动节 5月1日至5日; 端午节 6月19日至21日;
	// 中秋节 9月25日至27日; 国庆节 10月1日至7日.
	2026: {{"2026-01-01", "2026-01-03"}, {"2026-02-15", "2026-02-23"}, {"2026-04-04", "2026-04-06"}, {"2026-05-01", "2026-05-05"},
		{"2026-06-19", "2026-06-21"}, {"2026-09-25", "2026-09-27"}, {"2026-10-01", "2026-10-07"}},
	// 《国务院办公厅关于2027年部分节假日安排的通知》（国办发明电〔2026〕10号）
	// https://www.gov.cn/zhengce/content/202611/content_7085101.htm
	// 元旦 1月1日至3日; 春节 2月5日（农历除夕）至13日（农历正月初八）;
	// 清明节 4月3日至5日; 劳动节 5月1日至5日; 端午节 6月9日; 中秋节 9月15日;
	// 国庆节 10月1日至7日.
	2027: {{"2027-01-01", "2027-01-03"}, {"2027-02-05", "2027-02-13"}, {"2027-04-03", "2027-04-05"}, {"2027-05-01", "2027-05-05"},
		{"2027-06-09", "2027-06-09"}, {"2027-09-15", "2027-09-15"}, {"2027-10-01", "2027-10-07"}},
}

// DeepSeekPeakDay reports whether the UTC calendar date of t is a DeepSeek
// peak day: Monday to Friday and not a statutory public holiday, nor, unless
// DeepSeekBridgedWeekdayPeak holds, a bridged rest day.
func DeepSeekPeakDay(t time.Time) bool { return deepSeekPeakDay(t, DeepSeekBridgedWeekdayPeak) }

func deepSeekPeakDay(t time.Time, bridgedPeak bool) bool {
	t = t.UTC()
	if day := t.Weekday(); day == time.Saturday || day == time.Sunday {
		return false
	}
	date := t.Format(time.DateOnly)
	if slices.Contains(deepSeekFixedHolidays, date[5:]) || slices.Contains(deepSeekLunarHolidays[t.Year()], date) {
		return false
	}
	if bridgedPeak {
		return true
	}
	for _, period := range deepSeekHolidayPeriods[t.Year()] {
		if period[0] <= date && date <= period[1] {
			return false
		}
	}
	return true
}

// DeepSeekPeakAt reports whether t lies in a closed peak window
// [01:00:00, 04:00:00] or [06:00:00, 10:00:00] UTC of a peak day.
func DeepSeekPeakAt(t time.Time) bool {
	t = t.UTC()
	if !DeepSeekPeakDay(t) {
		return false
	}
	since := t.Sub(deepSeekMidnight(t))
	for _, w := range deepSeekPeakWindows {
		if since >= w[0] && since <= w[1] {
			return true
		}
	}
	return false
}

// DeepSeekPricePeriod returns PricePeriodOffPeak only when no instant of
// [received - DeepSeekBoundaryMargin, priced + DeepSeekBoundaryMargin] lies
// in a peak window; otherwise PricePeriodPeak. received is when the gateway
// accepted the request and priced when it priced the usage. A zero time,
// priced before received, or more than 24 hours between them is peak.
func DeepSeekPricePeriod(received, priced time.Time) string {
	return deepSeekPricePeriod(received, priced, DeepSeekBridgedWeekdayPeak)
}

func deepSeekPricePeriod(received, priced time.Time, bridgedPeak bool) string {
	if received.IsZero() || priced.IsZero() || priced.Before(received) || priced.Sub(received) > 24*time.Hour {
		return PricePeriodPeak
	}
	from, to := received.Add(-DeepSeekBoundaryMargin).UTC(), priced.Add(DeepSeekBoundaryMargin).UTC()
	for day := deepSeekMidnight(from); !day.After(to); day = day.AddDate(0, 0, 1) {
		if !deepSeekPeakDay(day, bridgedPeak) {
			continue
		}
		for _, w := range deepSeekPeakWindows {
			if !from.After(day.Add(w[1])) && !to.Before(day.Add(w[0])) {
				return PricePeriodPeak
			}
		}
	}
	return PricePeriodOffPeak
}

// DeepSeekCalendarThrough is 31 December of the last year that has a verified
// entry in both tables above; zero time when none. Years count only while
// they follow each other from the first listed one, so a missing year is
// never skipped over.
func DeepSeekCalendarThrough() time.Time {
	years := map[int]bool{}
	for year := range deepSeekLunarHolidays {
		if _, ok := deepSeekHolidayPeriods[year]; ok {
			years[year] = true
		}
	}
	return deepSeekCalendarThrough(years)
}

func deepSeekCalendarThrough(years map[int]bool) time.Time {
	first := 0
	for year, listed := range years {
		if listed && (first == 0 || year < first) {
			first = year
		}
	}
	if first == 0 {
		return time.Time{}
	}
	last := first
	for years[last+1] {
		last++
	}
	return time.Date(last, time.December, 31, 0, 0, 0, 0, time.UTC)
}

func deepSeekMidnight(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
