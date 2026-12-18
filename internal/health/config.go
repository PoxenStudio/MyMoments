package health

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 内置指标键，与 health_metrics.metric_key 种子一致。
const (
	MetricHeight        = "height"
	MetricWeight        = "weight"
	MetricVision        = "vision"
	MetricBloodPressure = "blood_pressure"
	MetricBloodGlucose  = "blood_glucose"
	MetricBodyFat       = "body_fat"
)

// 规则类型，与 health_standard_rules.rule_type 一致。
const (
	RuleTypeSimpleRange      = "simple_range"
	RuleTypeDerivedBMI       = "derived_bmi"
	RuleTypeBloodPressure    = "blood_pressure"
	RuleTypeTypedCondition   = "typed_condition"
	RuleTypePercentileLookup = "percentile_lookup"
)

// 指标来源与输入形态。
const (
	ScopeBuiltin          = "builtin"
	ScopeCustom           = "custom"
	InputShapeSingle      = "single"
	InputShapeDual        = "dual"
	InputShapeTypedSingle = "typed_single"
)

// Subtype 是带测量条件指标的选项，例如血糖的空腹与餐后。
type Subtype struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Metric 是健康指标定义。
type Metric struct {
	ID         int64
	Key        string
	Scope      string
	Name       string
	Unit       string
	Decimals   int
	InputShape string
	Subtypes   []Subtype
	IsCore     bool
	Enabled    bool
	SortOrder  int
	LowPrompt  string
	HighPrompt string
	CreatedAt  int64
	UpdatedAt  int64
}

// Rule 是一条判定规则，家庭覆盖保存在 OverrideParams。
type Rule struct {
	ID             int64
	MetricID       int64
	RuleType       string
	AgeMin         *int
	AgeMax         *int
	Sex            string
	Subtype        *string
	DefaultParams  string
	OverrideParams *string
	RangeText      string
	SourceNote     string
	Editable       bool
	UpdatedAt      int64
}

// Params 返回生效参数，有家庭覆盖时优先覆盖值。
func (r Rule) Params() string {
	if r.OverrideParams != nil && strings.TrimSpace(*r.OverrideParams) != "" {
		return *r.OverrideParams
	}
	return r.DefaultParams
}

// HasOverride 表示该规则存在家庭覆盖参数。
func (r Rule) HasOverride() bool {
	return r.OverrideParams != nil && strings.TrimSpace(*r.OverrideParams) != ""
}

// Priority 是一个年龄分组的指标顺序配置。
type Priority struct {
	Group               string
	OrderedKeys         []string
	DefaultOrder        []string
	PrimaryCount        int
	DefaultPrimaryCount int
	UpdatedAt           int64
}

// Config 是数据库中的配置快照，按 revision 缓存。
type Config struct {
	Revision   int64
	Metrics    []Metric
	Rules      []Rule
	Priorities []Priority
}

// Version 组合配置、标准表与话术版本，供前端缓存失效判断。
func (c *Config) Version(standardsVersion string) string {
	return fmt.Sprintf("%d:%s:%s", c.Revision, standardsVersion, PromptVersion)
}

// MetricByKey 按键取指标定义。
func (c *Config) MetricByKey(key string) (Metric, bool) {
	for _, m := range c.Metrics {
		if m.Key == key {
			return m, true
		}
	}
	return Metric{}, false
}

// MetricByID 按 ID 取指标定义。
func (c *Config) MetricByID(id int64) (Metric, bool) {
	for _, m := range c.Metrics {
		if m.ID == id {
			return m, true
		}
	}
	return Metric{}, false
}

