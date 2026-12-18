package finance

import (
	"fmt"
	"time"
)

// RecurTemplate 是周期模板计算所需的字段子集。
type RecurTemplate struct {
	RecurUnit      string
	IntervalN      int
	Weekday        *int
	DayOfMonth     *int
	MonthOfYear    *int
	StartDate      string
	EndType        string
	EndDate        *string
	MaxOccurrences *int
}

// Occurrence 是一个周期期次。
type Occurrence struct {
	Date      string
	PeriodKey string
}

// PeriodKeyFor 计算日期对应的期次键。
func PeriodKeyFor(unit, date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	switch unit {
	case "week":
		y, w := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", y, w)
	case "month":
		return fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month()))
	case "quarter":
		return fmt.Sprintf("%04d-Q%d", t.Year(), (int(t.Month())-1)/3+1)
	case "year":
		return fmt.Sprintf("%04d", t.Year())
	default:
		return date
	}
}

// GenerateOccurrences 生成 [from, to] 区间内的期次，已应用结束条件。
func GenerateOccurrences(tpl RecurTemplate, from, to string) []Occurrence {
	out := make([]Occurrence, 0)
	if !ValidDate(tpl.StartDate) || !ValidDate(from) || !ValidDate(to) || to < from {
		return out
	}
	startT, _ := time.Parse("2006-01-02", tpl.StartDate)
	fromT, _ := time.Parse("2006-01-02", from)
	toT, _ := time.Parse("2006-01-02", to)
	interval := tpl.IntervalN
	if interval <= 0 {
		interval = 1
	}
	count := 0
	for k := 0; k < 5000; k++ {
		var date time.Time
		ok := true
		switch tpl.RecurUnit {
		case "day":
			date = startT.AddDate(0, 0, k*interval)
		case "week":
			weekday := int(startT.Weekday())
			if tpl.Weekday != nil && *tpl.Weekday >= 0 && *tpl.Weekday <= 6 {
				weekday = *tpl.Weekday
			}
			delta := (weekday - int(startT.Weekday()) + 7) % 7
			first := startT.AddDate(0, 0, delta)
			date = first.AddDate(0, 0, k*7*interval)
		case "month", "quarter":
			step := interval
			if tpl.RecurUnit == "quarter" {
				step = interval * 3
			}
			baseYear, baseMonth := startT.Year(), int(startT.Month())
			total := baseYear*12 + (baseMonth - 1) + k*step
			year := total / 12
			month := total%12 + 1
			day := startT.Day()
			if tpl.DayOfMonth != nil && (*tpl.DayOfMonth == 0 || *tpl.DayOfMonth >= 1) {
				day = *tpl.DayOfMonth
			}
			resolved, err := time.Parse("2006-01-02", ResolveDayOfMonth(year, month, day))
			if err != nil {
				ok = false
			} else {
				date = resolved
			}
		case "year":
			year := startT.Year() + k*interval
			month := int(startT.Month())
			if tpl.MonthOfYear != nil && *tpl.MonthOfYear >= 1 && *tpl.MonthOfYear <= 12 {
				month = *tpl.MonthOfYear
			}
			day := startT.Day()
			if tpl.DayOfMonth != nil && (*tpl.DayOfMonth == 0 || *tpl.DayOfMonth >= 1) {
				day = *tpl.DayOfMonth
			}
			resolved, err := time.Parse("2006-01-02", ResolveDayOfMonth(year, month, day))
			if err != nil {
				ok = false
			} else {
				date = resolved
			}
		default:
			return out
		}
		if !ok {
			continue
		}
		if date.Before(startT) {
			continue
		}
		if date.After(toT) {
			break
		}
		if tpl.EndType == "until_date" && tpl.EndDate != nil && *tpl.EndDate != "" && date.Format("2006-01-02") > *tpl.EndDate {
			break
		}
		if tpl.EndType == "count" && tpl.MaxOccurrences != nil && count >= *tpl.MaxOccurrences {
			break
		}
		count++
		if date.Before(fromT) {
			continue
		}
		ds := date.Format("2006-01-02")
		out = append(out, Occurrence{Date: ds, PeriodKey: PeriodKeyFor(tpl.RecurUnit, ds)})
	}
	return out
}

// OccurrenceCount 返回自开始日期至指定日期的期次总数，用于共 N 期判断。
func OccurrenceCount(tpl RecurTemplate, until string) int {
	if !ValidDate(tpl.StartDate) || !ValidDate(until) || until < tpl.StartDate {
		return 0
	}
	all := GenerateOccurrences(RecurTemplate{
		RecurUnit: tpl.RecurUnit, IntervalN: tpl.IntervalN, Weekday: tpl.Weekday,
		DayOfMonth: tpl.DayOfMonth, MonthOfYear: tpl.MonthOfYear, StartDate: tpl.StartDate,
		EndType: "never",
	}, tpl.StartDate, until)
	return len(all)
}

// NextOccurrence 返回严格晚于 after 的下一期。
func NextOccurrence(tpl RecurTemplate, after string) (Occurrence, bool) {
	from := AddDays(after, 1)
	if !ValidDate(tpl.StartDate) {
		return Occurrence{}, false
	}
	if from < tpl.StartDate {
		from = tpl.StartDate
	}
	to := AddDays(from, 366*40)
	list := GenerateOccurrences(tpl, from, to)
	if len(list) == 0 {
		return Occurrence{}, false
	}
	return list[0], true
}
