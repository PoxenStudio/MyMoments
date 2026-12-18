package health

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 未判定原因，与接口协议一致。
const (
	UnjudgedMissingProfile      = "missing_profile"
	UnjudgedMissingSex          = "missing_sex"
	UnjudgedMissingHeight       = "missing_height"
	UnjudgedAgeNotApplicable    = "age_not_applicable"
	UnjudgedStandardUnavailable = "standard_unavailable"
	UnjudgedNoRule              = "no_rule"
	UnjudgedInvalid             = "invalid"
	UnjudgedNoData              = "no_data"
)

// FieldIssue 是单字段输入错误，不阻断整次请求。
type FieldIssue struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// Subject 是判定对象在记录日期的资料。
type Subject struct {
	Sex        string
	BirthDate  string
	RecordDate string
	Location   *time.Location
}

// DraftValue 是待判定的一次指标填写值。
type DraftValue struct {
	MetricKey string `json:"metricKey"`
	Value     string `json:"value"`
	Secondary string `json:"secondary"`
	Subtype   string `json:"subtype"`
}

// PreviousValue 是同一指标更早的一条记录值。
type PreviousValue struct {
	Value      int64
	Secondary  *int64
	Subtype    string
	RecordDate string
}

// History 是判定所需的历史上下文。
type History struct {
	Previous           map[string]PreviousValue
	Height             *PreviousValue
	LastGlucoseSubtype string
}

// ReferenceBand 是图表参考带。
type ReferenceBand struct {
	Series string `json:"series"`
	Min    string `json:"min,omitempty"`
	Max    string `json:"max,omitempty"`
	Label  string `json:"label"`
}

// Assessment 是单个指标的判定结果。
type Assessment struct {
	MetricKey      string          `json:"metricKey"`
	ValueValid     bool            `json:"valueValid"`
	FieldErrors    []FieldIssue    `json:"fieldErrors"`
	Level          string          `json:"level"`
	Direction      string          `json:"direction"`
	UnjudgedReason string          `json:"unjudgedReason,omitempty"`
	RangeText      string          `json:"rangeText"`
	Prompt         string          `json:"prompt"`
	BMI            *string         `json:"bmi"`
	BMILevel       *string         `json:"bmiLevel"`
	UsedHeightDate *string         `json:"usedHeightDate"`
	ReferenceBands []ReferenceBand `json:"referenceBands,omitempty"`
}

// Engine 是绑定配置快照与只读标准表的判定引擎。
type Engine struct {
	Config    *Config
	Standards *Standards
	prompts   *promptSet
}

// NewEngine 校验配置参数并构造判定引擎。
func NewEngine(cfg *Config, standards *Standards) (*Engine, error) {
	if cfg == nil || standards == nil {
		return nil, errors.New("health engine requires config and standards")
	}
	prompts, err := loadPrompts()
	if err != nil {
		return nil, err
	}
	for _, rule := range cfg.Rules {
		metric, ok := cfg.MetricByID(rule.MetricID)
		if !ok {
			return nil, fmt.Errorf("health rule %d references unknown metric %d", rule.ID, rule.MetricID)
		}
		if _, err := ParseRuleParams(metric.Key, rule.RuleType, rule.Params()); err != nil {
			return nil, err
		}
	}
	return &Engine{Config: cfg, Standards: standards, prompts: prompts}, nil
}

// Version 返回当前配置版本标识。
func (e *Engine) Version() string {
	return e.Config.Version(e.Standards.Manifest.Version)
}

type evalResult struct {
	Level          string
	Direction      string
	Reason         string
	RangeText      string
	ValueText      string
	BMI            int64
	HasBMI         bool
	BMILevel       string
	UsedHeightDate string
	Bands          []ReferenceBand
}

type ruleMatch struct {
	rule   Rule
	found  bool
	reason string
}