// MetricsInOrder 返回按内置优先、自定义按排序的指标列表。
func (c *Config) MetricsInOrder() []Metric {
	out := make([]Metric, len(c.Metrics))
	copy(out, c.Metrics)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && metricAfter(out[j-1], out[j]); j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

func metricAfter(a, b Metric) bool {
	if (a.Scope == ScopeCustom) != (b.Scope == ScopeCustom) {
		return a.Scope == ScopeCustom
	}
	if a.SortOrder != b.SortOrder {
		return a.SortOrder > b.SortOrder
	}
	return a.ID > b.ID
}

// EnabledMetrics 返回启用的指标，内置在前。
func (c *Config) EnabledMetrics() []Metric {
	out := make([]Metric, 0, len(c.Metrics))
	for _, m := range c.MetricsInOrder() {
		if m.Enabled {
			out = append(out, m)
		}
	}
	return out
}

// CustomMetrics 返回全部自定义指标，含停用项。
func (c *Config) CustomMetrics() []Metric {
	out := make([]Metric, 0)
	for _, m := range c.MetricsInOrder() {
		if m.Scope == ScopeCustom {
			out = append(out, m)
		}
	}
	return out
}

// RulesFor 返回某指标的全部规则。
func (c *Config) RulesFor(metricID int64) []Rule {
	out := make([]Rule, 0)
	for _, r := range c.Rules {
		if r.MetricID == metricID {
			out = append(out, r)
		}
	}
	return out
}

// PriorityFor 按分组键取优先级配置。
func (c *Config) PriorityFor(group string) (Priority, bool) {
	for _, p := range c.Priorities {
		if p.Group == group {
			return p, true
		}
	}
	return Priority{}, false
}

// OrderedKeys 返回分组顺序，缺失分组回退 general。
func (c *Config) OrderedKeys(group string) ([]string, int) {
	p, ok := c.PriorityFor(group)
	if !ok {
		p, ok = c.PriorityFor(AgeGroupGeneral)
	}
	if !ok {
		return nil, 0
	}
	return p.OrderedKeys, p.PrimaryCount
}

type scaledValue int64

func (v *scaledValue) UnmarshalJSON(b []byte) error {
	raw := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if raw == "" || raw == "null" {
		return nil
	}
	n, err := ParseDecimal(raw, 6)
	if err != nil {
		return err
	}
	*v = scaledValue(n)
	return nil
}

// Condition 是血压组合规则中的单侧阈值条件。
type Condition struct {
	Field        string       `json:"field"`
	Min          *scaledValue `json:"min"`
	Max          *scaledValue `json:"max"`
	MinInclusive *bool        `json:"minInclusive"`
	MaxInclusive *bool        `json:"maxInclusive"`
}

// Band 是一个判定档，可为简单区间或血压组合条件。
type Band struct {
	Level        string       `json:"level"`
	Direction    string       `json:"direction"`
	Min          *scaledValue `json:"min"`
	Max          *scaledValue `json:"max"`
	MinInclusive *bool        `json:"minInclusive"`
	MaxInclusive *bool        `json:"maxInclusive"`
	Match        string       `json:"match"`
	Conditions   []Condition  `json:"conditions"`
}

// Lookup 是查表参数。
type Lookup struct {
	TableKey string   `json:"tableKey"`
	Match    []string `json:"match"`
}

// Extreme 是查表不可用时的绝对极端值阈值。
type Extreme struct {
	SBP *scaledValue `json:"sbp"`
	DBP *scaledValue `json:"dbp"`
}

// RuleParams 是规则参数。
type RuleParams struct {
	Bands          []Band   `json:"bands"`
	UnjudgedReason string   `json:"unjudgedReason"`
	Table          string   `json:"tableKey"`
	Lookup         *Lookup  `json:"lookup"`
	Extreme        *Extreme `json:"extreme"`
}

// LookupTable 返回查表键，兼容平铺与 lookup 两种写法。
func (p *RuleParams) LookupTable() string {
	if p.Lookup != nil && strings.TrimSpace(p.Lookup.TableKey) != "" {
		return p.Lookup.TableKey
	}
	return strings.TrimSpace(p.Table)
}

// ParseRuleParams 解析规则参数并校验档位结构。
func ParseRuleParams(metricKey, ruleType, raw string) (*RuleParams, error) {
	var params RuleParams
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return nil, fmt.Errorf("health rule params for %s/%s: %w", metricKey, ruleType, err)
	}
	if err := params.validate(metricKey, ruleType); err != nil {
		return nil, err
	}
	return &params, nil
}

func (p *RuleParams) validate(metricKey, ruleType string) error {
	switch p.UnjudgedReason {
	case "", UnjudgedNoRule, UnjudgedAgeNotApplicable:
	default:
		return fmt.Errorf("health rule params for %s/%s: invalid unjudgedReason %q", metricKey, ruleType, p.UnjudgedReason)
	}
	for i := range p.Bands {
		if err := p.Bands[i].validate(); err != nil {
			return fmt.Errorf("health rule params for %s/%s band %d: %w", metricKey, ruleType, i, err)
		}
	}
	if p.Lookup != nil && strings.TrimSpace(p.Lookup.TableKey) == "" {
		return fmt.Errorf("health rule params for %s/%s: lookup tableKey required", metricKey, ruleType)
	}
	if err := p.validateOverlaps(); err != nil {
		return fmt.Errorf("health rule params for %s/%s: %w", metricKey, ruleType, err)
	}
	return nil
}

