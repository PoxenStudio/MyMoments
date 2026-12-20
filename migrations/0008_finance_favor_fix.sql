-- 补齐人情往来预置子归类（修复 0004 parent_key 与父类 builtin_key 不一致）
WITH data(parent_key, key, name, sort) AS (VALUES
  ('favor.gift','favor.gift.wedding','婚礼随礼',1),('favor.gift','favor.gift.funeral','白事随礼',2),('favor.gift','favor.gift.milestone','满月/升学/乔迁随礼',3),
  ('favor.redpacket','favor.redpacket.newyear','压岁钱',1),('favor.redpacket','favor.redpacket.give','发红包',2),('favor.redpacket','favor.redpacket.return','回礼红包',3),
  ('favor.in_gift','favor.in_gift.wedding','结婚礼金',1),('favor.in_gift','favor.in_gift.milestone','满月/升学/乔迁礼金',2),('favor.in_gift','favor.in_gift.funeral','白事回礼',3),
  ('favor.in_redpacket','favor.in_redpacket.newyear','压岁钱',1),('favor.in_redpacket','favor.in_redpacket.receive','收红包',2),('favor.in_redpacket','favor.in_redpacket.elders','长辈红包',3)
)
INSERT OR IGNORE INTO finance_categories (applies_to, parent_id, builtin_key, name, sort_order, is_builtin, created_at, updated_at)
SELECT p.applies_to, p.id, d.key, d.name, d.sort, 1, strftime('%s','now'), strftime('%s','now')
FROM data d JOIN finance_categories p ON p.builtin_key = d.parent_key;

-- 重建 finance_entries：借还记录允许保存可选事由 favor_reason
CREATE TABLE finance_entries_new (
  id                    INTEGER PRIMARY KEY,
  book_type             TEXT    NOT NULL CHECK (book_type IN ('personal','family')),
  owner_user_id         INTEGER REFERENCES users(id),
  created_by            INTEGER NOT NULL REFERENCES users(id),
  domain                TEXT    NOT NULL CHECK (domain IN ('family','loan','favor')),
  direction             TEXT    NOT NULL CHECK (direction IN ('expense','income','transfer','borrow','return','favor_in','favor_return')),
  stance                TEXT    CHECK (stance IS NULL OR stance IN ('receivable','payable')),
  category_id           INTEGER REFERENCES finance_categories(id),
  amount_cents          INTEGER NOT NULL CHECK (amount_cents > 0),
  refund_cents          INTEGER NOT NULL DEFAULT 0 CHECK (refund_cents >= 0),
  refund_date           TEXT,
  entry_date            TEXT    NOT NULL,
  entry_time            TEXT,
  payment_method        TEXT,
  beneficiary_user_id   INTEGER REFERENCES users(id),
  merchant              TEXT,
  note                  TEXT,
  festival_key          TEXT,
  object_type           TEXT    CHECK (object_type IS NULL OR object_type IN ('user','contact')),
  object_id             INTEGER,
  favor_reason          TEXT,
  manual_settled_at     INTEGER,
  manual_settled_by     INTEGER REFERENCES users(id),
  source                TEXT    NOT NULL DEFAULT 'manual' CHECK (source IN ('manual','recurring')),
  recurring_template_id INTEGER REFERENCES finance_recurring_templates(id) ON DELETE SET NULL,
  recurring_period_key  TEXT,
  created_at            INTEGER NOT NULL,
  updated_at            INTEGER NOT NULL,
  CHECK (refund_cents <= amount_cents),
  CHECK (
    (domain = 'family' AND direction IN ('expense','income','transfer') AND stance IS NULL AND object_type IS NULL AND object_id IS NULL AND category_id IS NOT NULL AND favor_reason IS NULL)
    OR
    (domain = 'loan' AND book_type = 'family' AND direction IN ('borrow','return') AND stance IS NOT NULL AND category_id IS NULL AND object_type IS NOT NULL AND object_id IS NOT NULL)
    OR
    (domain = 'favor' AND book_type = 'family' AND direction IN ('favor_in','favor_return') AND stance IS NULL AND category_id IS NOT NULL AND object_type IS NOT NULL AND object_id IS NOT NULL AND favor_reason IS NOT NULL)
  ),
  CHECK (book_type = 'family' OR (owner_user_id IS NOT NULL AND domain = 'family')),
  CHECK (festival_key IS NULL OR (domain = 'family' AND direction = 'expense' AND book_type = 'family'))
);

INSERT INTO finance_entries_new (
  id, book_type, owner_user_id, created_by, domain, direction, stance, category_id, amount_cents, refund_cents,
  refund_date, entry_date, entry_time, payment_method, beneficiary_user_id, merchant, note, festival_key,
  object_type, object_id, favor_reason, manual_settled_at, manual_settled_by, source, recurring_template_id,
  recurring_period_key, created_at, updated_at
)
SELECT
  id, book_type, owner_user_id, created_by, domain, direction, stance, category_id, amount_cents, refund_cents,
  refund_date, entry_date, entry_time, payment_method, beneficiary_user_id, merchant, note, festival_key,
  object_type, object_id, favor_reason, manual_settled_at, manual_settled_by, source, recurring_template_id,
  recurring_period_key, created_at, updated_at
FROM finance_entries;

DROP TABLE finance_entries;
ALTER TABLE finance_entries_new RENAME TO finance_entries;

CREATE INDEX idx_fin_entry_date ON finance_entries (entry_date, id);
CREATE INDEX idx_fin_entry_book ON finance_entries (book_type, owner_user_id, entry_date, id);
CREATE INDEX idx_fin_entry_cat ON finance_entries (category_id, entry_date);
CREATE INDEX idx_fin_entry_domain ON finance_entries (domain, direction, entry_date);
CREATE INDEX idx_fin_entry_festival ON finance_entries (festival_key, entry_date);
CREATE INDEX idx_fin_entry_creator ON finance_entries (created_by, entry_date);
CREATE INDEX idx_fin_entry_object ON finance_entries (object_type, object_id, entry_date);
CREATE UNIQUE INDEX idx_fin_entry_recurring ON finance_entries (recurring_template_id, recurring_period_key) WHERE recurring_template_id IS NOT NULL;
