package finance

import (
	"fmt"
	"time"
)

// SavingsPeriodSpan 描述存钱目标的一个周期区间。
type SavingsPeriodSpan struct {
	PeriodKey   string
	PeriodStart string
	PeriodEnd   string
}

// SavingsPeriods 生成 [from, to] 内与目标周期相交的期次。
func SavingsPeriods(cycle, startDate, from, to string) []SavingsPeriodSpan {
	out := make([]SavingsPeriodSpan, 0)
	if cycle == "once" || !ValidDate(startDate) || !ValidDate(from) && from != "" || !ValidDate(to) {
		return out
	}
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return out
	}
	if from == "" {
		from = startDate
	}
	fromT, err := time.Parse("2006-01-02", from)
	if err != nil {
		return out
	}
	toT, err := time.Parse("2006-01-02", to)
	if err != nil {
		return out
	}
	cur := start
	keyPrefix := "M"
	switch cycle {
	case "weekly":
		keyPrefix = "W"
	case "monthly":
		keyPrefix = "M"
	case "yearly":
		keyPrefix = "Y"
	default:
		return out
	}
	for i := 0; i < 5000; i++ {
		var next time.Time
		switch cycle {
		case "weekly":
			next = cur.AddDate(0, 0, 7)
		case "monthly":
			next = addMonthsKeepDay(start, i+1)
		case "yearly":
			next = addYearsKeepDay(start, i+1)
		}
		startStr := cur.Format("2006-01-02")
		endStr := next.AddDate(0, 0, -1).Format("2006-01-02")
		if cur.After(toT) {
			break
		}
		if !next.Before(fromT) || endStr >= from {
			if endStr >= from && startStr <= to {
				out = append(out, SavingsPeriodSpan{
					PeriodKey:   fmt.Sprintf("%s:%s", keyPrefix, startStr),
					PeriodStart: startStr,
					PeriodEnd:   endStr,
				})
			}
		}
		cur = next
		if cur.After(toT) {
			break
		}
	}
	return out
}

func addMonthsKeepDay(start time.Time, months int) time.Time {
	total := start.Year()*12 + int(start.Month()) - 1 + months
	year := total / 12
	month := total%12 + 1
	day := start.Day()
	last := LastDayOfMonth(year, month)
	if day > last {
		day = last
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func addYearsKeepDay(start time.Time, years int) time.Time {
	year := start.Year() + years
	month := int(start.Month())
	day := start.Day()
	last := LastDayOfMonth(year, month)
	if day > last {
		day = last
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// CurrentPeriodSpan 返回包含指定日期的期次；日期早于开始时返回第一期的计划期次。
func CurrentPeriodSpan(cycle, startDate, date string) (SavingsPeriodSpan, bool) {
	if cycle == "once" || !ValidDate(startDate) || !ValidDate(date) {
		return SavingsPeriodSpan{}, false
	}
	if date < startDate {
		date = startDate
	}
	spans := SavingsPeriods(cycle, startDate, date, AddDays(date, 400))
	if len(spans) == 0 {
		return SavingsPeriodSpan{}, false
	}
	return spans[0], true
}

// GraceDays 是存钱周期结束后的补存宽限天数。
const GraceDays = 3

// ComputePeriodStatus 根据已存、手动标记与今天计算期次状态。
func ComputePeriodStatus(span SavingsPeriodSpan, target, saved int64, manual *string, today string) string {
	if manual != nil {
		if *manual == "achieved" {
			if saved > target {
				return "exceeded"
			}
			return "achieved"
		}
		if *manual == "missed" {
			return "missed"
		}
	}
	if today < span.PeriodStart {
		return "planned"
	}
	if saved > target && target > 0 {
		return "exceeded"
	}
	if saved >= target && target > 0 {
		return "achieved"
	}
	if today > span.PeriodEnd {
		return "missed"
	}
	return "active"
}

// PeriodGraceUntil 返回周期宽限期结束时间（周期结束后 GraceDays 天的 23:59:59）。
func PeriodGraceUntil(periodEnd string, loc *time.Location) int64 {
	t, err := time.ParseInLocation("2006-01-02", periodEnd, loc)
	if err != nil {
		return 0
	}
	return t.AddDate(0, 0, GraceDays+1).Unix() - 1
}
