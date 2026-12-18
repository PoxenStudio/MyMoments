package health

import (
	"errors"
	"time"
)

// 年龄分组键，与 health_priority_configs.group_key 一致。
const (
	AgeGroupChild      = "child"
	AgeGroupYoung      = "young"
	AgeGroupMiddleAged = "middle_aged"
	AgeGroupGeneral    = "general"
)

// ErrBeforeBirth 表示目标日期早于出生日期。
var ErrBeforeBirth = errors.New("date before birth")

func parseDateIn(raw string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation("2006-01-02", raw, loc)
	if err != nil || t.Format("2006-01-02") != raw {
		return time.Time{}, errors.New("invalid date")
	}
	return t, nil
}

func isLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func anniversary(birth time.Time, year int, loc *time.Location) time.Time {
	day := birth.Day()
	if birth.Month() == time.February && day == 29 && !isLeapYear(year) {
		day = 28
	}
	return time.Date(year, birth.Month(), day, 0, 0, 0, 0, loc)
}

// AgeAt 返回出生日期到目标日期的满周岁；2 月 29 日出生者在非闰年按 2 月 28 日满岁。
func AgeAt(birthDate, atDate string, loc *time.Location) (int, error) {
	if loc == nil {
		loc = time.UTC
	}
	birth, err := parseDateIn(birthDate, loc)
	if err != nil {
		return 0, err
	}
	at, err := parseDateIn(atDate, loc)
	if err != nil {
		return 0, err
	}
	if at.Before(birth) {
		return 0, ErrBeforeBirth
	}
	years := at.Year() - birth.Year()
	if at.Before(anniversary(birth, at.Year(), loc)) {
		years--
	}
	if years < 0 {
		return 0, ErrBeforeBirth
	}
	return years, nil
}

// MonthsAt 返回完成月龄，按目标日期所在月的有效生日日截断。
func MonthsAt(birthDate, atDate string, loc *time.Location) (int, error) {
	if loc == nil {
		loc = time.UTC
	}
	birth, err := parseDateIn(birthDate, loc)
	if err != nil {
		return 0, err
	}
	at, err := parseDateIn(atDate, loc)
	if err != nil {
		return 0, err
	}
	if at.Before(birth) {
		return 0, ErrBeforeBirth
	}
	months := (at.Year()-birth.Year())*12 + int(at.Month()) - int(birth.Month())
	day := birth.Day()
	if maxDay := daysInMonth(at.Year(), at.Month()); day > maxDay {
		day = maxDay
	}
	if at.Day() < day {
		months--
	}
	if months < 0 {
		return 0, ErrBeforeBirth
	}
	return months, nil
}

// AgeGroup 按满周岁返回年龄分组键。
func AgeGroup(age int) string {
	switch {
	case age <= 18:
		return AgeGroupChild
	case age <= 39:
		return AgeGroupYoung
	default:
		return AgeGroupMiddleAged
	}
}
