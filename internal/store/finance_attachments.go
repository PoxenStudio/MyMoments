package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mymoments/internal/model"
)

const financeAttachmentColumns = `id, entry_id, client_key, storage_key, original_name, mime_type, size_bytes, created_by, created_at`

func scanFinanceAttachment(scanner interface{ Scan(...any) error }) (*model.FinanceAttachment, error) {
	var a model.FinanceAttachment
	var entryID sql.NullInt64
	var clientKey, name sql.NullString
	if err := scanner.Scan(&a.ID, &entryID, &clientKey, &a.StorageKey, &name, &a.MimeType, &a.SizeBytes, &a.CreatedBy, &a.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if entryID.Valid {
		a.EntryID = &entryID.Int64
	}
	a.OriginalName = ""
	if name.Valid {
		a.OriginalName = name.String
	}
	return &a, nil
}

// GetEntryAttachmentByClientKey 按账目与 clientKey 查找已存在附件。
func (s *Store) GetEntryAttachmentByClientKey(ctx context.Context, entryID int64, clientKey string) (*model.FinanceAttachment, error) {
	if clientKey == "" {
		return nil, ErrNotFound
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+financeAttachmentColumns+` FROM finance_entry_attachments WHERE entry_id=? AND client_key=?`, entryID, clientKey)
	return scanFinanceAttachment(row)
}

// CreateEntryAttachment 写入账目附件元数据，校验账目存在与数量上限。
func (s *Store) CreateEntryAttachment(ctx context.Context, a *model.FinanceAttachment, clientKey string, maxCount int) (int64, error) {
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		entryID := int64(0)
		if a.EntryID != nil {
			entryID = *a.EntryID
		}
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entries WHERE id=?`, entryID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entry_attachments WHERE entry_id=?`, entryID).Scan(&count); err != nil {
			return err
		}
		if count >= maxCount {
			return ErrQuotaExceeded
		}
		var pos int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), -1) + 1 FROM finance_entry_attachments WHERE entry_id=?`, entryID).Scan(&pos); err != nil {
			return err
		}
		now := time.Now().Unix()
		key := clientKey
		if key == "" {
			key = ""
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_entry_attachments
			(entry_id, client_key, storage_key, original_name, mime_type, size_bytes, created_by, created_at, position)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entryID, ps2(&key), a.StorageKey, a.OriginalName, a.MimeType, a.SizeBytes, a.CreatedBy, now, pos)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		a.ID = id
		a.CreatedAt = now
		return nil
	})
	return id, err
}

// ListEntryAttachments 返回账目附件元数据。
func (s *Store) ListEntryAttachments(ctx context.Context, entryID int64) ([]model.FinanceAttachment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+financeAttachmentColumns+` FROM finance_entry_attachments WHERE entry_id=? ORDER BY position, id`, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceAttachment, 0)
	for rows.Next() {
		a, err := scanFinanceAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// GetEntryAttachment 按 ID 读取账目附件元数据。
func (s *Store) GetEntryAttachment(ctx context.Context, id int64) (*model.FinanceAttachment, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+financeAttachmentColumns+` FROM finance_entry_attachments WHERE id=?`, id)
	return scanFinanceAttachment(row)
}

// DeleteEntryAttachment 删除账目附件元数据。
func (s *Store) DeleteEntryAttachment(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM finance_entry_attachments WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CountEntryAttachments 统计账目附件数量。
func (s *Store) CountEntryAttachments(ctx context.Context, entryID int64) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entry_attachments WHERE entry_id=?`, entryID).Scan(&n)
	return n, err
}

const recordAttachmentColumns = `id, record_id, storage_key, original_name, mime_type, size_bytes, created_by, created_at`

func scanRecordAttachment(scanner interface{ Scan(...any) error }) (*model.FinanceRecordAttachment, error) {
	var a model.FinanceRecordAttachment
	var name sql.NullString
	if err := scanner.Scan(&a.ID, &a.RecordID, &a.StorageKey, &name, &a.MimeType, &a.SizeBytes, &a.CreatedBy, &a.CreatedAt); err != nil {
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}
	if name.Valid {
		a.OriginalName = name.String
	}
	return &a, nil
}

// CreateRecordAttachment 写入档案附件元数据。
func (s *Store) CreateRecordAttachment(ctx context.Context, a *model.FinanceRecordAttachment, maxCount int) (int64, error) {
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_record_attachments WHERE record_id=?`, a.RecordID).Scan(&count); err != nil {
			return err
		}
		if count >= maxCount {
			return ErrQuotaExceeded
		}
		var pos int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), -1) + 1 FROM finance_record_attachments WHERE record_id=?`, a.RecordID).Scan(&pos); err != nil {
			return err
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_record_attachments
			(record_id, storage_key, original_name, mime_type, size_bytes, created_by, created_at, position)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, a.RecordID, a.StorageKey, a.OriginalName, a.MimeType, a.SizeBytes, a.CreatedBy, now, pos)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		a.ID = id
		a.CreatedAt = now
		return nil
	})
	return id, err
}

// ListRecordAttachments 返回档案附件列表。
func (s *Store) ListRecordAttachments(ctx context.Context, recordID int64) ([]model.FinanceRecordAttachment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+recordAttachmentColumns+` FROM finance_record_attachments WHERE record_id=? ORDER BY position, id`, recordID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceRecordAttachment, 0)
	for rows.Next() {
		a, err := scanRecordAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// GetRecordAttachment 读取单个档案附件。
func (s *Store) GetRecordAttachment(ctx context.Context, id int64) (*model.FinanceRecordAttachment, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+recordAttachmentColumns+` FROM finance_record_attachments WHERE id=?`, id)
	return scanRecordAttachment(row)
}

// DeleteRecordAttachment 删除档案附件元数据。
func (s *Store) DeleteRecordAttachment(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM finance_record_attachments WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