type bandInterval struct {
	min, max       int64
	hasMin, hasMax bool
	minInc, maxInc bool
}

func (p *RuleParams) validateOverlaps() error {
	intervals := make([]bandInterval, 0, len(p.Bands))
	for _, band := range p.Bands {
		if len(band.Conditions) > 0 || (band.Min == nil && band.Max == nil) {
			continue
		}
		item := bandInterval{minInc: true, maxInc: true}
		if band.Min != nil {
			item.min, item.hasMin = int64(*band.Min), true
			item.minInc = band.minInclusive()
		}
		if band.Max != nil {
			item.max, item.hasMax = int64(*band.Max), true
			item.maxInc = band.maxInclusive()
		}
		intervals = append(intervals, item)
	}
	for i := 0; i < len(intervals); i++ {
		for j := i + 1; j < len(intervals); j++ {
			if intervalsOverlap(intervals[i], intervals[j]) {
				return fmt.Errorf("bands %d and %d overlap", i, j)
			}
		}
	}
	return nil
}

func intervalsOverlap(a, b bandInterval) bool {
	if a.hasMax && b.hasMin {
		if a.max < b.min {
			return false
		}
		if a.max == b.min && !(a.maxInc && b.minInc) {
			return false
		}
	}
	if b.hasMax && a.hasMin {
		if b.max < a.min {
			return false
		}
		if b.max == a.min && !(b.maxInc && a.minInc) {
			return false
		}
	}
	return true
}

// NormalRange 返回 normal 档的上下界与是否存在，缺失的一端返回 false。
func (p *RuleParams) NormalRange() (int64, bool, int64, bool) {
	for _, band := range p.Bands {
		if band.Level != LevelNormal {
			continue
		}
		var min, max int64
		var hasMin, hasMax bool
		if band.Min != nil {
			min, hasMin = int64(*band.Min), true
		}
		if band.Max != nil {
			max, hasMax = int64(*band.Max), true
		}
		return min, hasMin, max, hasMax
	}
	return 0, false, 0, false
}

func (b Band) validate() error {
	switch b.Level {
	case LevelNormal, LevelAttention, LevelRecheck:
	default:
		return fmt.Errorf("invalid level %q", b.Level)
	}
	switch b.Direction {
	case DirectionLow, DirectionHigh, DirectionNone:
	default:
		return fmt.Errorf("invalid direction %q", b.Direction)
	}
	if (b.Level == LevelNormal) != (b.Direction == DirectionNone) {
		return fmt.Errorf("level %q and direction %q mismatch", b.Level, b.Direction)
	}
	if b.Min != nil && b.Max != nil && *b.Min > *b.Max {
		return fmt.Errorf("min greater than max")
	}
	for _, c := range b.Conditions {
		if c.Field != "sbp" && c.Field != "dbp" {
			return fmt.Errorf("invalid condition field %q", c.Field)
		}
		if c.Min != nil && c.Max != nil && *c.Min > *c.Max {
			return fmt.Errorf("condition min greater than max")
		}
	}
	return nil
}

func (b Band) minInclusive() bool { return b.MinInclusive == nil || *b.MinInclusive }

func (b Band) maxInclusive() bool { return b.MaxInclusive == nil || *b.MaxInclusive }

func (b Band) matchesValue(value int64) bool {
	if b.Min != nil {
		if value < int64(*b.Min) {
			return false
		}
		if value == int64(*b.Min) && !b.minInclusive() {
			return false
		}
	}
	if b.Max != nil {
		if value > int64(*b.Max) {
			return false
		}
		if value == int64(*b.Max) && !b.maxInclusive() {
			return false
		}
	}
	return true
}

func (b Band) matchesBloodPressure(sbp, dbp int64) bool {
	for _, c := range b.Conditions {
		value := sbp
		if c.Field == "dbp" {
			value = dbp
		}
		if conditionMatches(c, value) {
			return true
		}
	}
	return false
}

func conditionMatches(c Condition, value int64) bool {
	if c.Min != nil {
		min := int64(*c.Min)
		if value < min || (value == min && c.MinInclusive != nil && !*c.MinInclusive) {
			return false
		}
	}
	if c.Max != nil {
		max := int64(*c.Max)
		if value > max || (value == max && c.MaxInclusive != nil && !*c.MaxInclusive) {
			return false
		}
	}
	return true
}
