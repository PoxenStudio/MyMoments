package health

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReminderAbnormalItemsSkipsUnjudged(t *testing.T) {
	cfg := &Config{Metrics: []Metric{
		{ID: 1, Key: MetricHeight, Scope: ScopeBuiltin, Name: "身高", Unit: "cm", Decimals: 1, Enabled: true},
		{ID: 3, Key: MetricVision, Scope: ScopeBuiltin, Name: "视力", Decimals: 1, Enabled: true},
	}}
	values := []ReminderValueInput{
		{MetricKey: MetricHeight, Value: 170 * Scale},
		{MetricKey: MetricVision, Value: 4 * Scale},
	}
	assessments := map[string]Assessment{
		MetricHeight: {MetricKey: MetricHeight, ValueValid: true, Level: LevelUnjudged, UnjudgedReason: UnjudgedNoRule},
		MetricVision: {MetricKey: MetricVision, ValueValid: true, Level: LevelRecheck, Direction: DirectionLow},
	}
	items := ReminderAbnormalItems(cfg, values, assessments)
	if len(items) != 1 || items[0].MetricKey != MetricVision {
		t.Fatalf("items = %+v", items)
	}
}

func TestFormatReminderSummary_BMIAndLimit(t *testing.T) {
	items := []ReminderItem{
		{MetricName: "体重", Value: "30.8", Unit: "kg", BMI: "22.0", Level: LevelAttention, Direction: DirectionHigh},
		{MetricName: "视力", Value: "4.0", Level: LevelRecheck, Direction: DirectionLow},
		{MetricName: "血糖", Value: "7.2", Unit: "mmol/L", SubtypeName: "空腹", Level: LevelRecheck, Direction: DirectionHigh},
		{MetricName: "体脂率", Value: "32.0", Unit: "%", Level: LevelAttention, Direction: DirectionHigh},
	}
	summary := FormatReminderSummary("小明", "2026-12-18", items)
	if !strings.Contains(summary, "BMI 22.0") || !strings.Contains(summary, "12-18") {
		t.Fatalf("summary = %q", summary)
	}
	if strings.Contains(summary, "体脂率") {
		t.Fatalf("summary should cap at 3 items: %q", summary)
	}
	long := []ReminderItem{{MetricName: strings.Repeat("长", 120), Value: "1.0", Level: LevelAttention, Direction: DirectionHigh}}
	if got := FormatReminderSummary("小明", "2026-12-18", long); utf8.RuneCountInString(got) > 200 {
		t.Fatalf("summary length = %d", utf8.RuneCountInString(got))
	}
}
