package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

var (
	ErrBuiltinCategory   = errors.New("builtin category")
	ErrCategoryInUse     = errors.New("category in use")
	ErrCategoryHasChild  = errors.New("category has children")
	ErrCategoryConflict  = errors.New("category conflict")
	ErrCategoryBadTarget = errors.New("invalid migration target")
)

const financeCategoryColumns = `id, applies_to, parent_id, builtin_key, name, icon, color, sort_order, is_builtin, is_disabled`

func scanFinanceCategory(scanner interface{ Scan(...any) error }) (*model.FinanceCategory, error) {
	var c model.FinanceCategory
	var parent sql.NullInt64
	var builtin, icon, color sql.NullString
	var isBuiltin, isDisabled int
	if err := scanner.Scan(&c.ID, &c.AppliesTo, &parent, &builtin, &c.Name, &icon, &color, &c.SortOrder, &isBuiltin, &isDisabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if parent.Valid {
		c.ParentID = &parent.Int64
	}
	c.BuiltinKey = ps(builtin)
	c.Icon = ps(icon)
	c.Color = ps(color)
	c.IsBuiltin = isBuiltin != 0
	c.IsDisabled = isDisabled != 0
	return &c, nil
}

// ListFinanceCategories 返回未删除的归类树（顶层含子级），并标记个人常用。
func (s *Store) ListFinanceCategories(ctx context.Context, userID int64) ([]model.FinanceCategory, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+financeCategoryColumns+` FROM finance_categories
		WHERE deleted_at IS NULL ORDER BY applies_to, parent_id IS NOT NULL, sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all := make([]model.FinanceCategory, 0)
	for rows.Next() {
		c, err := scanFinanceCategory(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	pinnedIDs, pinnedKeys, hasPrefs, err := s.categoryPrefs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !hasPrefs {
		for _, k := range finance.DefaultPinnedKeys {
			pinnedKeys[k] = true
		}
	}
	childByParent := map[int64][]model.FinanceCategory{}
	ids := map[int64]bool{}
	for _, c := range all {
		ids[c.ID] = true
	}
	top := make([]model.FinanceCategory, 0)
	childIndex := map[int64]int{}
	for i := range all {
		c := all[i]
		c.Pinned = pinnedIDs[c.ID] || (c.BuiltinKey != nil && pinnedKeys[*c.BuiltinKey])
		if c.ParentID != nil && ids[*c.ParentID] {
			childByParent[*c.ParentID] = append(childByParent[*c.ParentID], c)
			continue
		}
		childIndex[c.ID] = len(top)
		c.Children = []model.FinanceCategory{}
		top = append(top, c)
	}
	for parentID, children := range childByParent {
		for _, child := range children {
			if idx, ok := childIndex[parentID]; ok {
				top[idx].Children = append(top[idx].Children, child)
			}
		}
	}
	return top, nil
}

// PinnedCategoryIDs 按个人偏好顺序返回常用归类 ID（未设置偏好时用默认集合）。
func (s *Store) PinnedCategoryIDs(ctx context.Context, userID int64) ([]int64, error) {
	_, _, hasPrefs, err := s.categoryPrefs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if hasPrefs {
		rows, err := s.DB.QueryContext(ctx, `SELECT p.category_id FROM finance_category_prefs p
			JOIN finance_categories c ON c.id = p.category_id
			WHERE p.user_id = ? AND p.pinned = 1 AND c.deleted_at IS NULL AND c.is_disabled = 0
			ORDER BY p.sort_order, p.category_id`, userID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		ids := make([]int64, 0, 8)
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		return ids, rows.Err()
	}
	keys := make([]any, 0, len(finance.DefaultPinnedKeys))
	for _, k := range finance.DefaultPinnedKeys {
		keys = append(keys, k)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, COALESCE(builtin_key, '') FROM finance_categories
		WHERE deleted_at IS NULL AND is_disabled = 0 AND builtin_key IN (`+
		strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")+`)`, keys...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKey := map[string]int64{}
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		byKey[key] = id
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ordered := make([]int64, 0, len(finance.DefaultPinnedKeys))
	for _, k := range finance.DefaultPinnedKeys {
		if id, ok := byKey[k]; ok {
			ordered = append(ordered, id)
		}
	}
	return ordered, nil
}

func (s *Store) categoryPrefs(ctx context.Context, userID int64) (map[int64]bool, map[string]bool, bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.category_id, COALESCE(c.builtin_key, ''), p.pinned
		FROM finance_category_prefs p JOIN finance_categories c ON c.id = p.category_id
		WHERE p.user_id = ? ORDER BY p.sort_order, p.category_id`, userID)
	if err != nil {
		return nil, nil, false, err
	}
	defer rows.Close()
	ids := map[int64]bool{}
	keys := map[string]bool{}
	has := false
	for rows.Next() {
		var id int64
		var key string
		var pinned int
		if err := rows.Scan(&id, &key, &pinned); err != nil {
			return nil, nil, false, err
		}
		has = true
		if pinned != 0 {
			ids[id] = true
		}
		if pinned != 0 && key != "" {
			keys[key] = true
		}
	}
	return ids, keys, has, rows.Err()
}

// GetFinanceCategory 按 ID 返回归类（含停用，不含已删除）。
func (s *Store) GetFinanceCategory(ctx context.Context, id int64) (*model.FinanceCategory, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+financeCategoryColumns+` FROM finance_categories WHERE id = ? AND deleted_at IS NULL`, id)
	return scanFinanceCategory(row)
}

// CreateFinanceCategory 新增自定义归类，校验层级、方向与重名。
func (s *Store) CreateFinanceCategory(ctx context.Context, c *model.FinanceCategory, createdBy int64, audit *AuditEntry) (int64, error) {
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		if err := validateCategoryTx(ctx, tx, c, 0); err != nil {
			return err
		}
		now := time.Now().Unix()
		var parent any
		if c.ParentID != nil {
			parent = *c.ParentID
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_categories
			(applies_to, parent_id, name, icon, color, sort_order, is_builtin, is_disabled, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`,
			c.AppliesTo, parent, c.Name, ps2(c.Icon), ps2(c.Color), c.SortOrder, boolInt(c.IsDisabled), createdBy, now, now)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrCategoryConflict
			}
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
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

