package health_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"mymoments/internal/health"
	"mymoments/internal/store"
)

var engineSequence atomic.Int64

func newEngine(t *testing.T) *health.Engine {
	t.Helper()
	engine, _ := newEngineWithConfig(t, nil)
	return engine
}

func newEngineWithConfig(t *testing.T, mutate func(*health.Config) *health.Config) (*health.Engine, *health.Config) {
	t.Helper()
	name := fmt.Sprintf("health_engine_%d.db", engineSequence.Add(1))
	dsn := "file:" + filepath.Join(t.TempDir(), name) + "?_pragma=foreign_keys(1)"
	st, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := st.LoadHealthConfig(context.Background())
	if err != nil {
		t.Fatalf("load health config: %v", err)
	}
	if mutate != nil {
		cfg = mutate(cfg)
	}
	standards, err := health.LoadStandards()
	if err != nil {
		t.Fatalf("load standards: %v", err)
	}
	engine, err := health.NewEngine(cfg, standards)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	return engine, cfg
}

func subject(sex, birth, record string) health.Subject {
	return health.Subject{Sex: sex, BirthDate: birth, RecordDate: record}
}

func draft(key, value string) health.DraftValue {
	return health.DraftValue{MetricKey: key, Value: value}
}

func dualDraft(key, value, secondary string) health.DraftValue {
	return health.DraftValue{MetricKey: key, Value: value, Secondary: secondary}
}

func typedDraft(key, value, subtype string) health.DraftValue {
	return health.DraftValue{MetricKey: key, Value: value, Subtype: subtype}
}

func assessOne(t *testing.T, engine *health.Engine, subj health.Subject, item health.DraftValue, history health.History) health.Assessment {
	t.Helper()
	items := engine.AssessAll(subj, []health.DraftValue{item}, history, "小明")
	if len(items) != 1 {
		t.Fatalf("assess items = %d, want 1", len(items))
	}
	return items[0]
}

type levelCase struct {
	value     string
	level     string
	direction string
}

func checkCases(t *testing.T, engine *health.Engine, subj health.Subject, key string, cases []levelCase) {
	t.Helper()
	for _, tc := range cases {
		item := assessOne(t, engine, subj, draft(key, tc.value), health.History{})
		if item.Level != tc.level || item.Direction != tc.direction {
			t.Fatalf("%s=%s got %s/%s (%s), want %s/%s", key, tc.value, item.Level, item.Direction, item.UnjudgedReason, tc.level, tc.direction)
		}
	}
}

func TestHeightStandards(t *testing.T) {
	engine := newEngine(t)
	sevenYears := subject("male", "2019-01-01", "2026-01-01")
	checkCases(t, engine, sevenYears, health.MetricHeight, []levelCase{
		{"113.5", health.LevelAttention, health.DirectionLow},
		{"113.6", health.LevelNormal, health.DirectionNone},
		{"137.4", health.LevelNormal, health.DirectionNone},
		{"137.5", health.LevelNormal, health.DirectionHigh},
	})
	month81 := subject("male", "2019-04-01", "2026-01-01")
	checkCases(t, engine, month81, health.MetricHeight, []levelCase{
		{"114.4", health.LevelAttention, health.DirectionLow},
		{"114.5", health.LevelNormal, health.DirectionNone},
		{"132.6", health.LevelNormal, health.DirectionHigh},
	})
	adult := subject("male", "2007-06-01", "2026-06-01")
	item := assessOne(t, engine, adult, draft(health.MetricHeight, "170"), health.History{})
	if item.Level != health.LevelUnjudged || item.UnjudgedReason != health.UnjudgedNoRule {
		t.Fatalf("adult height = %s/%s, want unjudged/no_rule", item.Level, item.UnjudgedReason)
	}
}

