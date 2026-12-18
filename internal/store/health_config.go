package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"mymoments/internal/health"
)

const healthMetricColumns = `id, metric_key, scope, name, COALESCE(unit, ''), decimals, input_shape,
	COALESCE(subtype_options, ''), is_core, enabled, sort_order, COALESCE(low_prompt, ''),
	COALESCE(high_prompt, ''), created_at, updated_at`

const healthRuleColumns = `id, metric_id, rule_type, age_min, age_max, sex, subtype, params_json,
	COALESCE(override_params, ''), COALESCE(range_text, ''), COALESCE(source_note, ''), editable, updated_at`

// LoadHealthConfig 返回按 revision 缓存的健康配置快照。
func (s *Store) LoadHealthConfig(ctx context.Context) (*health.Config, error) {
	revision, err := s.HealthConfigRevision(ctx)
	if err != nil {
		return nil, err
	}
	s.healthConfigMu.RLock()
	cached := s.healthConfig
	s.healthConfigMu.RUnlock()
	if cached != nil && cached.Revision == revision {
		return cached, nil
	}
	cfg, err := s.readHealthConfig(ctx, revision)
	if err != nil {
		return nil, err
	}
	s.healthConfigMu.Lock()
	s.healthConfig = cfg
	s.healthConfigMu.Unlock()
	return cfg, nil
}

// InvalidateHealthConfig 清空配置快照缓存。
func (s *Store) InvalidateHealthConfig() {
	s.healthConfigMu.Lock()
	s.healthConfig = nil
	s.healthConfigMu.Unlock()
}

// HealthConfigRevision 读取当前配置修订号。
func (s *Store) HealthConfigRevision(ctx context.Context) (int64, error) {
	var revision int64
	err := s.DB.QueryRowContext(ctx, `SELECT revision FROM health_config_state WHERE id = 1`).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read health config revision: %w", err)
	}
	return revision, nil
}

func (s *Store) readHealthConfig(ctx context.Context, revision int64) (*health.Config, error) {
	metrics, err := s.listHealthMetrics(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := s.listHealthRules(ctx)
	if err != nil {
		return nil, err
	}
	priorities, err := s.listHealthPriorities(ctx)
	if err != nil {
		return nil, err
	}
	return &health.Config{Revision: revision, Metrics: metrics, Rules: rules, Priorities: priorities}, nil
}

func (s *Store) listHealthMetrics(ctx context.Context) ([]health.Metric, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+healthMetricColumns+` FROM health_metrics ORDER BY scope, sort_order, id`)
	if err != nil {
		return nil, fmt.Errorf("list health metrics: %w", err)
	}
	defer rows.Close()
	metrics := make([]health.Metric, 0, 8)
	for rows.Next() {
		var metric health.Metric
		var subtypes string
		var isCore, enabled int
		if err := rows.Scan(&metric.ID, &metric.Key, &metric.Scope, &metric.Name, &metric.Unit, &metric.Decimals,
			&metric.InputShape, &subtypes, &isCore, &enabled, &metric.SortOrder, &metric.LowPrompt,
			&metric.HighPrompt, &metric.CreatedAt, &metric.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan health metric: %w", err)
		}
		metric.IsCore = isCore == 1
		metric.Enabled = enabled == 1
		if subtypes != "" {
			if err := json.Unmarshal([]byte(subtypes), &metric.Subtypes); err != nil {
				return nil, fmt.Errorf("parse health metric subtypes %s: %w", metric.Key, err)
			}
		}
		metrics = append(metrics, metric)
	}
	return metrics, rows.Err()
}

func (s *Store) listHealthRules(ctx context.Context) ([]health.Rule, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+healthRuleColumns+` FROM health_standard_rules ORDER BY metric_id, id`)
	if err != nil {
		return nil, fmt.Errorf("list health rules: %w", err)
	}
	defer rows.Close()
	rules := make([]health.Rule, 0, 24)
	for rows.Next() {
		var rule health.Rule
		var ageMin, ageMax sql.NullInt64
		var subtype, override sql.NullString
		var editable int
		if err := rows.Scan(&rule.ID, &rule.MetricID, &rule.RuleType, &ageMin, &ageMax, &rule.Sex, &subtype,
			&rule.DefaultParams, &override, &rule.RangeText, &rule.SourceNote, &editable, &rule.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan health rule: %w", err)
		}
		rule.AgeMin = intPointer(ageMin)
		rule.AgeMax = intPointer(ageMax)
		rule.Subtype = stringPointer(subtype)
		rule.OverrideParams = stringPointer(override)
		rule.Editable = editable == 1
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func (s *Store) listHealthPriorities(ctx context.Context) ([]health.Priority, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT group_key, ordered_keys, default_order, primary_count,
		default_primary_count, updated_at FROM health_priority_configs`)
	if err != nil {
		return nil, fmt.Errorf("list health priorities: %w", err)
	}
	defer rows.Close()
	priorities := make([]health.Priority, 0, 4)
	for rows.Next() {
		var priority health.Priority
		var ordered, defaults string
		if err := rows.Scan(&priority.Group, &ordered, &defaults, &priority.PrimaryCount,
			&priority.DefaultPrimaryCount, &priority.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan health priority: %w", err)
		}
		if err := json.Unmarshal([]byte(ordered), &priority.OrderedKeys); err != nil {
			return nil, fmt.Errorf("parse health priority %s keys: %w", priority.Group, err)
		}
		if err := json.Unmarshal([]byte(defaults), &priority.DefaultOrder); err != nil {
			return nil, fmt.Errorf("parse health priority %s defaults: %w", priority.Group, err)
		}
		priorities = append(priorities, priority)
	}
	return priorities, rows.Err()
}

// HealthMetricValueCounts 统计每个指标的历史值数量。
func (s *Store) HealthMetricValueCounts(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT metric_id, COUNT(1) FROM health_record_values GROUP BY metric_id`)
	if err != nil {
		return nil, fmt.Errorf("count health values: %w", err)
	}
	defer rows.Close()
	counts := make(map[int64]int64)
	for rows.Next() {
		var metricID, count int64
		if err := rows.Scan(&metricID, &count); err != nil {
			return nil, fmt.Errorf("scan health value count: %w", err)
		}
		counts[metricID] = count
	}
	return counts, rows.Err()
}

func intPointer(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	n := int(value.Int64)
	return &n
}

func stringPointer(value sql.NullString) *string {
	if !value.Valid || value.String == "" {
		return nil
	}
	text := value.String
	return &text
}