// AssessAll 对草稿中的已填指标逐项判定，未出现的指标不返回。
func (e *Engine) AssessAll(subject Subject, drafts []DraftValue, history History, memberName string) []Assessment {
	age, ageKnown := ageOf(subject)
	months, monthsKnown := monthsOf(subject)
	draftHeight, draftHeightOK := e.draftHeight(drafts, age, ageKnown)
	out := make([]Assessment, 0, len(drafts))
	for _, draft := range drafts {
		metric, ok := e.Config.MetricByKey(draft.MetricKey)
		if !ok || !metric.Enabled {
			continue
		}
		out = append(out, e.assessMetric(subject, metric, draft, age, ageKnown, months, monthsKnown, draftHeight, draftHeightOK, history, memberName))
	}
	return out
}

func (e *Engine) assessMetric(subject Subject, metric Metric, draft DraftValue, age int, ageKnown bool, months int, monthsKnown bool, draftHeight int64, draftHeightOK bool, history History, memberName string) Assessment {
	parsed, issues := validateDraftValue(metric, draft, age, ageKnown, history.LastGlucoseSubtype)
	match := e.matchRule(metric, subject, effectiveAge(age, ageKnown), parsed.Subtype)
	assessment := Assessment{
		MetricKey:   metric.Key,
		ValueValid:  len(issues) == 0,
		FieldErrors: issues,
		Level:       LevelUnjudged,
		Direction:   DirectionNone,
		RangeText:   match.rule.RangeText,
	}
	if len(issues) > 0 {
		assessment.UnjudgedReason = UnjudgedInvalid
		return assessment
	}
	if !ageKnown && needsAge(metric.Key) {
		assessment.UnjudgedReason = UnjudgedMissingProfile
		return assessment
	}
	if !match.found {
		assessment.UnjudgedReason = match.reason
		if assessment.UnjudgedReason == "" {
			assessment.UnjudgedReason = UnjudgedNoRule
		}
		return assessment
	}
	result := e.evaluate(metric, match.rule, subject, parsed, age, ageKnown, months, monthsKnown, draftHeight, draftHeightOK, history)
	assessment.Level = result.Level
	assessment.Direction = result.Direction
	assessment.UnjudgedReason = result.Reason
	assessment.RangeText = result.RangeText
	assessment.ReferenceBands = result.Bands
	e.applyBMI(&assessment, result)
	if result.Level == LevelUnjudged {
		return assessment
	}
	condition := e.trendCondition(subject, metric, result, history)
	assessment.Prompt = e.buildPrompt(metric, age, ageKnown, parsed, result, condition, history, memberName)
	return assessment
}

func (e *Engine) applyBMI(assessment *Assessment, result evalResult) {
	if !result.HasBMI {
		return
	}
	bmi := FormatDecimal(result.BMI, 1)
	assessment.BMI = &bmi
	if result.BMILevel != "" {
		level := result.BMILevel
		assessment.BMILevel = &level
	}
	if result.UsedHeightDate != "" {
		date := result.UsedHeightDate
		assessment.UsedHeightDate = &date
	}
}

func (e *Engine) draftHeight(drafts []DraftValue, age int, ageKnown bool) (int64, bool) {
	metric, ok := e.Config.MetricByKey(MetricHeight)
	if !ok {
		return 0, false
	}
	for _, draft := range drafts {
		if draft.MetricKey != MetricHeight {
			continue
		}
		parsed, issues := validateDraftValue(metric, draft, age, ageKnown, "")
		if len(issues) > 0 {
			return 0, false
		}
		return parsed.Primary, true
	}
	return 0, false
}

func (e *Engine) matchRule(metric Metric, subject Subject, age int, subtype string) ruleMatch {
	candidates := e.Config.RulesFor(metric.ID)
	filteredBySex := false
	list := make([]Rule, 0, len(candidates))
	for _, rule := range candidates {
		if rule.AgeMin != nil && age < *rule.AgeMin {
			continue
		}
		if rule.AgeMax != nil && age > *rule.AgeMax {
			continue
		}
		if rule.Subtype != nil && *rule.Subtype != subtype {
			continue
		}
		if rule.Sex != "any" && rule.Sex != subject.Sex {
			if subject.Sex == "" {
				filteredBySex = true
			}
			continue
		}
		list = append(list, rule)
	}
	if len(list) == 0 {
		if filteredBySex {
			return ruleMatch{reason: UnjudgedMissingSex}
		}
		return ruleMatch{reason: UnjudgedNoRule}
	}
	sort.SliceStable(list, func(i, j int) bool { return ruleMoreSpecific(list[i], list[j]) })
	return ruleMatch{rule: list[0], found: true}
}