func TestHeightProfileGaps(t *testing.T) {
	engine := newEngine(t)
	noBirth := assessOne(t, engine, subject("male", "", "2026-01-01"), draft(health.MetricHeight, "120"), health.History{})
	if noBirth.Level != health.LevelUnjudged || noBirth.UnjudgedReason != health.UnjudgedMissingProfile {
		t.Fatalf("height without birth date = %s/%s", noBirth.Level, noBirth.UnjudgedReason)
	}
	noSex := assessOne(t, engine, subject("", "2019-01-01", "2026-01-01"), draft(health.MetricHeight, "120"), health.History{})
	if noSex.Level != health.LevelUnjudged || noSex.UnjudgedReason != health.UnjudgedMissingSex {
		t.Fatalf("height without sex = %s/%s", noSex.Level, noSex.UnjudgedReason)
	}
}

func TestWeightBMI(t *testing.T) {
	engine := newEngine(t)
	sevenYears := subject("male", "2019-01-01", "2026-01-01")
	withHeight := func(weight, height string) []health.DraftValue {
		return []health.DraftValue{draft(health.MetricWeight, weight), draft(health.MetricHeight, height)}
	}
	cases := []struct {
		weight    string
		height    string
		level     string
		direction string
		bmi       string
	}{
		{"22.0", "120", health.LevelNormal, health.DirectionNone, "15.3"},
		{"25.0", "120", health.LevelAttention, health.DirectionHigh, "17.4"},
		{"30.0", "120", health.LevelRecheck, health.DirectionHigh, "20.8"},
		{"18.0", "120", health.LevelAttention, health.DirectionLow, "12.5"},
	}
	for _, tc := range cases {
		items := engine.AssessAll(sevenYears, withHeight(tc.weight, tc.height), health.History{}, "小明")
		weight := items[0]
		if weight.Level != tc.level || weight.Direction != tc.direction {
			t.Fatalf("weight %s/%s got %s/%s", tc.weight, tc.height, weight.Level, weight.Direction)
		}
		if weight.BMI == nil || *weight.BMI != tc.bmi {
			t.Fatalf("bmi = %v, want %s", weight.BMI, tc.bmi)
		}
		if weight.UsedHeightDate == nil || *weight.UsedHeightDate != sevenYears.RecordDate {
			t.Fatalf("usedHeightDate = %v", weight.UsedHeightDate)
		}
	}
	history := health.History{Height: &health.PreviousValue{Value: 120 * health.Scale, RecordDate: "2025-12-01"}}
	fallback := assessOne(t, engine, sevenYears, health.DraftValue{MetricKey: health.MetricWeight, Value: "30"}, history)
	if fallback.Level != health.LevelRecheck || fallback.UsedHeightDate == nil || *fallback.UsedHeightDate != "2025-12-01" {
		t.Fatalf("fallback bmi = %s usedHeightDate %v", fallback.Level, fallback.UsedHeightDate)
	}
	missing := assessOne(t, engine, sevenYears, draft(health.MetricWeight, "30"), health.History{})
	if missing.Level != health.LevelUnjudged || missing.UnjudgedReason != health.UnjudgedMissingHeight {
		t.Fatalf("weight without height = %s/%s", missing.Level, missing.UnjudgedReason)
	}
	adult := subject("male", "1996-06-01", "2026-06-01")
	adultCases := []struct {
		weight string
		level  string
	}{
		{"51", health.LevelNormal},
		{"45", health.LevelAttention},
		{"80", health.LevelRecheck},
	}
	for _, tc := range adultCases {
		items := engine.AssessAll(adult, []health.DraftValue{draft(health.MetricWeight, tc.weight), draft(health.MetricHeight, "165")}, health.History{}, "本人")
		if items[0].Level != tc.level {
			t.Fatalf("adult weight %s = %s, want %s", tc.weight, items[0].Level, tc.level)
		}
	}
	unknownSex := subject("", "2019-01-01", "2026-01-01")
	sexItem := assessOne(t, engine, unknownSex, draft(health.MetricWeight, "30"), health.History{Height: &health.PreviousValue{Value: 120 * health.Scale, RecordDate: "2025-12-01"}})
	if sexItem.UnjudgedReason != health.UnjudgedMissingSex {
		t.Fatalf("child bmi without sex = %s/%s", sexItem.Level, sexItem.UnjudgedReason)
	}
	adultNoSex := assessOne(t, engine, subject("", "1996-06-01", "2026-06-01"), draft(health.MetricWeight, "60"), health.History{Height: &health.PreviousValue{Value: 170 * health.Scale, RecordDate: "2025-12-01"}})
	if adultNoSex.Level != health.LevelNormal {
		t.Fatalf("adult bmi without sex = %s/%s", adultNoSex.Level, adultNoSex.UnjudgedReason)
	}
}

