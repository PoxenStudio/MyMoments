package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// 健康记录读写错误。
var (
	ErrHealthRecordExists    = errors.New("health record exists")
	ErrHealthRecordDeleted   = errors.New("health record deleted")
	ErrHealthVersionConflict = errors.New("health version conflict")
	ErrHealthEmptyRecord     = errors.New("health record empty")
)

// HealthRecord 是一条健康记录的主信息。
type HealthRecord struct {
	ID         int64
	MemberID   int64
	RecordDate string
	CreatedBy  int64
	UpdatedBy  int64
	Version    int64
	CreatedAt  int64
	UpdatedAt  int64
}

// HealthRecordValue 是记录中的一个指标值。
type HealthRecordValue struct {
	MetricID  int64
	MetricKey string
	Value     int64
	Secondary *int64
	Subtype   string
}

// HealthRecordDetail 是记录与值集合。
type HealthRecordDetail struct {
	Record HealthRecord
	Values []HealthRecordValue
}

// HealthValueChange 是字段级写入动作，action 取 set 或 clear。
type HealthValueChange struct {
	MetricID  int64
	Action    string
	Value     int64
	Secondary *int64
	Subtype   string
}

const healthRecordColumns = `id, member_user_id, record_date, created_by, updated_by, version, created_at, updated_at`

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

func scanHealthRecord(scanner interface{ Scan(...any) error }) (*HealthRecord, error) {
	var record HealthRecord
	if err := scanner.Scan(&record.ID, &record.MemberID, &record.RecordDate, &record.CreatedBy,
		&record.UpdatedBy, &record.Version, &record.CreatedAt, &record.UpdatedAt); err != nil {
		return nil, err
	}
	return &record, nil
}

// GetHealthRecordDetail 返回记录与值，记录不属于该成员时返回 nil。
func (s *Store) GetHealthRecordDetail(ctx context.Context, memberID, recordID int64) (*HealthRecordDetail, error) {
	record, err := scanHealthRecord(s.DB.QueryRowContext(ctx,
		`SELECT `+healthRecordColumns+` FROM health_records WHERE id = ? AND member_user_id = ?`, recordID, memberID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read health record: %w", err)
	}
	values, err := s.healthRecordValues(ctx, record.ID)
	if err != nil {
		return nil, err
	}
	return &HealthRecordDetail{Record: *record, Values: values}, nil
}

// HealthRecordByDate 返回某成员某日的记录，无记录返回 nil。
func (s *Store) HealthRecordByDate(ctx context.Context, memberID int64, date string) (*HealthRecordDetail, error) {
	record, err := scanHealthRecord(s.DB.QueryRowContext(ctx,
		`SELECT `+healthRecordColumns+` FROM health_records WHERE member_user_id = ? AND record_date = ?`, memberID, date))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read health record by date: %w", err)
	}
	values, err := s.healthRecordValues(ctx, record.ID)
	if err != nil {
		return nil, err
	}
	return &HealthRecordDetail{Record: *record, Values: values}, nil
}

// LatestHealthRecordBefore 返回指定日期之前最近一条记录，无记录返回 nil。
func (s *Store) LatestHealthRecordBefore(ctx context.Context, memberID int64, date string) (*HealthRecordDetail, error) {
	record, err := scanHealthRecord(s.DB.QueryRowContext(ctx,
		`SELECT `+healthRecordColumns+` FROM health_records
		WHERE member_user_id = ? AND record_date < ? ORDER BY record_date DESC LIMIT 1`, memberID, date))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read latest health record: %w", err)
	}
	values, err := s.healthRecordValues(ctx, record.ID)
	if err != nil {
		return nil, err
	}
	return &HealthRecordDetail{Record: *record, Values: values}, nil
}

// HasHealthRecord 判断某成员某日是否已有记录。
func (s *Store) HasHealthRecord(ctx context.Context, memberID int64, date string) (bool, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM health_records WHERE member_user_id = ? AND record_date = ?`, memberID, date).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check health record: %w", err)
	}
	return true, nil
}

// HealthRecordExists 按记录 ID 判断记录是否存在，不区分成员。
func (s *Store) HealthRecordExists(ctx context.Context, recordID int64) (bool, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM health_records WHERE id = ?`, recordID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check health record exists: %w", err)
	}
	return true, nil
}

// EarliestHealthRecordDate 返回成员最早记录日期，无记录返回 nil。
func (s *Store) EarliestHealthRecordDate(ctx context.Context, memberID int64) (*string, error) {
	var date string
	err := s.DB.QueryRowContext(ctx,
		`SELECT record_date FROM health_records WHERE member_user_id = ? ORDER BY record_date ASC LIMIT 1`, memberID).Scan(&date)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read earliest health record: %w", err)
	}
	return &date, nil
}

