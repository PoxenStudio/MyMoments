package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"mymoments/internal/health"
)

// 健康配置写入错误。
var (
	ErrHealthMetricNotFound     = errors.New("health metric not found")
	ErrHealthMetricCore         = errors.New("health metric core")
	ErrHealthMetricNameTaken    = errors.New("health metric name taken")
	ErrHealthMetricInUse        = errors.New("health metric in use")
	ErrHealthMetricLimit        = errors.New("health metric limit reached")
	ErrHealthUnitLocked         = errors.New("health metric unit locked")
	ErrHealthRuleNotFound       = errors.New("health rule not found")
	ErrHealthRuleNotEditable    = errors.New("health rule not editable")
	ErrHealthPriorityInvalid    = errors.New("health priority invalid")
	ErrHealthMetricOrderInvalid = errors.New("health metric order invalid")
	ErrHealthAdminRequired      = errors.New("health admin required")
)

var healthPriorityGroups = map[string]bool{
	"child": true, "young": true, "middle_aged": true, "general": true,
}

func requireHealthAdmin(ctx context.Context, tx *sql.Tx, actorID int64) error {
	var role, status string
	err := tx.QueryRowContext(ctx, `SELECT role, status FROM users WHERE id = ?`, actorID).Scan(&role, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrHealthAdminRequired
	}
	if err != nil {
		return fmt.Errorf("load health actor: %w", err)
	}
	if role != "admin" || status != "active" {
		return ErrHealthAdminRequired
	}
	return nil
}

const healthCustomMetricLimit = 20

// HealthMetricInput 是自定义指标的完整可写字段。
type HealthMetricInput struct {
	Name             string
	Unit             string
	Decimals         int
	NormalMin        *string
	NormalMax        *string
	LowPrompt        string
	HighPrompt       string
	Enabled          bool
	SortOrder        int
	ClearNormalRange bool
}

// HealthPriorityInput 是一个年龄分组的排序配置。
type HealthPriorityInput struct {
	Group        string
	OrderedKeys  []string
	PrimaryCount int
}