func validateCategoryTx(ctx context.Context, tx *sql.Tx, c *model.FinanceCategory, excludeID int64) error {
	switch c.AppliesTo {
	case "expense", "income", "transfer", "favor_in", "favor_out":
	default:
		return ErrCategoryConflict
	}
	if c.Name == "" || len([]rune(c.Name)) > 10 {
		return ErrCategoryConflict
	}
	if c.ParentID != nil {
		var parentParent sql.NullInt64
		var parentApplies string
		err := tx.QueryRowContext(ctx, `SELECT applies_to, parent_id FROM finance_categories WHERE id = ? AND deleted_at IS NULL`, *c.ParentID).Scan(&parentApplies, &parentParent)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrCategoryConflict
		}
		if err != nil {
			return err
		}
		if parentParent.Valid || parentApplies != c.AppliesTo {
			return ErrCategoryConflict
		}
	}
	var dup int
	var err error
	if c.ParentID == nil {
		err = tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_categories WHERE applies_to = ? AND parent_id IS NULL AND name = ? AND deleted_at IS NULL AND id <> ?`, c.AppliesTo, c.Name, excludeID).Scan(&dup)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_categories WHERE applies_to = ? AND parent_id = ? AND name = ? AND deleted_at IS NULL AND id <> ?`, c.AppliesTo, *c.ParentID, c.Name, excludeID).Scan(&dup)
	}
	if err != nil {
		return err
	}
	if dup > 0 {
		return ErrCategoryConflict
	}
	return nil
}

// UpdateFinanceCategory 更新归类名称、图标、颜色、排序与启停。
func (s *Store) UpdateFinanceCategory(ctx context.Context, c *model.FinanceCategory, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var applies string
		var parent sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT applies_to, parent_id FROM finance_categories WHERE id = ? AND deleted_at IS NULL`, c.ID).Scan(&applies, &parent); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		check := model.FinanceCategory{AppliesTo: applies, ParentID: c.ParentID, Name: c.Name}
		if parent.Valid {
			check.ParentID = &parent.Int64
		}
		if err := validateCategoryTx(ctx, tx, &check, c.ID); err != nil {
			return err
		}
		now := time.Now().Unix()
		if _, err := tx.ExecContext(ctx, `UPDATE finance_categories SET name=?, icon=?, color=?, sort_order=?, is_disabled=?, updated_at=? WHERE id=?`,
			c.Name, ps2(c.Icon), ps2(c.Color), c.SortOrder, boolInt(c.IsDisabled), now, c.ID); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrCategoryConflict
			}
			return err
		}
		if c.IsDisabled {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_categories SET is_disabled=1, updated_at=? WHERE parent_id=? AND deleted_at IS NULL`, now, c.ID); err != nil {
				return err
			}
		}
		if audit != nil {
			id := c.ID
			audit.TargetID = &id
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// CountCategoryUsage 返回引用该归类的账目与周期模板数量。
func (s *Store) CountCategoryUsage(ctx context.Context, id int64) (int64, int64, error) {
	var entries, templates int64
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entries WHERE category_id = ?`, id).Scan(&entries); err != nil {
		return 0, 0, err
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_recurring_templates WHERE category_id = ?`, id).Scan(&templates); err != nil {
		return 0, 0, err
	}
	return entries, templates, nil
}