func TestComputeBMIHalfUp(t *testing.T) {
	cases := []struct {
		weight, height int64
		want           int64
	}{
		{50 * health.Scale, 165 * health.Scale, 18400000},
		{30 * health.Scale, 120 * health.Scale, 20800000},
		{0, 170 * health.Scale, 0},
		{60 * health.Scale, 0, 0},
	}
	for _, tc := range cases {
		if got := health.ComputeBMI(tc.weight, tc.height); got != tc.want {
			t.Fatalf("bmi(%d,%d) = %d, want %d", tc.weight, tc.height, got, tc.want)
		}
	}
}

func TestVisionAgeRules(t *testing.T) {
	engine := newEngine(t)
	three := subject("male", "2023-06-01", "2026-06-01")
	checkCases(t, engine, three, health.MetricVision, []levelCase{
		{"4.7", health.LevelNormal, health.DirectionNone},
		{"4.6", health.LevelAttention, health.DirectionLow},
		{"4.3", health.LevelRecheck, health.DirectionLow},
	})
	five := subject("male", "2021-06-01", "2026-06-01")
	checkCases(t, engine, five, health.MetricVision, []levelCase{
		{"4.9", health.LevelNormal, health.DirectionNone},
		{"4.6", health.LevelAttention, health.DirectionLow},
	})
	six := subject("male", "2020-06-01", "2026-06-01")
	checkCases(t, engine, six, health.MetricVision, []levelCase{
		{"5.0", health.LevelNormal, health.DirectionNone},
		{"4.9", health.LevelAttention, health.DirectionLow},
		{"4.6", health.LevelRecheck, health.DirectionLow},
	})
	two := subject("male", "2024-06-01", "2026-06-01")
	item := assessOne(t, engine, two, draft(health.MetricVision, "4.8"), health.History{})
	if item.Level != health.LevelUnjudged || item.UnjudgedReason != health.UnjudgedAgeNotApplicable {
		t.Fatalf("vision at 2 years = %s/%s", item.Level, item.UnjudgedReason)
	}
	noBirth := assessOne(t, engine, subject("male", "", "2026-06-01"), draft(health.MetricVision, "5.0"), health.History{})
	if noBirth.Level != health.LevelNormal {
		t.Fatalf("vision without birth date = %s/%s", noBirth.Level, noBirth.UnjudgedReason)
	}
}

func TestBloodGlucoseSubtypes(t *testing.T) {
	engine := newEngine(t)
	subj := subject("male", "", "2026-06-01")
	cases := []struct {
		value   string
		subtype string
		level   string
	}{
		{"6.5", "fasting", health.LevelAttention},
		{"7.0", "fasting", health.LevelRecheck},
		{"3.0", "fasting", health.LevelAttention},
		{"2.9", "fasting", health.LevelRecheck},
		{"3.9", "fasting", health.LevelNormal},
		{"7.8", "postprandial", health.LevelAttention},
		{"11.1", "postprandial", health.LevelRecheck},
	}
	for _, tc := range cases {
		item := assessOne(t, engine, subj, typedDraft(health.MetricBloodGlucose, tc.value, tc.subtype), health.History{})
		if item.Level != tc.level {
			t.Fatalf("glucose %s %s = %s, want %s", tc.value, tc.subtype, item.Level, tc.level)
		}
	}
	inherited := assessOne(t, engine, subj, typedDraft(health.MetricBloodGlucose, "7.8", ""), health.History{LastGlucoseSubtype: "postprandial"})
	if inherited.Level != health.LevelAttention {
		t.Fatalf("inherited subtype = %s", inherited.Level)
	}
	invalid := assessOne(t, engine, subj, typedDraft(health.MetricBloodGlucose, "4.8", "random"), health.History{})
	if invalid.ValueValid || len(invalid.FieldErrors) != 1 || invalid.FieldErrors[0].Field != "subtype" {
		t.Fatalf("invalid subtype = %+v", invalid)
	}
}

