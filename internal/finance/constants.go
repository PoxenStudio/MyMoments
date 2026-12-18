package finance

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxAmountCents = 999999999
	MaxNoteRunes   = 200
	MaxTags        = 5
	MaxTagRunes    = 20
	MaxMerchant    = 100
	MaxTodoMembers = 3
	MaxEntryImages = 9
	MaxEntryImageB = 10 << 20
	MaxRecordImgs  = 3
	MaxRecords     = 200
	MaxExchange    = 2000
	MaxSavingsGoal = 10
	MaxPinnedCats  = 8
	MaxAuditDays   = 365
)

// PaymentMethods 是支付方式的合法取值。
var PaymentMethods = map[string]bool{
	"wechat": true, "alipay": true, "unionpay": true, "debit": true,
	"credit": true, "huabei": true, "cash": true, "other": true,
}

// PaymentLabels 是导出与展示用的支付方式名称。
var PaymentLabels = map[string]string{
	"wechat": "微信", "alipay": "支付宝", "unionpay": "云闪付", "debit": "储蓄卡",
	"credit": "信用卡", "huabei": "花呗/白条", "cash": "现金", "other": "其他",
}

// DirectionLabels 是资金方向的中文名称。
var DirectionLabels = map[string]string{
	"expense": "支出", "income": "收入", "transfer": "内部转账",
	"borrow": "借", "return": "还", "favor_in": "入", "favor_return": "还",
}

// DomainLabels 是记账类别的中文名称。
var DomainLabels = map[string]string{
	"family": "家庭", "loan": "借还", "favor": "人情往来",
}

// BookLabels 是账本的中文名称。
var BookLabels = map[string]string{
	"personal": "我的账本", "family": "家庭账本",
}

// DefaultPinnedKeys 是新用户的默认常用归类。
var DefaultPinnedKeys = []string{"exp.food", "exp.food.grocery", "exp.transport", "exp.daily", "exp.redpacket", "exp.other"}

// ValidDate 校验 YYYY-MM-DD 格式日期。
func ValidDate(v string) bool {
	if len(v) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

// ValidTime 校验 HH:MM 格式时间。
func ValidTime(v string) bool {
	if len(v) != 5 {
		return false
	}
	_, err := time.Parse("15:04", v)
	return err == nil
}

// NormalizeTags 去空格、去重并校验数量与长度。
func NormalizeTags(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{}, nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		tag := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(raw), "#"))
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxTagRunes {
			return nil, fmt.Errorf("标签最长 %d 个字符", MaxTagRunes)
		}
		if seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	if len(out) > MaxTags {
		return nil, fmt.Errorf("标签最多 %d 个", MaxTags)
	}
	return out, nil
}

// CategoryAppliesTo 校验归类方向与账目条件匹配。
func CategoryAppliesTo(domain, direction string) string {
	switch domain {
	case "family":
		return direction
	case "favor":
		if direction == "favor_in" {
			return "favor_in"
		}
		return "favor_out"
	default:
		return ""
	}
}

// ValidEntryCombination 校验记账类别、方向、立场组合。
func ValidEntryCombination(domain, direction string, stance *string) error {
	switch domain {
	case "family":
		if direction != "expense" && direction != "income" && direction != "transfer" {
			return fmt.Errorf("家庭记账的资金方向只能是支出、收入或内部转账")
		}
		if stance != nil && *stance != "" {
			return fmt.Errorf("家庭记账不支持立场")
		}
	case "loan":
		if direction != "borrow" && direction != "return" {
			return fmt.Errorf("借还的资金方向只能是借或还")
		}
		if stance == nil || (*stance != "receivable" && *stance != "payable") {
			return fmt.Errorf("借还必须选择立场")
		}
	case "favor":
		if direction != "favor_in" && direction != "favor_return" {
			return fmt.Errorf("人情往来的资金方向只能是入或还")
		}
		if stance != nil && *stance != "" {
			return fmt.Errorf("人情往来不支持立场")
		}
	default:
		return fmt.Errorf("记账类别无效")
	}
	return nil
}

// FormatYuan 把分格式化为两位小数。
func FormatYuan(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	yuan := cents / 100
	frac := cents % 100
	if neg {
		return fmt.Sprintf("-%d.%02d", yuan, frac)
	}
	return fmt.Sprintf("%d.%02d", yuan, frac)
}

// FormatYuanDisplay 把分格式化为带千分位的金额。
func FormatYuanDisplay(cents int64) string {
	prefix := ""
	if cents < 0 {
		prefix = "-"
		cents = -cents
	}
	yuan := fmt.Sprintf("%d", cents/100)
	var b strings.Builder
	for i, ch := range yuan {
		if i > 0 && (len(yuan)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return fmt.Sprintf("%s¥%s.%02d", prefix, b.String(), cents%100)
}

// MonthOf 返回日期所在年月。
func MonthOf(date string) (int, int, bool) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return 0, 0, false
	}
	return t.Year(), int(t.Month()), true
}

// ClampDate 返回 y-m 月的第 day 天，超出时取月末。
func ClampDate(year, month, day int) string {
	if day <= 0 {
		day = 1
	}
	t := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	last := t.AddDate(0, 1, -1).Day()
	if day > last {
		day = last
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

// LastDayOfMonth 返回 y-m 月的最后一天日号。
func LastDayOfMonth(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// AddDays 对 YYYY-MM-DD 加减天数。
func AddDays(date string, days int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format("2006-01-02")
}

// ValidDayOfMonth 校验每月日号，0 表示每月最后一天。
func ValidDayOfMonth(day int) bool {
	return day >= 0 && day <= 31
}

// ResolveDayOfMonth 计算模板在指定年月的实际日号。
func ResolveDayOfMonth(year, month, day int) string {
	if day <= 0 {
		return ClampDate(year, month, LastDayOfMonth(year, month))
	}
	return ClampDate(year, month, day)
}