func ruleMoreSpecific(a, b Rule) bool {
	if (a.Sex != "any") != (b.Sex != "any") {
		return a.Sex != "any"
	}
	if (a.Subtype != nil) != (b.Subtype != nil) {
		return a.Subtype != nil
	}
	if span(a) != span(b) {
		return span(a) < span(b)
	}
	if minAge(a) != minAge(b) {
		return minAge(a) > minAge(b)
	}
	return maxAge(a) < maxAge(b)
}

func span(rule Rule) int {
	return maxAge(rule) - minAge(rule)
}

func minAge(rule Rule) int {
	if rule.AgeMin == nil {
		return 0
	}
	return *rule.AgeMin
}

func maxAge(rule Rule) int {
	if rule.AgeMax == nil {
		return 999
	}
	return *rule.AgeMax
}

func (e *Engine) evaluate(metric Metric, rule Rule, subject Subject, parsed parsedValue, age int, ageKnown bool, months int, monthsKnown bool, draftHeight int64, draftHeightOK bool, history History) evalResult {
	params, err := ParseRuleParams(metric.Key, rule.RuleType, rule.Params())
	if err != nil {
		return evalResult{Level: LevelUnjudged, Direction: DirectionNone, Reason: UnjudgedStandardUnavailable, RangeText: rule.RangeText}
	}
	base := evalResult{RangeText: rule.RangeText, ValueText: FormatMetricValue(metric, parsed.Primary, parsed.Secondary)}
	switch rule.RuleType {
	case RuleTypeSimpleRange:
		return e.evalSimpleRange(metric, params, parsed, age, ageKnown, base)
	case RuleTypeTypedCondition:
		return e.evalSimpleRange(metric, params, parsed, age, ageKnown, base)
	case RuleTypeDerivedBMI:
		return e.evalDerivedBMI(params, subject, parsed, months, monthsKnown, draftHeight, draftHeightOK, history, base)
	case RuleTypePercentileLookup:
		return e.evalPercentile(params, subject, parsed, months, monthsKnown, base)
	case RuleTypeBloodPressure:
		return e.evalBloodPressure(params, subject, parsed, age, draftHeight, draftHeightOK, history, base)
	}
	return unjudged(base, UnjudgedNoRule)
}

func unjudged(base evalResult, reason string) evalResult {
	base.Level = LevelUnjudged
	base.Direction = DirectionNone
	base.Reason = reason
	return base
}

func (e *Engine) evalSimpleRange(metric Metric, params *RuleParams, parsed parsedValue, age int, ageKnown bool, base evalResult) evalResult {
	if len(params.Bands) == 0 {
		reason := params.UnjudgedReason
		if reason == "" {
			reason = UnjudgedNoRule
		}
		return unjudged(base, reason)
	}
	for _, band := range params.Bands {
		if band.matchesValue(parsed.Primary) {
			base.Level = band.Level
			base.Direction = band.Direction
			base.Bands = simpleReferenceBands(metric, parsed.Subtype, params, age, ageKnown)
			return base
		}
	}
	return unjudged(base, UnjudgedNoRule)
}

func simpleReferenceBands(metric Metric, subtype string, params *RuleParams, age int, ageKnown bool) []ReferenceBand {
	if metric.Key == MetricBodyFat && ageKnown && age <= 18 {
		return nil
	}
	for _, band := range params.Bands {
		if band.Level != LevelNormal || (band.Min == nil && band.Max == nil) {
			continue
		}
		ref := ReferenceBand{Series: "primary", Label: "正常"}
		if metric.Key == MetricBloodGlucose && subtype != "" {
			ref.Series = subtype
		}
		if band.Min != nil {
			ref.Min = FormatDecimal(int64(*band.Min), metric.Decimals)
		}
		if band.Max != nil {
			ref.Max = FormatDecimal(int64(*band.Max), metric.Decimals)
		}
		return []ReferenceBand{ref}
	}
	return nil
}