func bumpHealthConfigRevision(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE health_config_state SET revision = revision + 1, updated_at = ? WHERE id = 1`, Now()); err != nil {
		return fmt.Errorf("bump health config revision: %w", err)
	}
	return nil
}

// SetHealthMetricEnabled 启停非核心内置指标。
func (s *Store) SetHealthMetricEnabled(ctx context.Context, key string, enabled bool, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		var id int64
		var scope string
		var isCore int
		err := tx.QueryRowContext(ctx,
			`SELECT id, scope, is_core FROM health_metrics WHERE metric_key = ?`, key).Scan(&id, &scope, &isCore)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHealthMetricNotFound
		}
		if err != nil {
			return fmt.Errorf("read health metric %s: %w", key, err)
		}
		if scope != health.ScopeBuiltin {
			return ErrHealthMetricNotFound
		}
		if isCore == 1 {
			return ErrHealthMetricCore
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE health_metrics SET enabled = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
			boolInt(enabled), actorID, Now(), id); err != nil {
			return fmt.Errorf("toggle health metric %s: %w", key, err)
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

// SaveHealthRuleOverride 保存可编辑内置规则的阈值覆盖。
func (s *Store) SaveHealthRuleOverride(ctx context.Context, ruleID int64, params string, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		var scope string
		var editable int
		err := tx.QueryRowContext(ctx,
			`SELECT m.scope, r.editable FROM health_standard_rules r
			JOIN health_metrics m ON m.id = r.metric_id WHERE r.id = ?`, ruleID).Scan(&scope, &editable)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHealthRuleNotFound
		}
		if err != nil {
			return fmt.Errorf("read health rule %d: %w", ruleID, err)
		}
		if scope != health.ScopeBuiltin || editable != 1 {
			return ErrHealthRuleNotEditable
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE health_standard_rules SET override_params = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
			params, actorID, Now(), ruleID); err != nil {
			return fmt.Errorf("save health rule override %d: %w", ruleID, err)
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

// RestoreHealthDefaults 按 scope 恢复阈值或优先级默认值。
func (s *Store) RestoreHealthDefaults(ctx context.Context, scope string, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		now := Now()
		if scope == "rules" || scope == "all" {
			if _, err := tx.ExecContext(ctx,
				`UPDATE health_standard_rules SET override_params = NULL, updated_by = ?, updated_at = ?
				WHERE editable = 1 AND metric_id IN (SELECT id FROM health_metrics WHERE scope = 'builtin')`,
				actorID, now); err != nil {
				return fmt.Errorf("restore health rules: %w", err)
			}
		}
		if scope == "priority" || scope == "all" {
			if _, err := tx.ExecContext(ctx,
				`UPDATE health_priority_configs SET ordered_keys = default_order,
				primary_count = default_primary_count, updated_by = ?, updated_at = ?`,
				actorID, now); err != nil {
				return fmt.Errorf("restore health priority: %w", err)
			}
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

// SaveHealthPriorities 保存四组指标顺序与默认展开数量。
func (s *Store) SaveHealthPriorities(ctx context.Context, groups []HealthPriorityInput, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT metric_key FROM health_metrics WHERE scope = 'builtin'`)
		if err != nil {
			return fmt.Errorf("list builtin metrics: %w", err)
		}
		builtin := make(map[string]bool)
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				rows.Close()
				return fmt.Errorf("scan builtin metric: %w", err)
			}
			builtin[key] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("list builtin metrics: %w", err)
		}
		if len(groups) != 4 {
			return ErrHealthPriorityInvalid
		}
		seenGroups := make(map[string]bool, 4)
		now := Now()
		for _, group := range groups {
			if !healthPriorityGroups[group.Group] || seenGroups[group.Group] || group.PrimaryCount < 1 || group.PrimaryCount > 6 {
				return ErrHealthPriorityInvalid
			}
			seenGroups[group.Group] = true
			if len(group.OrderedKeys) != len(builtin) {
				return ErrHealthPriorityInvalid
			}
			seenKeys := make(map[string]bool, len(group.OrderedKeys))
			for _, key := range group.OrderedKeys {
				if !builtin[key] || seenKeys[key] {
					return ErrHealthPriorityInvalid
				}
				seenKeys[key] = true
			}
			encoded, err := json.Marshal(group.OrderedKeys)
			if err != nil {
				return fmt.Errorf("encode health priority: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE health_priority_configs SET ordered_keys = ?, primary_count = ?, updated_by = ?, updated_at = ?
				WHERE group_key = ?`, string(encoded), group.PrimaryCount, actorID, now, group.Group); err != nil {
				return fmt.Errorf("save health priority %s: %w", group.Group, err)
			}
		}
		if len(seenGroups) != len(healthPriorityGroups) {
			return ErrHealthPriorityInvalid
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

// CreateHealthMetric 新建自定义指标与可选正常范围规则。
func (s *Store) CreateHealthMetric(ctx context.Context, input HealthMetricInput, actorID int64) (int64, error) {
	var metricID int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM health_metrics WHERE scope = 'custom'`).Scan(&count); err != nil {
			return fmt.Errorf("count custom metrics: %w", err)
		}
		if count >= healthCustomMetricLimit {
			return ErrHealthMetricLimit
		}
		taken, err := healthMetricNameTaken(ctx, tx, input.Name, 0)
		if err != nil {
			return err
		}
		if taken {
			return ErrHealthMetricNameTaken
		}
		key, err := newHealthCustomKey(ctx, tx)
		if err != nil {
			return err
		}
		var sortOrder int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(sort_order), 0) + 1 FROM health_metrics WHERE scope = 'custom'`).Scan(&sortOrder); err != nil {
			return fmt.Errorf("next custom metric order: %w", err)
		}
		now := Now()
		res, err := tx.ExecContext(ctx, `INSERT INTO health_metrics
			(metric_key, scope, name, unit, decimals, input_shape, subtype_options, is_core, enabled, sort_order,
			low_prompt, high_prompt, created_by, updated_by, created_at, updated_at)
			VALUES (?, 'custom', ?, ?, ?, 'single', NULL, 0, ?, ?, ?, ?, ?, ?, ?, ?)`,
			key, input.Name, input.Unit, input.Decimals, boolInt(input.Enabled), sortOrder,
			input.LowPrompt, input.HighPrompt, actorID, actorID, now, now)
		if err != nil {
			return fmt.Errorf("create custom metric: %w", err)
		}
		metricID, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("custom metric id: %w", err)
		}
		if err := saveCustomMetricRange(ctx, tx, metricID, input, actorID); err != nil {
			return err
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
	if err != nil {
		return 0, err
	}
	return metricID, nil
}

// UpdateHealthMetric 更新自定义指标字段与正常范围。
func (s *Store) UpdateHealthMetric(ctx context.Context, id int64, input HealthMetricInput, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		var currentName, currentUnit string
		var currentDecimals int
		err := tx.QueryRowContext(ctx,
			`SELECT name, COALESCE(unit, ''), decimals FROM health_metrics WHERE id = ? AND scope = 'custom'`, id).
			Scan(&currentName, &currentUnit, &currentDecimals)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHealthMetricNotFound
		}
		if err != nil {
			return fmt.Errorf("read custom metric %d: %w", id, err)
		}
		if input.Unit != currentUnit {
			var count int
			if err := tx.QueryRowContext(ctx,
				`SELECT COUNT(1) FROM health_record_values WHERE metric_id = ?`, id).Scan(&count); err != nil {
				return fmt.Errorf("count custom metric values: %w", err)
			}
			if count > 0 {
				return ErrHealthUnitLocked
			}
		}
		taken, err := healthMetricNameTaken(ctx, tx, input.Name, id)
		if err != nil {
			return err
		}
		if taken {
			return ErrHealthMetricNameTaken
		}
		now := Now()
		if _, err := tx.ExecContext(ctx, `UPDATE health_metrics SET name = ?, unit = ?, decimals = ?,
			enabled = ?, sort_order = ?, low_prompt = ?, high_prompt = ?, updated_by = ?, updated_at = ?
			WHERE id = ?`,
			input.Name, input.Unit, input.Decimals, boolInt(input.Enabled), input.SortOrder,
			input.LowPrompt, input.HighPrompt, actorID, now, id); err != nil {
			return fmt.Errorf("update custom metric %d: %w", id, err)
		}
		if err := saveCustomMetricRange(ctx, tx, id, input, actorID); err != nil {
			return err
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

// DeleteHealthMetric 删除无历史值的自定义指标。
func (s *Store) DeleteHealthMetric(ctx context.Context, id int64, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		var scope string
		err := tx.QueryRowContext(ctx, `SELECT scope FROM health_metrics WHERE id = ?`, id).Scan(&scope)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHealthMetricNotFound
		}
		if err != nil {
			return fmt.Errorf("read health metric %d: %w", id, err)
		}
		if scope != health.ScopeCustom {
			return ErrHealthMetricNotFound
		}
		var count int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM health_record_values WHERE metric_id = ?`, id).Scan(&count); err != nil {
			return fmt.Errorf("count custom metric values: %w", err)
		}
		if count > 0 {
			return ErrHealthMetricInUse
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM health_metrics WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete custom metric %d: %w", id, err)
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

// ReorderHealthMetrics 按给定顺序重排全部自定义指标。
func (s *Store) ReorderHealthMetrics(ctx context.Context, ids []int64, actorID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM health_metrics WHERE scope = 'custom'`)
		if err != nil {
			return fmt.Errorf("list custom metrics: %w", err)
		}
		existing := make(map[int64]bool)
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return fmt.Errorf("scan custom metric: %w", err)
			}
			existing[id] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("list custom metrics: %w", err)
		}
		if len(ids) != len(existing) {
			return ErrHealthMetricOrderInvalid
		}
		seen := make(map[int64]bool, len(ids))
		for _, id := range ids {
			if !existing[id] || seen[id] {
				return ErrHealthMetricOrderInvalid
			}
			seen[id] = true
		}
		now := Now()
		for index, id := range ids {
			if _, err := tx.ExecContext(ctx,
				`UPDATE health_metrics SET sort_order = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
				index+1, actorID, now, id); err != nil {
				return fmt.Errorf("reorder custom metric %d: %w", id, err)
			}
		}
		return bumpHealthConfigRevision(ctx, tx)
	})
}

