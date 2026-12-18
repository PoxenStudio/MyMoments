package health

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ReminderValueInput 是提醒评估所需的记录值。
type ReminderValueInput struct {
	MetricKey string
	Value     int64
	Secondary *int64
	Subtype   string
}

// ReminderItem 是一条进入提醒的异常指标快照。
type ReminderItem struct {
	MetricKey   string `json:"metricKey"`
	MetricName  string `json:"metricName"`
	Level       string `json:"level"`
	Direction   string `json:"direction"`
	Value       string `json:"value"`
	Secondary   string `json:"secondary,omitempty"`
	Subtype     string `json:"subtype,omitempty"`
	SubtypeName string `json:"subtypeName,omitempty"`
	Unit        string `json:"unit"`
	BMI         string `json:"bmi,omitempty"`
}

// ReminderAbnormalItems 从判定结果中筛出需要提醒的异常项，按记录顺序输出。
func ReminderAbnormalItems(cfg *Config, values []ReminderValueInput, assessments map[string]Assessment) []ReminderItem {
	items := make([]ReminderItem, 0, len(values))
	for _, value := range values {
		assessment, ok := assessments[value.MetricKey]
		if !ok || !assessment.ValueValid {
			continue
		}
		if assessment.Level == "" || assessment.Level == LevelNormal || assessment.Level == LevelUnjudged {
			continue
		}
		metric, ok := cfg.MetricByKey(value.MetricKey)
		if !ok {
			continue
		}
		item := ReminderItem{
			MetricKey:  metric.Key,
			MetricName: metric.Name,
			Level:      assessment.Level,
			Direction:  assessment.Direction,
			Value:      FormatDecimal(value.Value, metric.Decimals),
			Unit:       metric.Unit,
		}
		if value.Secondary != nil {
			item.Secondary = FormatDecimal(*value.Secondary, metric.Decimals)
		}
		if value.Subtype != "" {
			item.Subtype = value.Subtype
			for _, subtype := range metric.Subtypes {
				if subtype.Key == value.Subtype {
					item.SubtypeName = subtype.Label
					break
				}
			}
		}
		if metric.Key == MetricWeight && assessment.BMI != nil {
			item.BMI = *assessment.BMI
		}
		items = append(items, item)
	}
	return items
}

// FormatReminderSnapshot 输出 abnormal_metrics 的 JSON 快照。
func FormatReminderSnapshot(items []ReminderItem) (string, error) {
	raw, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// FormatReminderSummary 生成站内通知摘要，最多列 3 项且不超过 200 字。
func FormatReminderSummary(memberName, recordDate string, items []ReminderItem) string {
	parts := make([]string, 0, 3)
	for index, item := range items {
		if index == 3 {
			break
		}
		parts = append(parts, formatReminderItem(item))
	}
	if len(parts) == 0 {
		return ""
	}
	summary := fmt.Sprintf("%s %s 健康记录：%s 需要关注", memberName, reminderDateLabel(recordDate), strings.Join(parts, "；"))
	return truncateRunes(summary, 200)
}

func formatReminderItem(item ReminderItem) string {
	value := item.Value
	if item.Secondary != "" {
		value = value + "/" + item.Secondary
	}
	if item.Unit != "" {
		value = value + " " + item.Unit
	}
	name := item.MetricName
	if item.SubtypeName != "" {
		name = name + "（" + item.SubtypeName + "）"
	}
	label := "需关注"
	switch item.Direction {
	case DirectionLow:
		label = "偏低"
	case DirectionHigh:
		label = "偏高"
	}
	bmi := ""
	if item.BMI != "" {
		bmi = "（BMI " + item.BMI + "）"
	}
	return name + " " + value + bmi + " " + label
}

func reminderDateLabel(recordDate string) string {
	if len(recordDate) == 10 {
		return recordDate[5:]
	}
	return recordDate
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