func (e *Engine) evalDerivedBMI(params *RuleParams, subject Subject, parsed parsedValue, months int, monthsKnown bool, draftHeight int64, draftHeightOK bool, history History, base evalResult) evalResult {
	if !monthsKnown {
		return unjudged(base, UnjudgedMissingProfile)
	}
	height, heightDate, ok := e.heightFor(draftHeight, draftHeightOK, subject.RecordDate, history)
	if !ok {
		return unjudged(base, UnjudgedMissingHeight)
	}
	bmi := ComputeBMI(parsed.Primary, height)
	base.BMI = bmi
	base.HasBMI = true
	base.UsedHeightDate = heightDate
	if params.Lookup != nil {
		if subject.Sex == "" {
			return unjudged(base, UnjudgedMissingSex)
		}
		row, found := e.Standards.LookupBMI(subject.Sex, months)
		if !found {
			return unjudged(base, UnjudgedStandardUnavailable)
		}
		base.Level, base.Direction = classifyBMI(bmi, row)
		base.BMILevel = base.Level
		return base
	}
	for _, band := range params.Bands {
		if band.matchesValue(bmi) {
			base.Level = band.Level
			base.Direction = band.Direction
			base.BMILevel = band.Level
			return base
		}
	}
	return unjudged(base, UnjudgedNoRule)
}

func classifyBMI(bmi int64, row BMIRow) (string, string) {
	underweight, _ := ParseDecimal(row.UnderweightBelow, 1)
	overweight, _ := ParseDecimal(row.OverweightMin, 1)
	obesity, _ := ParseDecimal(row.ObesityMin, 1)
	switch {
	case bmi < underweight:
		return LevelAttention, DirectionLow
	case bmi < overweight:
		return LevelNormal, DirectionNone
	case bmi < obesity:
		return LevelAttention, DirectionHigh
	default:
		return LevelRecheck, DirectionHigh
	}
}

func (e *Engine) evalPercentile(params *RuleParams, subject Subject, parsed parsedValue, months int, monthsKnown bool, base evalResult) evalResult {
	if params.LookupTable() != "height_for_age" {
		return unjudged(base, UnjudgedStandardUnavailable)
	}
	if subject.Sex == "" {
		return unjudged(base, UnjudgedMissingSex)
	}
	if !monthsKnown {
		return unjudged(base, UnjudgedMissingProfile)
	}
	row, ok := e.Standards.LookupHeight(subject.Sex, months)
	if !ok {
		return unjudged(base, UnjudgedStandardUnavailable)
	}
	low, lowErr := ParseDecimal(row.LowThreshold, 2)
	high, highErr := ParseDecimal(row.HighThreshold, 2)
	if lowErr != nil || highErr != nil {
		return unjudged(base, UnjudgedStandardUnavailable)
	}
	switch {
	case parsed.Primary < low:
		base.Level, base.Direction = LevelAttention, DirectionLow
	case parsed.Primary <= high:
		base.Level, base.Direction = LevelNormal, DirectionNone
	default:
		base.Level, base.Direction = LevelNormal, DirectionHigh
	}
	return base
}

func (e *Engine) evalBloodPressure(params *RuleParams, subject Subject, parsed parsedValue, age int, draftHeight int64, draftHeightOK bool, history History, base evalResult) evalResult {
	if parsed.Secondary == nil {
		return unjudged(base, UnjudgedInvalid)
	}
	if params.LookupTable() != "" {
		return e.evalChildBloodPressure(params, subject, parsed, age, draftHeight, draftHeightOK, history, base)
	}
	if len(params.Bands) == 0 {
		reason := params.UnjudgedReason
		if reason == "" {
			reason = UnjudgedNoRule
		}
		return unjudged(base, reason)
	}
	for _, band := range params.Bands {
		if band.matchesBloodPressure(parsed.Primary, *parsed.Secondary) {
			base.Level = band.Level
			base.Direction = band.Direction
			base.Bands = adultBloodPressureBands(params)
			return base
		}
	}
	return unjudged(base, UnjudgedNoRule)
}

