package health

import (
	"math/big"
	"strconv"
	"strings"
)

// 客户端可用的判定等级与方向。
const (
	LevelNormal    = "normal"
	LevelAttention = "attention"
	LevelRecheck   = "recheck"
	LevelUnjudged  = "unjudged"

	DirectionLow  = "low"
	DirectionHigh = "high"
	DirectionNone = "none"
)

const adultReferenceAge = 30

const customValueMax int64 = 1_000_000

type parsedValue struct {
	Primary   int64
	Secondary *int64
	Subtype   string
}

func parseWithDecimals(raw string, decimals int) (int64, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, "请填写数值"
	}
	digits, ok := DecimalDigits(trimmed)
	if !ok {
		return 0, "请填写数字"
	}
	if digits > decimals {
		if decimals == 0 {
			return 0, "只能填整数"
		}
		return 0, "最多填 " + strconv.Itoa(decimals) + " 位小数"
	}
	value, err := ParseDecimal(trimmed, decimals)
	if err != nil {
		return 0, "请填写数字"
	}
	return value, ""
}

func inRange(value, low, high int64) bool {
	return value >= low*Scale && value <= high*Scale
}

func validateDraftValue(metric Metric, draft DraftValue, age int, ageKnown bool, defaultSubtype string) (parsedValue, []FieldIssue) {
	parsed := parsedValue{Subtype: strings.TrimSpace(draft.Subtype)}
	issues := make([]FieldIssue, 0)
	primary, reason := parseWithDecimals(draft.Value, metric.Decimals)
	if reason != "" {
		issues = append(issues, FieldIssue{Field: "value", Reason: reason})
	}
	switch metric.Key {
	case MetricBloodPressure:
		secondary, secReason := parseWithDecimals(draft.Secondary, metric.Decimals)
		if secReason != "" {
			issues = append(issues, FieldIssue{Field: "secondary", Reason: "请填写舒张压"})
		} else {
			parsed.Secondary = &secondary
			if reason == "" {
				if !inRange(primary, 50, 260) {
					issues = append(issues, FieldIssue{Field: "value", Reason: "收缩压超出常见范围，检查一下单位或数值"})
				}
				if !inRange(secondary, 30, 160) {
					issues = append(issues, FieldIssue{Field: "secondary", Reason: "舒张压超出常见范围，检查一下数值"})
				}
				if primary <= secondary {
					issues = append(issues, FieldIssue{Field: "secondary", Reason: "舒张压一般小于收缩压，检查一下"})
				}
			}
		}
	case MetricBloodGlucose:
		if parsed.Subtype == "" {
			parsed.Subtype = defaultSubtype
		}
		if parsed.Subtype == "" {
			parsed.Subtype = "fasting"
		}
		if !subtypeAllowed(metric, parsed.Subtype) {
			issues = append(issues, FieldIssue{Field: "subtype", Reason: "测量条件无效"})
		}
		if reason == "" && !inRange(primary, 1, 40) {
			issues = append(issues, FieldIssue{Field: "value", Reason: "血糖值超出常见范围，核对一下单位"})
		}
	default:
		if reason != "" {
			break
		}
		if issue := rangeIssue(metric, primary, age, ageKnown); issue != "" {
			issues = append(issues, FieldIssue{Field: "value", Reason: issue})
		}
	}
	parsed.Primary = primary
	return parsed, issues
}

func rangeIssue(metric Metric, value int64, age int, ageKnown bool) string {
	switch metric.Key {
	case MetricHeight:
		if ageKnown && age >= 19 {
			if !inRange(value, 100, 250) {
				return "身高超出常见范围，检查一下单位或数值"
			}
			return ""
		}
		if !inRange(value, 30, 250) {
			return "身高超出常见范围，检查一下单位或数值"
		}
	case MetricWeight:
		if !inRange(value, 1, 300) {
			return "体重超出常见范围，检查一下单位或数值"
		}
	case MetricVision:
		if value < 3*Scale || value > 53*Scale/10 {
			return "视力按 5 分制应在 3.0–5.3 之间"
		}
	case MetricBodyFat:
		if !inRange(value, 3, 60) {
			return "体脂率应在 3–60% 之间"
		}
	default:
		if value < 0 || value > customValueMax*Scale {
			return "只能填不小于 0 的数字"
		}
	}
	return ""
}

func subtypeAllowed(metric Metric, subtype string) bool {
	for _, option := range metric.Subtypes {
		if option.Key == subtype {
			return true
		}
	}
	return false
}

// ParseMetricValue 校验并解析指标输入，返回定点主值、第二值、测量条件与字段错误。
func ParseMetricValue(metric Metric, draft DraftValue, age int, ageKnown bool, defaultSubtype string) (int64, *int64, string, []FieldIssue) {
	parsed, issues := validateDraftValue(metric, draft, age, ageKnown, defaultSubtype)
	return parsed.Primary, parsed.Secondary, parsed.Subtype, issues
}

// FormatMetricValue 按指标精度格式化主值与可选的第二值。
func FormatMetricValue(metric Metric, value int64, secondary *int64) string {
	text := FormatDecimal(value, metric.Decimals)
	if secondary != nil {
		return text + "/" + FormatDecimal(*secondary, metric.Decimals)
	}
	return text
}

// ComputeBMI 用体重与身高精确计算 BMI，并 half-up 保留 1 位小数。
func ComputeBMI(weight, height int64) int64 {
	if weight <= 0 || height <= 0 {
		return 0
	}
	numerator := new(big.Int).Mul(big.NewInt(weight), big.NewInt(100_000_000_000))
	denominator := new(big.Int).Mul(big.NewInt(height), big.NewInt(height))
	quotient, remainder := new(big.Int).QuoRem(numerator, denominator, new(big.Int))
	if new(big.Int).Lsh(remainder, 1).Cmp(denominator) >= 0 {
		quotient.Add(quotient, big.NewInt(1))
	}
	return quotient.Int64() * 100_000
}