func TestBloodPressureAdult(t *testing.T) {
	engine := newEngine(t)
	adult := subject("male", "1996-06-01", "2026-06-01")
	cases := []struct {
		sbp, dbp  string
		level     string
		direction string
	}{
		{"118", "76", health.LevelNormal, health.DirectionNone},
		{"125", "75", health.LevelAttention, health.DirectionHigh},
		{"145", "85", health.LevelAttention, health.DirectionHigh},
		{"165", "95", health.LevelRecheck, health.DirectionHigh},
		{"85", "70", health.LevelAttention, health.DirectionLow},
		{"130", "95", health.LevelAttention, health.DirectionHigh},
	}
	for _, tc := range cases {
		item := assessOne(t, engine, adult, dualDraft(health.MetricBloodPressure, tc.sbp, tc.dbp), health.History{})
		if item.Level != tc.level || item.Direction != tc.direction {
			t.Fatalf("bp %s/%s = %s/%s, want %s/%s", tc.sbp, tc.dbp, item.Level, item.Direction, tc.level, tc.direction)
		}
		if len(item.ReferenceBands) != 2 || item.ReferenceBands[0].Max != "120" || item.ReferenceBands[1].Max != "80" {
			t.Fatalf("bp reference bands = %+v", item.ReferenceBands)
		}
	}
	invalid := assessOne(t, engine, adult, dualDraft(health.MetricBloodPressure, "70", "90"), health.History{})
	if invalid.ValueValid || invalid.FieldErrors[0].Field != "secondary" {
		t.Fatalf("invalid bp = %+v", invalid)
	}
}

func TestBloodPressureChild(t *testing.T) {
	engine := newEngine(t)
	three := subject("male", "2023-06-01", "2026-06-01")
	height := health.History{Height: &health.PreviousValue{Value: 95 * health.Scale, RecordDate: "2026-05-01"}}
	items := engine.AssessAll(three, []health.DraftValue{dualDraft(health.MetricBloodPressure, "99", "60")}, height, "小明")
	if items[0].Level != health.LevelAttention || items[0].Direction != health.DirectionHigh {
		t.Fatalf("child bp 99/60 = %s/%s", items[0].Level, items[0].Direction)
	}
	items = engine.AssessAll(three, []health.DraftValue{dualDraft(health.MetricBloodPressure, "108", "72")}, height, "小明")
	if items[0].Level != health.LevelRecheck {
		t.Fatalf("child bp 108/72 = %s", items[0].Level)
	}
	items = engine.AssessAll(three, []health.DraftValue{dualDraft(health.MetricBloodPressure, "85", "58")}, height, "小明")
	if items[0].Level != health.LevelAttention || items[0].Direction != health.DirectionLow {
		t.Fatalf("child bp 85/58 = %s/%s", items[0].Level, items[0].Direction)
	}
	extreme := assessOne(t, engine, three, dualDraft(health.MetricBloodPressure, "145", "70"), health.History{})
	if extreme.Level != health.LevelRecheck || extreme.Direction != health.DirectionHigh {
		t.Fatalf("child bp extreme without height = %s/%s", extreme.Level, extreme.Direction)
	}
	missingHeight := assessOne(t, engine, three, dualDraft(health.MetricBloodPressure, "110", "70"), health.History{})
	if missingHeight.UnjudgedReason != health.UnjudgedMissingHeight {
		t.Fatalf("child bp missing height = %s/%s", missingHeight.Level, missingHeight.UnjudgedReason)
	}
	noSex := assessOne(t, engine, subject("", "2023-06-01", "2026-06-01"), dualDraft(health.MetricBloodPressure, "110", "70"), health.History{})
	if noSex.UnjudgedReason != health.UnjudgedMissingSex {
		t.Fatalf("child bp missing sex = %s/%s", noSex.Level, noSex.UnjudgedReason)
	}
	seventeen := subject("male", "2009-06-01", "2026-06-01")
	tall := health.History{Height: &health.PreviousValue{Value: 182 * health.Scale, RecordDate: "2026-05-01"}}
	items = engine.AssessAll(seventeen, []health.DraftValue{dualDraft(health.MetricBloodPressure, "130", "80")}, tall, "小明")
	if items[0].Level != health.LevelAttention || items[0].Direction != health.DirectionHigh {
		t.Fatalf("child bp 17y = %s/%s", items[0].Level, items[0].Direction)
	}
	eighteen := assessOne(t, engine, subject("male", "2008-06-01", "2026-06-01"), dualDraft(health.MetricBloodPressure, "130", "85"), health.History{})
	if eighteen.Level != health.LevelAttention || eighteen.Direction != health.DirectionHigh {
		t.Fatalf("adult bp at 18y = %s/%s", eighteen.Level, eighteen.Direction)
	}
}