// LatestHealthRecordDate 返回成员最近记录日期，无记录返回 nil。
func (s *Store) LatestHealthRecordDate(ctx context.Context, memberID int64) (*string, error) {
	var date string
	err := s.DB.QueryRowContext(ctx,
		`SELECT record_date FROM health_records WHERE member_user_id = ? ORDER BY record_date DESC LIMIT 1`, memberID).Scan(&date)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read latest health record date: %w", err)
	}
	return &date, nil
}

// LatestHealthValues 返回每个指标历史上最近一条值。
func (s *Store) LatestHealthValues(ctx context.Context, memberID int64, metricKeys []string) (map[string]HealthValue, error) {
	out := make(map[string]HealthValue)
	if len(metricKeys) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(metricKeys)), ",")
	args := make([]any, 0, len(metricKeys)+1)
	args = append(args, memberID)
	for _, key := range metricKeys {
		args = append(args, key)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id, r.record_date, r.version, m.metric_key,
		v.primary_value, v.secondary_value, COALESCE(v.subtype, '')
		FROM health_record_values v
		JOIN health_records r ON r.id = v.record_id
		JOIN health_metrics m ON m.id = v.metric_id
		WHERE r.member_user_id = ? AND m.metric_key IN (`+placeholders+`)
		ORDER BY r.record_date DESC, v.id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("latest health values: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var value HealthValue
		var secondary sql.NullInt64
		if err := rows.Scan(&value.RecordID, &value.RecordDate, &value.Version, &value.MetricKey,
			&value.Value, &secondary, &value.Subtype); err != nil {
			return nil, fmt.Errorf("scan latest health value: %w", err)
		}
		if secondary.Valid {
			number := secondary.Int64
			value.Secondary = &number
		}
		if _, exists := out[value.MetricKey]; exists {
			continue
		}
		out[value.MetricKey] = value
	}
	return out, rows.Err()
}

// HealthSeriesValues 返回日期闭区间内的全部指标值，按日期升序。
func (s *Store) HealthSeriesValues(ctx context.Context, memberID int64, from, to string) ([]HealthValue, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id, r.record_date, r.version, m.metric_key,
		v.primary_value, v.secondary_value, COALESCE(v.subtype, '')
		FROM health_record_values v
		JOIN health_records r ON r.id = v.record_id
		JOIN health_metrics m ON m.id = v.metric_id
		WHERE r.member_user_id = ? AND r.record_date BETWEEN ? AND ?
		ORDER BY r.record_date, r.id, m.scope, m.sort_order, m.id`, memberID, from, to)
	if err != nil {
		return nil, fmt.Errorf("health series values: %w", err)
	}
	defer rows.Close()
	values := make([]HealthValue, 0, 64)
	for rows.Next() {
		var value HealthValue
		var secondary sql.NullInt64
		if err := rows.Scan(&value.RecordID, &value.RecordDate, &value.Version, &value.MetricKey,
			&value.Value, &secondary, &value.Subtype); err != nil {
			return nil, fmt.Errorf("scan health series value: %w", err)
		}
		if secondary.Valid {
			number := secondary.Int64
			value.Secondary = &number
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

// ListHealthRecords 按日期倒序分页返回记录，hasMore 表示还有下一页。
func (s *Store) ListHealthRecords(ctx context.Context, memberID int64, from, to, cursorDate string, cursorID int64, limit int) ([]HealthRecordDetail, bool, error) {
	query := `SELECT ` + healthRecordColumns + ` FROM health_records
		WHERE member_user_id = ? AND record_date BETWEEN ? AND ?`
	args := []any{memberID, from, to}
	if cursorDate != "" {
		query += ` AND (record_date < ? OR (record_date = ? AND id < ?))`
		args = append(args, cursorDate, cursorDate, cursorID)
	}
	query += ` ORDER BY record_date DESC, id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, fmt.Errorf("list health records: %w", err)
	}
	records := make([]HealthRecord, 0, limit+1)
	for rows.Next() {
		record, err := scanHealthRecord(rows)
		if err != nil {
			rows.Close()
			return nil, false, fmt.Errorf("scan health record: %w", err)
		}
		records = append(records, *record)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("list health records: %w", err)
	}
	hasMore := len(records) > limit
	if hasMore {
		records = records[:limit]
	}
	details := make([]HealthRecordDetail, 0, len(records))
	for _, record := range records {
		values, err := s.healthRecordValues(ctx, record.ID)
		if err != nil {
			return nil, false, err
		}
		details = append(details, HealthRecordDetail{Record: record, Values: values})
	}
	return details, hasMore, nil
}

