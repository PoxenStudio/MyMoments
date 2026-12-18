package store

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

// RecordCategory 是账务档案预置类别。
type RecordCategory struct {
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Icon       *string `json:"icon"`
	IsDisabled bool    `json:"isDisabled"`
	SortOrder  int     `json:"sortOrder"`
}

const financeRecordColumns = `r.id, r.category_key, r.name, r.content, r.note, r.visibility, r.sort_order,
	r.created_by, r.updated_by, r.created_at, r.updated_at`

func scanFinanceRecord(scanner interface{ Scan(...any) error }) (*model.FinanceRecord, error) {
	var r model.FinanceRecord
	var note sql.NullString
	if err := scanner.Scan(&r.ID, &r.CategoryKey, &r.Name, &r.Content, &note, &r.Visibility, &r.SortOrder,
		&r.CreatedBy, &r.UpdatedBy, &r.CreatedAt, &r.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r.Note = ps(note)
	r.Attachments = []model.FinanceRecordAttachment{}
	return &r, nil
}

// ListFinanceRecordCategories 返回档案预置类别。
func (s *Store) ListFinanceRecordCategories(ctx context.Context) ([]RecordCategory, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT key, name, icon, is_disabled, sort_order FROM finance_record_categories ORDER BY sort_order, key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RecordCategory, 0)
	for rows.Next() {
		var c RecordCategory
		var icon sql.NullString
		var disabled int
		if err := rows.Scan(&c.Key, &c.Name, &icon, &disabled, &c.SortOrder); err != nil {
			return nil, err
		}
		c.Icon = ps(icon)
		c.IsDisabled = disabled != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateFinanceRecordCategory 修改预置类别名称、启停与排序（不可删除）。
func (s *Store) UpdateFinanceRecordCategory(ctx context.Context, key string, name *string, isDisabled *bool, sortOrder *int, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var curName string
		var curDisabled, curSort int
		err := tx.QueryRowContext(ctx, `SELECT name, is_disabled, sort_order FROM finance_record_categories WHERE key = ?`, key).Scan(&curName, &curDisabled, &curSort)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if name != nil {
			curName = *name
		}
		if isDisabled != nil {
			curDisabled = boolInt(*isDisabled)
		}
		if sortOrder != nil {
			curSort = *sortOrder
		}
		if _, err := tx.ExecContext(ctx, `UPDATE finance_record_categories SET name=?, is_disabled=?, sort_order=?, updated_at=? WHERE key=?`,
			curName, curDisabled, curSort, time.Now().Unix(), key); err != nil {
			return err
		}
		if audit != nil {
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListFinanceRecords 返回当前用户可读的档案列表（内容在调用方掩码）。
func (s *Store) ListFinanceRecords(ctx context.Context, privileged bool, categoryKey, keyword, visibility string) ([]model.FinanceRecord, error) {
	where := []string{"1=1"}
	args := []any{}
	if !privileged {
		where = append(where, "r.visibility = 'family'")
	}
	if categoryKey != "" {
		where = append(where, "r.category_key = ?")
		args = append(args, categoryKey)
	}
	if visibility != "" && privileged {
		where = append(where, "r.visibility = ?")
		args = append(args, visibility)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, "(r.name LIKE ? OR COALESCE(r.note, '') LIKE ?)")
		args = append(args, like, like)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+financeRecordColumns+` FROM finance_records r WHERE `+strings.Join(where, " AND ")+`
		ORDER BY r.category_key, r.sort_order, r.id DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceRecord, 0)
	for rows.Next() {
		r, err := scanFinanceRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		atts, err := s.ListRecordAttachments(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Attachments = atts
	}
	return out, nil
}

// GetFinanceRecord 读取单条档案与附件。
func (s *Store) GetFinanceRecord(ctx context.Context, id int64) (*model.FinanceRecord, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+financeRecordColumns+` FROM finance_records r WHERE r.id = ?`, id)
	r, err := scanFinanceRecord(row)
	if err != nil {
		return nil, err
	}
	atts, err := s.ListRecordAttachments(ctx, id)
	if err != nil {
		return nil, err
	}
	r.Attachments = atts
	return r, nil
}

// CreateFinanceRecord 创建档案，校验总数不超过 200。
func (s *Store) CreateFinanceRecord(ctx context.Context, r *model.FinanceRecord, audit *AuditEntry) (int64, error) {
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_records`).Scan(&count); err != nil {
			return err
		}
		if count >= finance.MaxRecords {
			return ErrQuotaExceeded
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_records
			(category_key, name, content, note, visibility, sort_order, created_by, updated_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.CategoryKey, r.Name, r.Content, ps2(r.Note), r.Visibility, r.SortOrder, r.CreatedBy, r.CreatedBy, now, now)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		r.ID = id
		if audit != nil {
			audit.TargetID = &id
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// UpdateFinanceRecord 更新档案。
func (s *Store) UpdateFinanceRecord(ctx context.Context, r *model.FinanceRecord, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `UPDATE finance_records SET category_key=?, name=?, content=?, note=?, visibility=?, sort_order=?, updated_by=?, updated_at=? WHERE id=?`,
			r.CategoryKey, r.Name, r.Content, ps2(r.Note), r.Visibility, r.SortOrder, r.UpdatedBy, now, r.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if audit != nil {
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteFinanceRecord 删除档案（附件元数据级联删除）。
func (s *Store) DeleteFinanceRecord(ctx context.Context, id int64, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM finance_records WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if audit != nil {
			tid := id
			audit.TargetID = &tid
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

func logRecordWarn(msg string, args ...any) {
	slog.Warn(msg, args...)
}
