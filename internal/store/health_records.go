package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// HealthValue 是一条已保存的指标值。
type HealthValue struct {
	RecordID   int64
	RecordDate string
	MetricKey  string
	Value      int64
	Secondary  *int64
	Subtype    string
	Version    int64
}

// PreviousHealthValue 返回某指标在指定日期之前最近一条记录值，无数据返回 nil。
func (s *Store) PreviousHealthValue(ctx context.Context, memberID, metricID int64, beforeDate string, subtype *string) (*HealthValue, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT r.id, r.record_date, r.version, m.metric_key,
		v.primary_value, v.secondary_value, COALESCE(v.subtype, '')
		FROM health_record_values v
		JOIN health_records r ON r.id = v.record_id
		JOIN health_metrics m ON m.id = v.metric_id
		WHERE r.member_user_id = ? AND v.metric_id = ? AND r.record_date < ?
			AND (? IS NULL OR v.subtype = ?)
		ORDER BY r.record_date DESC, v.id DESC LIMIT 1`, memberID, metricID, beforeDate, subtype, subtype)
	value, err := scanHealthValue(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("previous health value: %w", err)
	}
	return value, nil
}

// LatestHealthValueBefore 按指标键返回指定日期之前最近一条记录值，无数据返回 nil。
func (s *Store) LatestHealthValueBefore(ctx context.Context, memberID int64, metricKey, beforeDate string) (*HealthValue, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT r.id, r.record_date, r.version, m.metric_key,
		v.primary_value, v.secondary_value, COALESCE(v.subtype, '')
		FROM health_record_values v
		JOIN health_records r ON r.id = v.record_id
		JOIN health_metrics m ON m.id = v.metric_id
		WHERE r.member_user_id = ? AND m.metric_key = ? AND r.record_date < ?
		ORDER BY r.record_date DESC, v.id DESC LIMIT 1`, memberID, metricKey, beforeDate)
	value, err := scanHealthValue(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest health value: %w", err)
	}
	return value, nil
}

func scanHealthValue(row *sql.Row) (*HealthValue, error) {
	var value HealthValue
	var secondary sql.NullInt64
	if err := row.Scan(&value.RecordID, &value.RecordDate, &value.Version, &value.MetricKey,
		&value.Value, &secondary, &value.Subtype); err != nil {
		return nil, err
	}
	if secondary.Valid {
		number := secondary.Int64
		value.Secondary = &number
	}
	return &value, nil
}