// CreateHealthRecord 新建成员某日记录，同日已存在时返回 ErrHealthRecordExists。
func (s *Store) CreateHealthRecord(ctx context.Context, memberID int64, date string, actorID int64, values []HealthRecordValue) (*HealthRecordDetail, error) {
	now := Now()
	var recordID int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO health_records
			(member_user_id, record_date, created_by, updated_by, version, created_at, updated_at)
			VALUES (?, ?, ?, ?, 1, ?, ?)`, memberID, date, actorID, actorID, now, now)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE constraint failed") {
				return ErrHealthRecordExists
			}
			return fmt.Errorf("create health record: %w", err)
		}
		recordID, err = res.LastInsertId()
		if err != nil {
			return fmt.Errorf("health record id: %w", err)
		}
		for _, value := range values {
			if _, err := tx.ExecContext(ctx, `INSERT INTO health_record_values
				(record_id, metric_id, primary_value, secondary_value, subtype, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				recordID, value.MetricID, value.Value, value.Secondary, healthNullText(value.Subtype), now, now); err != nil {
				return fmt.Errorf("create health value: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetHealthRecordDetail(ctx, memberID, recordID)
}

// PatchHealthRecord 以版本 CAS 应用字段级变更。
func (s *Store) PatchHealthRecord(ctx context.Context, memberID, recordID, actorID, baseVersion int64, changes []HealthValueChange) (*HealthRecordDetail, error) {
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		record, err := scanHealthRecord(tx.QueryRowContext(ctx,
			`SELECT `+healthRecordColumns+` FROM health_records WHERE id = ? AND member_user_id = ?`, recordID, memberID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHealthRecordDeleted
		}
		if err != nil {
			return fmt.Errorf("read health record for update: %w", err)
		}
		if record.Version != baseVersion {
			return ErrHealthVersionConflict
		}
		now := Now()
		for _, change := range changes {
			switch change.Action {
			case "clear":
				if _, err := tx.ExecContext(ctx,
					`DELETE FROM health_record_values WHERE record_id = ? AND metric_id = ?`,
					recordID, change.MetricID); err != nil {
					return fmt.Errorf("clear health value: %w", err)
				}
			case "set":
				if _, err := tx.ExecContext(ctx, `INSERT INTO health_record_values
					(record_id, metric_id, primary_value, secondary_value, subtype, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT(record_id, metric_id) DO UPDATE SET
						primary_value = excluded.primary_value,
						secondary_value = excluded.secondary_value,
						subtype = excluded.subtype,
						updated_at = excluded.updated_at`,
					recordID, change.MetricID, change.Value, change.Secondary,
					healthNullText(change.Subtype), now, now); err != nil {
					return fmt.Errorf("update health value: %w", err)
				}
			}
		}
		var count int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM health_record_values WHERE record_id = ?`, recordID).Scan(&count); err != nil {
			return fmt.Errorf("count health values: %w", err)
		}
		if count == 0 {
			return ErrHealthEmptyRecord
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE health_records SET version = version + 1, updated_by = ?, updated_at = ? WHERE id = ? AND version = ?`,
			actorID, now, recordID, baseVersion)
		if err != nil {
			return fmt.Errorf("update health record version: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("health record rows affected: %w", err)
		}
		if affected == 0 {
			return ErrHealthVersionConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetHealthRecordDetail(ctx, memberID, recordID)
}

// DeleteHealthRecord 以版本 CAS 删除整条记录。
func (s *Store) DeleteHealthRecord(ctx context.Context, memberID, recordID, baseVersion int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		record, err := scanHealthRecord(tx.QueryRowContext(ctx,
			`SELECT `+healthRecordColumns+` FROM health_records WHERE id = ? AND member_user_id = ?`, recordID, memberID))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrHealthRecordDeleted
		}
		if err != nil {
			return fmt.Errorf("read health record for delete: %w", err)
		}
		if record.Version != baseVersion {
			return ErrHealthVersionConflict
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM health_records WHERE id = ? AND version = ?`, recordID, baseVersion)
		if err != nil {
			return fmt.Errorf("delete health record: %w", err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("health record rows affected: %w", err)
		}
		if affected == 0 {
			return ErrHealthVersionConflict
		}
		return nil
	})
}

func (s *Store) healthRecordValues(ctx context.Context, recordID int64) ([]HealthRecordValue, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT v.metric_id, m.metric_key, v.primary_value, v.secondary_value,
		COALESCE(v.subtype, '')
		FROM health_record_values v
		JOIN health_metrics m ON m.id = v.metric_id
		WHERE v.record_id = ?
		ORDER BY m.scope, m.sort_order, m.id`, recordID)
	if err != nil {
		return nil, fmt.Errorf("read health record values: %w", err)
	}
	defer rows.Close()
	values := make([]HealthRecordValue, 0, 6)
	for rows.Next() {
		var value HealthRecordValue
		var secondary sql.NullInt64
		if err := rows.Scan(&value.MetricID, &value.MetricKey, &value.Value, &secondary, &value.Subtype); err != nil {
			return nil, fmt.Errorf("scan health record value: %w", err)
		}
		if secondary.Valid {
			number := secondary.Int64
			value.Secondary = &number
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func healthNullText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