// DeleteFinanceCategory 删除自定义归类；有引用时必须提供同方向迁移目标。
func (s *Store) DeleteFinanceCategory(ctx context.Context, id int64, migrateTo *int64, audit *AuditEntry) (int64, error) {
	var affected int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var builtin int
		var applies string
		if err := tx.QueryRowContext(ctx, `SELECT applies_to, is_builtin FROM finance_categories WHERE id = ? AND deleted_at IS NULL`, id).Scan(&applies, &builtin); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if builtin != 0 {
			return ErrBuiltinCategory
		}
		var children int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_categories WHERE parent_id = ? AND deleted_at IS NULL`, id).Scan(&children); err != nil {
			return err
		}
		if children > 0 {
			return ErrCategoryHasChild
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entries WHERE category_id = ?`, id).Scan(&affected); err != nil {
			return err
		}
		var tplCount int64
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_recurring_templates WHERE category_id = ?`, id).Scan(&tplCount); err != nil {
			return err
		}
		if affected > 0 || tplCount > 0 {
			if migrateTo == nil || *migrateTo == id {
				return ErrCategoryInUse
			}
			var targetApplies string
			var targetParent sql.NullInt64
			if err := tx.QueryRowContext(ctx, `SELECT applies_to, parent_id FROM finance_categories WHERE id = ? AND deleted_at IS NULL`, *migrateTo).Scan(&targetApplies, &targetParent); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrCategoryBadTarget
				}
				return err
			}
			if targetApplies != applies {
				return ErrCategoryBadTarget
			}
			var selfParent sql.NullInt64
			if err := tx.QueryRowContext(ctx, `SELECT parent_id FROM finance_categories WHERE id = ?`, id).Scan(&selfParent); err != nil {
				return err
			}
			if selfParent.Valid != targetParent.Valid {
				return ErrCategoryBadTarget
			}
			now := time.Now().Unix()
			if _, err := tx.ExecContext(ctx, `UPDATE finance_entries SET category_id=?, updated_at=? WHERE category_id=?`, *migrateTo, now, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE finance_recurring_templates SET category_id=?, updated_at=? WHERE category_id=?`, *migrateTo, now, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM finance_budget_excluded_categories WHERE category_id=?`, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM finance_category_prefs WHERE category_id=?`, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM finance_categories WHERE id=?`, id)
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
	return affected, err
}

// CategoryPref 是个人常用归类排序项。
type CategoryPref struct {
	CategoryID int64 `json:"categoryId"`
	Pinned     bool  `json:"pinned"`
	SortOrder  int   `json:"sortOrder"`
}

// PutCategoryPrefs 覆盖保存个人常用归类（最多 8 条）。
func (s *Store) PutCategoryPrefs(ctx context.Context, userID int64, prefs []CategoryPref) error {
	if len(prefs) > finance.MaxPinnedCats {
		return ErrCategoryConflict
	}
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		keep := map[int64]bool{}
		for i, p := range prefs {
			var cnt int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_categories WHERE id=? AND deleted_at IS NULL`, p.CategoryID).Scan(&cnt); err != nil {
				return err
			}
			if cnt == 0 {
				return ErrCategoryBadTarget
			}
			keep[p.CategoryID] = true
			order := p.SortOrder
			if order == 0 {
				order = i + 1
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO finance_category_prefs (user_id, category_id, pinned, sort_order, created_at)
				VALUES (?, ?, ?, ?, ?) ON CONFLICT(user_id, category_id) DO UPDATE SET pinned=excluded.pinned, sort_order=excluded.sort_order`,
				userID, p.CategoryID, boolInt(p.Pinned), order, now); err != nil {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT category_id FROM finance_category_prefs WHERE user_id = ?`, userID)
		if err != nil {
			return err
		}
		remove := make([]int64, 0)
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			if !keep[id] {
				remove = append(remove, id)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range remove {
			if _, err := tx.ExecContext(ctx, `DELETE FROM finance_category_prefs WHERE user_id = ? AND category_id = ?`, userID, id); err != nil {
				return err
			}
		}
		return nil
	})
}