func healthMetricNameTaken(ctx context.Context, tx *sql.Tx, name string, excludeID int64) (bool, error) {
	if strings.EqualFold(strings.TrimSpace(name), "BMI") {
		return true, nil
	}
	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM health_metrics WHERE LOWER(name) = LOWER(?) AND id <> ?`,
		strings.TrimSpace(name), excludeID).Scan(&count); err != nil {
		return false, fmt.Errorf("check custom metric name: %w", err)
	}
	return count > 0, nil
}

func newHealthCustomKey(ctx context.Context, tx *sql.Tx) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		buffer := make([]byte, 4)
		if _, err := rand.Read(buffer); err != nil {
			return "", fmt.Errorf("generate custom metric key: %w", err)
		}
		key := "custom_" + hex.EncodeToString(buffer)
		var count int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM health_metrics WHERE metric_key = ?`, key).Scan(&count); err != nil {
			return "", fmt.Errorf("check custom metric key: %w", err)
		}
		if count == 0 {
			return key, nil
		}
	}
	return "", fmt.Errorf("generate custom metric key: too many collisions")
}

// ValidateHealthMetricInput 校验自定义指标可写字段。
func ValidateHealthMetricInput(input *HealthMetricInput) []FieldIssue {
	issues := make([]FieldIssue, 0)
	input.Name = strings.TrimSpace(input.Name)
	input.Unit = strings.TrimSpace(input.Unit)
	input.LowPrompt = strings.TrimSpace(input.LowPrompt)
	input.HighPrompt = strings.TrimSpace(input.HighPrompt)
	if count := utf8.RuneCountInString(input.Name); count < 1 || count > 12 {
		issues = append(issues, FieldIssue{Field: "name", Reason: "名称需为 1–12 个字符"})
	}
	if utf8.RuneCountInString(input.Unit) > 6 {
		issues = append(issues, FieldIssue{Field: "unit", Reason: "单位最多 6 个字符"})
	}
	if input.Decimals < 0 || input.Decimals > 2 {
		issues = append(issues, FieldIssue{Field: "decimals", Reason: "小数位需为 0–2 位"})
	}
	if utf8.RuneCountInString(input.LowPrompt) > 60 {
		issues = append(issues, FieldIssue{Field: "lowPrompt", Reason: "偏低补充句最多 60 个字符"})
	}
	if utf8.RuneCountInString(input.HighPrompt) > 60 {
		issues = append(issues, FieldIssue{Field: "highPrompt", Reason: "偏高补充句最多 60 个字符"})
	}
	if !input.ClearNormalRange {
		min, minOK, err := parseOptionalDecimal(input.NormalMin, input.Decimals)
		if err != nil {
			issues = append(issues, FieldIssue{Field: "normalMin", Reason: "正常范围下限格式不正确"})
		} else if minOK && min < 0 {
			issues = append(issues, FieldIssue{Field: "normalMin", Reason: "正常范围下限不能为负"})
		}
		max, maxOK, err := parseOptionalDecimal(input.NormalMax, input.Decimals)
		if err != nil {
			issues = append(issues, FieldIssue{Field: "normalMax", Reason: "正常范围上限格式不正确"})
		} else if maxOK && max < 0 {
			issues = append(issues, FieldIssue{Field: "normalMax", Reason: "正常范围上限不能为负"})
		}
		if minOK && maxOK && min > max {
			issues = append(issues, FieldIssue{Field: "normalMin", Reason: "下限不能大于上限"})
		}
	}
	return issues
}