func TestBodyFatRules(t *testing.T) {
	engine := newEngine(t)
	child := subject("male", "2014-06-01", "2026-06-01")
	checkCases(t, engine, child, health.MetricBodyFat, []levelCase{
		{"9.9", health.LevelAttention, health.DirectionLow},
		{"10.0", health.LevelNormal, health.DirectionNone},
		{"25.0", health.LevelNormal, health.DirectionNone},
		{"25.1", health.LevelAttention, health.DirectionHigh},
	})
	item := assessOne(t, engine, child, draft(health.MetricBodyFat, "20.0"), health.History{})
	if len(item.ReferenceBands) != 0 {
		t.Fatalf("child body fat bands = %+v", item.ReferenceBands)
	}
	adult := subject("female", "1996-06-01", "2026-06-01")
	checkCases(t, engine, adult, health.MetricBodyFat, []levelCase{
		{"17.9", health.LevelAttention, health.DirectionLow},
		{"18.0", health.LevelNormal, health.DirectionNone},
		{"28.0", health.LevelAttention, health.DirectionHigh},
		{"32.0", health.LevelRecheck, health.DirectionHigh},
	})
	band := assessOne(t, engine, adult, draft(health.MetricBodyFat, "20.0"), health.History{})
	if len(band.ReferenceBands) != 1 || band.ReferenceBands[0].Min != "18.0" || band.ReferenceBands[0].Max != "28.0" {
		t.Fatalf("adult body fat bands = %+v", band.ReferenceBands)
	}
	noSex := assessOne(t, engine, subject("", "2014-06-01", "2026-06-01"), draft(health.MetricBodyFat, "20"), health.History{})
	if noSex.UnjudgedReason != health.UnjudgedMissingSex {
		t.Fatalf("child body fat without sex = %s/%s", noSex.Level, noSex.UnjudgedReason)
	}
}

func customMetricConfig(t *testing.T, params string) (*health.Engine, *health.Config) {
	t.Helper()
	return newEngineWithConfig(t, func(cfg *health.Config) *health.Config {
		clone := *cfg
		metric := health.Metric{
			ID: 101, Key: "custom_deadbeef", Scope: health.ScopeCustom, Name: "腰围", Unit: "cm",
			Decimals: 1, InputShape: health.InputShapeSingle, Enabled: true, SortOrder: 1,
			LowPrompt: "最近是不是吃多了？", HighPrompt: "注意一下腰围变化。",
		}
		clone.Metrics = append(append([]health.Metric{}, cfg.Metrics...), metric)
		if params != "" {
			rule := health.Rule{
				ID: 101, MetricID: 101, RuleType: health.RuleTypeSimpleRange, Sex: "any",
				DefaultParams: params, RangeText: "60–100",
			}
			clone.Rules = append(append([]health.Rule{}, cfg.Rules...), rule)
		}
		return &clone
	})
}

