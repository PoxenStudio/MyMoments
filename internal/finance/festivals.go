package finance

import (
	"fmt"
	"time"

	"mymoments/internal/holiday"
)

// Festival 描述一个内置节日预算键。
type Festival struct {
	Key            string
	Name           string
	IsLunar        bool
	DefaultEnabled bool
	DefaultMonth   int
}

// Festivals 是 10 个内置节日，顺序与迁移种子一致。
var Festivals = []Festival{
	{"spring_festival", "春节", true, true, 2},
	{"mid_autumn", "中秋", true, true, 9},
	{"national_day", "国庆", false, true, 10},
	{"labor_day", "五一", false, true, 5},
	{"new_year", "元旦", false, false, 1},
	{"qingming", "清明", false, false, 4},
	{"dragon_boat", "端午", true, false, 5},
	{"children_day", "儿童节", false, false, 6},
	{"school_season", "开学季", false, false, 9},
	{"double_eleven", "双十一", false, false, 11},
}

// FestivalByKey 按键查找节日定义。
func FestivalByKey(key string) (Festival, bool) {
	for _, f := range Festivals {
		if f.Key == key {
			return f, true
		}
	}
	return Festival{}, false
}

// FestivalDate 返回节日在指定公历年的公历日期。
func FestivalDate(year int, key string) (string, error) {
	switch key {
	case "spring_festival":
		return holiday.SpringFestival(year), nil
	case "mid_autumn":
		return holiday.MidAutumn(year), nil
	case "dragon_boat":
		return holiday.DragonBoat(year), nil
	case "qingming":
		return holiday.Qingming(year), nil
	case "national_day":
		return fmt.Sprintf("%04d-10-01", year), nil
	case "labor_day":
		return fmt.Sprintf("%04d-05-01", year), nil
	case "new_year":
		return fmt.Sprintf("%04d-01-01", year), nil
	case "children_day":
		return fmt.Sprintf("%04d-06-01", year), nil
	case "school_season":
		return fmt.Sprintf("%04d-09-01", year), nil
	case "double_eleven":
		return fmt.Sprintf("%04d-11-11", year), nil
	default:
		return "", fmt.Errorf("未知节日：%s", key)
	}
}

// FestivalMonth 返回节日在指定公历年所在的公历月份。
func FestivalMonth(year int, key string) (int, error) {
	date, err := FestivalDate(year, key)
	if err != nil {
		return 0, err
	}
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0, err
	}
	return int(t.Month()), nil
}

// FestivalsInYear 返回该年每个节日对应的月份映射。
func FestivalsInYear(year int) map[string]int {
	out := make(map[string]int, len(Festivals))
	for _, f := range Festivals {
		m, err := FestivalMonth(year, f.Key)
		if err == nil {
			out[f.Key] = m
		}
	}
	return out
}

// FestivalsInMonth 返回某年某月落位的节日键。
func FestivalsInMonth(year, month int) []string {
	out := make([]string, 0, 2)
	for _, f := range Festivals {
		m, err := FestivalMonth(year, f.Key)
		if err == nil && m == month {
			out = append(out, f.Key)
		}
	}
	return out
}