// FieldIssue 是自定义指标字段错误。
type FieldIssue struct {
	Field  string
	Reason string
}

func parseOptionalDecimal(raw *string, decimals int) (int64, bool, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return 0, false, nil
	}
	value, err := health.ParseDecimal(strings.TrimSpace(*raw), decimals)
	if err != nil {
		return 0, false, err
	}
	return value, true, nil
}

func saveCustomMetricRange(ctx context.Context, tx *sql.Tx, metricID int64, input HealthMetricInput, actorID int64) error {
	var ruleID int64
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM health_standard_rules WHERE metric_id = ? AND rule_type = 'simple_range' LIMIT 1`, metricID).
		Scan(&ruleID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read custom metric rule: %w", err)
	}
	if input.ClearNormalRange || (input.NormalMin == nil && input.NormalMax == nil) {
		if ruleID > 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM health_standard_rules WHERE id = ?`, ruleID); err != nil {
				return fmt.Errorf("delete custom metric rule: %w", err)
			}
		}
		return nil
	}
	min, minOK, err := parseOptionalDecimal(input.NormalMin, input.Decimals)
	if err != nil {
		return fmt.Errorf("parse custom metric min: %w", err)
	}
	max, maxOK, err := parseOptionalDecimal(input.NormalMax, input.Decimals)
	if err != nil {
		return fmt.Errorf("parse custom metric max: %w", err)
	}
	params, err := customRangeParams(min, minOK, max, maxOK)
	if err != nil {
		return err
	}
	now := Now()
	if ruleID > 0 {
		_, err = tx.ExecContext(ctx,
			`UPDATE health_standard_rules SET params_json = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
			params, actorID, now, ruleID)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO health_standard_rules
			(metric_id, rule_type, age_min, age_max, sex, subtype, params_json, range_text, source_note,
			editable, override_params, updated_by, updated_at)
			VALUES (?, 'simple_range', NULL, NULL, 'any', NULL, ?, '自定义正常范围', '自定义指标', 0, NULL, ?, ?)`,
			metricID, params, actorID, now)
	}
	if err != nil {
		return fmt.Errorf("save custom metric rule: %w", err)
	}
	return nil
}