func (e *Engine) evalChildBloodPressure(params *RuleParams, subject Subject, parsed parsedValue, age int, draftHeight int64, draftHeightOK bool, history History, base evalResult) evalResult {
	extremeHit := false
	if params.Extreme != nil {
		if params.Extreme.SBP != nil && parsed.Primary >= int64(*params.Extreme.SBP) {
			extremeHit = true
		}
		if params.Extreme.DBP != nil && *parsed.Secondary >= int64(*params.Extreme.DBP) {
			extremeHit = true
		}
	}
	height, _, heightOK := e.heightFor(draftHeight, draftHeightOK, subject.RecordDate, history)
	if subject.Sex == "" || !heightOK {
		if extremeHit {
			base.Level, base.Direction = LevelRecheck, DirectionHigh
			return base
		}
		if subject.Sex == "" {
			return unjudged(base, UnjudgedMissingSex)
		}
		return unjudged(base, UnjudgedMissingHeight)
	}
	row, ok := e.Standards.LookupBloodPressure(subject.Sex, age, int(RoundHalfUpTo(height, 0)/Scale))
	if !ok {
		return unjudged(base, UnjudgedStandardUnavailable)
	}
	sbpLevel, sbpDirection := classifyChildPressure(parsed.Primary, row.SBP, 90)
	dbpLevel, dbpDirection := classifyChildPressure(*parsed.Secondary, row.DBP, 60)
	base.Level, base.Direction = worsePressure(sbpLevel, sbpDirection, dbpLevel, dbpDirection)
	if extremeHit {
		base.Level, base.Direction = LevelRecheck, DirectionHigh
	}
	return base
}

func classifyChildPressure(value int64, vals BPVals, lowThreshold int64) (string, string) {
	p90, _ := ParseDecimal(vals.P90, 0)
	p95, _ := ParseDecimal(vals.P95, 0)
	p99, _ := ParseDecimal(vals.P99, 0)
	switch {
	case value >= p99:
		return LevelRecheck, DirectionHigh
	case value >= p95:
		return LevelAttention, DirectionHigh
	case value >= p90:
		return LevelAttention, DirectionHigh
	case value < lowThreshold*Scale:
		return LevelAttention, DirectionLow
	default:
		return LevelNormal, DirectionNone
	}
}

func pressureRank(level string) int {
	switch level {
	case LevelRecheck:
		return 2
	case LevelAttention:
		return 1
	}
	return 0
}

func worsePressure(sbpLevel, sbpDirection, dbpLevel, dbpDirection string) (string, string) {
	if pressureRank(dbpLevel) > pressureRank(sbpLevel) {
		return dbpLevel, dbpDirection
	}
	if pressureRank(sbpLevel) > pressureRank(dbpLevel) {
		return sbpLevel, sbpDirection
	}
	if sbpDirection == DirectionHigh || dbpDirection == DirectionHigh {
		if sbpDirection != DirectionNone {
			return sbpLevel, sbpDirection
		}
		return dbpLevel, dbpDirection
	}
	return sbpLevel, sbpDirection
}

func adultBloodPressureBands(params *RuleParams) []ReferenceBand {
	sbpMin, sbpMax := pressureNormalLimits(params, "sbp")
	dbpMin, dbpMax := pressureNormalLimits(params, "dbp")
	if sbpMin == nil && sbpMax == nil && dbpMin == nil && dbpMax == nil {
		return nil
	}
	return []ReferenceBand{
		pressureBand("primary", sbpMin, sbpMax),
		pressureBand("secondary", dbpMin, dbpMax),
	}
}

func pressureBand(series string, min, max *int64) ReferenceBand {
	band := ReferenceBand{Series: series, Label: "正常"}
	if min != nil {
		band.Min = FormatDecimal(*min, 0)
	}
	if max != nil {
		band.Max = FormatDecimal(*max, 0)
	}
	return band
}

func pressureNormalLimits(params *RuleParams, field string) (*int64, *int64) {
	var upper *int64
	var lower *int64
	for _, band := range params.Bands {
		for _, condition := range band.Conditions {
			if condition.Field != field {
				continue
			}
			if band.Direction == DirectionHigh && condition.Min != nil {
				value := int64(*condition.Min)
				if upper == nil || value < *upper {
					upper = &value
				}
			}
			if band.Direction == DirectionLow && condition.Max != nil {
				value := int64(*condition.Max)
				if lower == nil || value > *lower {
					lower = &value
				}
			}
		}
	}
	return lower, upper
}