func TestCustomMetricRange(t *testing.T) {
	engine, _ := customMetricConfig(t, `{"bands":[{"level":"attention","direction":"low","max":60,"maxInclusive":false},{"level":"normal","direction":"none","min":60,"minInclusive":true,"max":100,"maxInclusive":true},{"level":"attention","direction":"high","min":100,"minInclusive":false}]}`)
	subj := subject("male", "1996-06-01", "2026-06-01")
	low := assessOne(t, engine, subj, draft("custom_deadbeef", "55"), health.History{})
	if low.Level != health.LevelAttention || low.Direction != health.DirectionLow {
		t.Fatalf("custom low = %s/%s", low.Level, low.Direction)
	}
	if !strings.Contains(low.Prompt, "最近是不是吃多了") {
		t.Fatalf("custom low prompt = %q", low.Prompt)
	}
	normal := assessOne(t, engine, subj, draft("custom_deadbeef", "80"), health.History{})
	if normal.Level != health.LevelNormal {
		t.Fatalf("custom normal = %s", normal.Level)
	}
	if len(normal.ReferenceBands) != 1 || normal.ReferenceBands[0].Min != "60.0" || normal.ReferenceBands[0].Max != "100.0" {
		t.Fatalf("custom bands = %+v", normal.ReferenceBands)
	}
	high := assessOne(t, engine, subj, draft("custom_deadbeef", "105"), health.History{})
	if high.Level != health.LevelAttention || !strings.Contains(high.Prompt, "注意一下腰围变化") {
		t.Fatalf("custom high = %s %q", high.Level, high.Prompt)
	}
	invalid := assessOne(t, engine, subj, draft("custom_deadbeef", "80.55"), health.History{})
	if invalid.ValueValid {
		t.Fatalf("custom decimals should fail: %+v", invalid)
	}
	empty, _ := customMetricConfig(t, "")
	noRule := assessOne(t, empty, subj, draft("custom_deadbeef", "80"), health.History{})
	if noRule.UnjudgedReason != health.UnjudgedNoRule {
		t.Fatalf("custom without range = %s/%s", noRule.Level, noRule.UnjudgedReason)
	}
}

func TestPromptConditions(t *testing.T) {
	engine := newEngine(t)
	sevenYears := subject("male", "2019-01-01", "2026-01-01")
	first := assessOne(t, engine, sevenYears, draft(health.MetricHeight, "120"), health.History{})
	if first.Level != health.LevelNormal || !strings.Contains(first.Prompt, "先记下来") {
		t.Fatalf("first prompt = %s %q", first.Level, first.Prompt)
	}
	withHistory := health.History{Previous: map[string]health.PreviousValue{
		health.MetricHeight: {Value: 118 * health.Scale, RecordDate: "2025-12-01"},
	}}
	grown := assessOne(t, engine, sevenYears, draft(health.MetricHeight, "120"), withHistory)
	if !strings.Contains(grown.Prompt, "比上次多了 2.0") {
		t.Fatalf("height diff prompt = %q", grown.Prompt)
	}
	lowThenLow := health.History{Previous: map[string]health.PreviousValue{
		health.MetricHeight: {Value: 113 * health.Scale, RecordDate: "2025-12-01"},
	}}
	consecutive := assessOne(t, engine, sevenYears, draft(health.MetricHeight, "113.2"), lowThenLow)
	if consecutive.Level != health.LevelAttention || !strings.Contains(consecutive.Prompt, "上次也偏低") {
		t.Fatalf("consecutive prompt = %s %q", consecutive.Level, consecutive.Prompt)
	}
	improved := assessOne(t, engine, sevenYears, draft(health.MetricHeight, "120"), lowThenLow)
	if improved.Level != health.LevelNormal || !strings.Contains(improved.Prompt, "回到正常范围") {
		t.Fatalf("improved prompt = %s %q", improved.Level, improved.Prompt)
	}
	adult := subject("male", "1996-06-01", "2026-06-01")
	recheck := assessOne(t, engine, adult, draft(health.MetricBodyFat, "30"), health.History{})
	if recheck.Level != health.LevelRecheck || !strings.Contains(recheck.Prompt, "第一次记") {
		t.Fatalf("first abnormal prompt = %s %q", recheck.Level, recheck.Prompt)
	}
}