func customRangeParams(min int64, hasMin bool, max int64, hasMax bool) (string, error) {
	toFloat := func(value int64) float64 { return float64(value) / 1e6 }
	bands := make([]map[string]any, 0, 3)
	if hasMin {
		bands = append(bands, map[string]any{
			"level": "attention", "direction": "low",
			"max": toFloat(min), "maxInclusive": false,
		})
	}
	switch {
	case hasMin && hasMax:
		bands = append(bands, map[string]any{
			"level": "normal", "direction": "none",
			"min": toFloat(min), "minInclusive": true,
			"max": toFloat(max), "maxInclusive": false,
		})
	case hasMin:
		bands = append(bands, map[string]any{
			"level": "normal", "direction": "none",
			"min": toFloat(min), "minInclusive": true,
		})
	case hasMax:
		bands = append(bands, map[string]any{
			"level": "normal", "direction": "none",
			"max": toFloat(max), "maxInclusive": false,
		})
	}
	if hasMax {
		bands = append(bands, map[string]any{
			"level": "attention", "direction": "high",
			"min": toFloat(max), "minInclusive": true,
		})
	}
	raw, err := json.Marshal(map[string]any{"bands": bands})
	if err != nil {
		return "", fmt.Errorf("encode custom metric range: %w", err)
	}
	return string(raw), nil
}