func (e *Engine) heightFor(draft int64, draftOK bool, recordDate string, history History) (int64, string, bool) {
	if draftOK {
		return draft, recordDate, true
	}
	if history.Height != nil && history.Height.Value > 0 {
		return history.Height.Value, history.Height.RecordDate, true
	}
	return 0, "", false
}

func (e *Engine) trendCondition(subject Subject, metric Metric, result evalResult, history History) string {
	previous, ok := history.Previous[metric.Key]
	if !ok || previous.Value <= 0 {
		return "first"
	}
	previousLevel, previousDirection := e.previousLevel(subject, metric, previous, history)
	if result.Level == LevelNormal {
		if previousLevel != LevelNormal && previousLevel != LevelUnjudged {
			return "improved"
		}
		return "normal"
	}
	if previousLevel != LevelNormal && previousLevel != LevelUnjudged && previousDirection == result.Direction {
		return "consecutive"
	}
	return "normal"
}

func (e *Engine) previousLevel(subject Subject, metric Metric, previous PreviousValue, history History) (string, string) {
	previousSubject := subject
	previousSubject.RecordDate = previous.RecordDate
	age, ageKnown := ageOf(previousSubject)
	months, monthsKnown := monthsOf(previousSubject)
	if !ageKnown && needsAge(metric.Key) {
		return LevelUnjudged, DirectionNone
	}
	parsed := parsedValue{Primary: previous.Value, Secondary: previous.Secondary, Subtype: previous.Subtype}
	match := e.matchRule(metric, previousSubject, effectiveAge(age, ageKnown), parsed.Subtype)
	if !match.found {
		return LevelUnjudged, DirectionNone
	}
	var height int64
	var heightOK bool
	if history.Height != nil {
		height, heightOK = history.Height.Value, true
	}
	result := e.evaluate(metric, match.rule, previousSubject, parsed, age, ageKnown, months, monthsKnown, height, heightOK, History{})
	return result.Level, result.Direction
}

func (e *Engine) buildPrompt(metric Metric, age int, ageKnown bool, parsed parsedValue, result evalResult, condition string, history History, memberName string) string {
	group := AgeGroupGeneral
	if ageKnown {
		group = AgeGroup(age)
	}
	vars := map[string]string{
		"name":   memberName,
		"metric": metric.Name,
		"value":  result.ValueText,
		"unit":   metric.Unit,
		"range":  result.RangeText,
		"age":    strconv.Itoa(age),
	}
	if previous, ok := history.Previous[metric.Key]; ok {
		vars["prev"] = FormatMetricValue(metric, previous.Value, previous.Secondary)
		diff := parsed.Primary - previous.Value
		if diff < 0 {
			diff = -diff
		}
		vars["diff"] = FormatDecimal(diff, metric.Decimals)
	}
	return e.prompts.build(promptContext{
		Metric:    metric,
		AgeGroup:  group,
		Level:     result.Level,
		Direction: result.Direction,
		Condition: condition,
		Vars:      vars,
	})
}

func ageOf(subject Subject) (int, bool) {
	if strings.TrimSpace(subject.BirthDate) == "" || strings.TrimSpace(subject.RecordDate) == "" {
		return 0, false
	}
	age, err := AgeAt(subject.BirthDate, subject.RecordDate, subject.Location)
	if err != nil {
		return 0, false
	}
	return age, true
}

func monthsOf(subject Subject) (int, bool) {
	if strings.TrimSpace(subject.BirthDate) == "" || strings.TrimSpace(subject.RecordDate) == "" {
		return 0, false
	}
	months, err := MonthsAt(subject.BirthDate, subject.RecordDate, subject.Location)
	if err != nil {
		return 0, false
	}
	return months, true
}

func needsAge(metricKey string) bool {
	switch metricKey {
	case MetricHeight, MetricWeight, MetricBodyFat:
		return true
	}
	return false
}

func effectiveAge(age int, ageKnown bool) int {
	if ageKnown {
		return age
	}
	return adultReferenceAge
}
