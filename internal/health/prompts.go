package health

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

//go:embed prompts/templates.json
var promptFS embed.FS

// PromptVersion 是内置提示话术模板版本，随只读话术数据一起发布。
const PromptVersion = "prompt.1"

var promptPlaceholders = map[string]bool{
	"name": true, "metric": true, "value": true, "unit": true,
	"range": true, "prev": true, "diff": true, "age": true,
}

// PromptTemplate 是一条版本化话术模板。
type PromptTemplate struct {
	AgeGroup  string `json:"ageGroup"`
	Level     string `json:"level"`
	Direction string `json:"direction"`
	Condition string `json:"condition"`
	MetricKey string `json:"metricKey,omitempty"`
	Template  string `json:"template"`
}

type promptSet struct {
	version   string
	templates []PromptTemplate
}

var (
	promptOnce sync.Once
	promptData *promptSet
	promptErr  error
)

func loadPrompts() (*promptSet, error) {
	promptOnce.Do(func() { promptData, promptErr = readPrompts() })
	return promptData, promptErr
}

func readPrompts() (*promptSet, error) {
	raw, err := promptFS.ReadFile("prompts/templates.json")
	if err != nil {
		return nil, fmt.Errorf("read prompt templates: %w", err)
	}
	var file struct {
		Version   string           `json:"version"`
		Templates []PromptTemplate `json:"templates"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse prompt templates: %w", err)
	}
	if file.Version != PromptVersion {
		return nil, fmt.Errorf("prompt templates version %q, want %q", file.Version, PromptVersion)
	}
	if len(file.Templates) == 0 {
		return nil, fmt.Errorf("prompt templates empty")
	}
	for _, t := range file.Templates {
		if err := checkPromptTemplate(t); err != nil {
			return nil, err
		}
	}
	return &promptSet{version: file.Version, templates: file.Templates}, nil
}

func checkPromptTemplate(t PromptTemplate) error {
	if !validAgeGroup(t.AgeGroup) {
		return fmt.Errorf("prompt template invalid ageGroup %q", t.AgeGroup)
	}
	switch t.Level {
	case LevelNormal, LevelAttention, LevelRecheck:
	default:
		return fmt.Errorf("prompt template invalid level %q", t.Level)
	}
	switch t.Direction {
	case DirectionLow, DirectionHigh, DirectionNone:
	default:
		return fmt.Errorf("prompt template invalid direction %q", t.Direction)
	}
	switch t.Condition {
	case "first", "normal", "improved", "any":
	default:
		return fmt.Errorf("prompt template invalid condition %q", t.Condition)
	}
	for _, token := range placeholderTokens(t.Template) {
		if !promptPlaceholders[token] {
			return fmt.Errorf("prompt template uses unsupported placeholder %q", token)
		}
	}
	return nil
}

func placeholderTokens(template string) []string {
	tokens := make([]string, 0)
	rest := template
	for {
		start := strings.Index(rest, "{")
		if start < 0 {
			return tokens
		}
		end := strings.Index(rest[start:], "}")
		if end < 0 {
			return tokens
		}
		tokens = append(tokens, rest[start+1:start+end])
		rest = rest[start+end+1:]
	}
}

func validAgeGroup(group string) bool {
	switch group {
	case AgeGroupChild, AgeGroupYoung, AgeGroupMiddleAged, AgeGroupGeneral:
		return true
	}
	return false
}

// PreviewPromptTemplates 返回只读话术模板，用于设置页预览。
func PreviewPromptTemplates() []PromptTemplate {
	prompts, err := loadPrompts()
	if err != nil {
		return nil
	}
	out := make([]PromptTemplate, len(prompts.templates))
	copy(out, prompts.templates)
	return out
}

func (p *promptSet) render(metricKey, ageGroup, level, direction, condition string, vars map[string]string) string {
	best := ""
	bestScore := -1
	for _, t := range p.templates {
		score := t.matchScore(ageGroup, level, direction, metricKey, condition)
		if score > bestScore {
			best = t.Template
			bestScore = score
		}
	}
	if best == "" {
		return ""
	}
	return fillPrompt(best, vars)
}

func (t PromptTemplate) matchScore(ageGroup, level, direction, metricKey, condition string) int {
	if t.AgeGroup != ageGroup || t.Level != level || t.Direction != direction {
		return -1
	}
	metricScore := 0
	switch {
	case t.MetricKey == metricKey && metricKey != "":
		metricScore = 2
	case t.MetricKey == "":
		metricScore = 0
	default:
		return -1
	}
	conditionScore := -1
	switch t.Condition {
	case condition:
		conditionScore = 1
	case "any":
		conditionScore = 0
	}
	if conditionScore < 0 {
		return -1
	}
	return metricScore*2 + conditionScore
}

func fillPrompt(template string, vars map[string]string) string {
	out := template
	for key, value := range vars {
		out = strings.ReplaceAll(out, "{"+key+"}", value)
	}
	return out
}

var consecutiveSuffix = map[string][2]string{
	AgeGroupChild:      {"上次也偏低一点，记着这回事就行。", "上次也偏高一点，记着这回事就行。"},
	AgeGroupYoung:      {"上次也偏低，连着两次了，留意一下。", "上次也偏高，连着两次了，留意一下。"},
	AgeGroupMiddleAged: {"上次也偏低，不是一次两次了，抽时间去量一次或复诊。", "上次也偏高，不是一次两次了，抽时间去量一次或复诊。"},
	AgeGroupGeneral:    {"上次也偏低一点，连着两次了，留意一下。", "上次也偏高一点，连着两次了，留意一下。"},
}

type promptContext struct {
	Metric    Metric
	AgeGroup  string
	Level     string
	Direction string
	Condition string
	Vars      map[string]string
}

func (p *promptSet) build(ctx promptContext) string {
	text := p.render(ctx.Metric.Key, ctx.AgeGroup, ctx.Level, ctx.Direction, ctx.Condition, ctx.Vars)
	if text == "" {
		return ""
	}
	if ctx.Condition == "first" && ctx.Level != LevelNormal {
		text += "第一次记，先留个底，过阵子再对比。"
	}
	if ctx.Condition == "consecutive" {
		if suffix, ok := consecutiveSuffix[ctx.AgeGroup]; ok {
			index := 0
			if ctx.Direction == DirectionHigh {
				index = 1
			}
			text += suffix[index]
		}
	}
	return text + metricSupplement(ctx.Metric, ctx.AgeGroup, ctx.Level, ctx.Direction)
}

func metricSupplement(metric Metric, ageGroup, level, direction string) string {
	if level != LevelAttention && level != LevelRecheck {
		return ""
	}
	if metric.Scope == ScopeCustom {
		if direction == DirectionLow {
			return metric.LowPrompt
		}
		if direction == DirectionHigh {
			return metric.HighPrompt
		}
		return ""
	}
	switch metric.Key {
	case MetricBloodPressure:
		if direction == DirectionHigh {
			return "先静坐 5 分钟再量一次。"
		}
	case MetricBloodGlucose:
		if direction == DirectionHigh {
			return "家用血糖仪结果仅供参考，医院抽血更准。"
		}
	case MetricVision:
		if direction == DirectionLow {
			return "抽空验个光。"
		}
	case MetricHeight:
		if direction == DirectionLow && ageGroup == AgeGroupChild {
			return "睡眠、牛奶和跳绳都跟上。"
		}
	case MetricBodyFat:
		return "结合 BMI 一起看。"
	}
	return ""
}