func TestProfileGaps(t *testing.T) {
	engine := newEngine(t)
	noBirth := subject("male", "", "2026-06-01")
	cases := []struct {
		key      string
		draft    health.DraftValue
		reason   string
		expected string
	}{
		{health.MetricWeight, draft(health.MetricWeight, "50"), health.UnjudgedMissingProfile, health.LevelUnjudged},
		{health.MetricBodyFat, draft(health.MetricBodyFat, "20"), health.UnjudgedMissingProfile, health.LevelUnjudged},
		{health.MetricBloodGlucose, draft(health.MetricBloodGlucose, "4.8"), "", health.LevelNormal},
	}
	for _, tc := range cases {
		item := assessOne(t, engine, noBirth, tc.draft, health.History{})
		if item.Level != tc.expected || item.UnjudgedReason != tc.reason {
			t.Fatalf("%s without birth = %s/%s, want %s/%s", tc.key, item.Level, item.UnjudgedReason, tc.expected, tc.reason)
		}
	}
	noSex := subject("", "2014-06-01", "2026-06-01")
	vision := assessOne(t, engine, noSex, draft(health.MetricVision, "5.0"), health.History{})
	if vision.Level != health.LevelNormal {
		t.Fatalf("vision without sex = %s/%s", vision.Level, vision.UnjudgedReason)
	}
}

func TestRuleParamsValidation(t *testing.T) {
	bad := []string{
		`{"bands":[{"level":"unknown","direction":"low"}]}`,
		`{"bands":[{"level":"attention","direction":"none"}]}`,
		`{"bands":[{"level":"attention","direction":"low","min":10,"max":5}]}`,
		`{"unjudgedReason":"whatever"}`,
		`not-json`,
	}
	for _, raw := range bad {
		if _, err := health.ParseRuleParams(health.MetricVision, health.RuleTypeSimpleRange, raw); err == nil {
			t.Fatalf("params %s should fail", raw)
		}
	}
	params, err := health.ParseRuleParams(health.MetricVision, health.RuleTypeSimpleRange, `{"bands":[]}`)
	if err != nil {
		t.Fatalf("parse empty bands: %v", err)
	}
	if _, hasMin, _, hasMax := params.NormalRange(); hasMin || hasMax {
		t.Fatal("empty bands should have no normal range")
	}
	if _, err := newEngineFromBrokenRule(t); err == nil {
		t.Fatal("engine should reject broken rule params")
	}
}

func newEngineFromBrokenRule(t *testing.T) (*health.Engine, error) {
	t.Helper()
	standards, err := health.LoadStandards()
	if err != nil {
		t.Fatalf("load standards: %v", err)
	}
	cfg := &health.Config{
		Metrics: []health.Metric{{ID: 1, Key: health.MetricVision, Scope: health.ScopeBuiltin, Name: "视力", Decimals: 1, InputShape: health.InputShapeSingle, Enabled: true}},
		Rules: []health.Rule{{
			ID: 1, MetricID: 1, RuleType: health.RuleTypeSimpleRange, Sex: "any",
			DefaultParams: `{"bands":[{"level":"bad","direction":"low"}]}`,
		}},
	}
	return health.NewEngine(cfg, standards)
}

func TestAssessmentJSONShape(t *testing.T) {
	engine := newEngine(t)
	items := engine.AssessAll(subject("male", "2019-01-01", "2026-01-01"), []health.DraftValue{draft(health.MetricHeight, "120")}, health.History{}, "小明")
	raw, err := json.Marshal(items[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	body := string(raw)
	if !strings.Contains(body, `"fieldErrors":[]`) {
		t.Fatalf("fieldErrors should be empty array: %s", body)
	}
	if !strings.Contains(body, `"bmi":null`) {
		t.Fatalf("bmi should be null: %s", body)
	}
}
