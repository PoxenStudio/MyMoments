ALTER TABLE users ADD COLUMN finance_view_household INTEGER NOT NULL DEFAULT 0;
ALTER TABLE contacts ADD COLUMN deleted_at INTEGER;
CREATE INDEX idx_contacts_deleted ON contacts (deleted_at);

CREATE TABLE finance_categories (
  id          INTEGER PRIMARY KEY,
  applies_to  TEXT    NOT NULL CHECK (applies_to IN ('expense','income','transfer','favor_in','favor_out')),
  parent_id   INTEGER REFERENCES finance_categories(id),
  builtin_key TEXT    UNIQUE,
  name        TEXT    NOT NULL,
  icon        TEXT,
  color       TEXT,
  sort_order  INTEGER NOT NULL DEFAULT 0,
  is_builtin  INTEGER NOT NULL DEFAULT 0,
  is_disabled INTEGER NOT NULL DEFAULT 0,
  deleted_at  INTEGER,
  created_by  INTEGER REFERENCES users(id),
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);
CREATE INDEX idx_fin_cat_scope ON finance_categories (applies_to, parent_id, sort_order);
CREATE INDEX idx_fin_cat_parent ON finance_categories (parent_id);

CREATE TABLE finance_category_prefs (
  user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  category_id INTEGER NOT NULL REFERENCES finance_categories(id) ON DELETE CASCADE,
  pinned      INTEGER NOT NULL DEFAULT 0,
  sort_order  INTEGER NOT NULL DEFAULT 0,
  created_at  INTEGER NOT NULL,
  PRIMARY KEY (user_id, category_id)
);

CREATE TABLE finance_recurring_templates (
  id                 INTEGER PRIMARY KEY,
  name               TEXT    NOT NULL,
  book_type          TEXT    NOT NULL DEFAULT 'family' CHECK (book_type IN ('personal','family')),
  owner_user_id      INTEGER REFERENCES users(id),
  created_by         INTEGER NOT NULL REFERENCES users(id),
  direction          TEXT    NOT NULL CHECK (direction IN ('expense','income','transfer')),
  category_id        INTEGER NOT NULL REFERENCES finance_categories(id),
  amount_cents       INTEGER NOT NULL CHECK (amount_cents > 0),
  payment_method     TEXT,
  beneficiary_user_id INTEGER REFERENCES users(id),
  recur_unit         TEXT    NOT NULL CHECK (recur_unit IN ('day','week','month','quarter','year')),
  interval_n         INTEGER NOT NULL DEFAULT 1 CHECK (interval_n > 0),
  weekday            INTEGER,
  day_of_month       INTEGER,
  month_of_year      INTEGER,
  start_date         TEXT    NOT NULL,
  end_type           TEXT    NOT NULL DEFAULT 'never' CHECK (end_type IN ('never','until_date','count')),
  end_date           TEXT,
  max_occurrences    INTEGER,
  auto_post          INTEGER NOT NULL DEFAULT 1,
  reminder_offset_days INTEGER NOT NULL DEFAULT 0,
  note               TEXT,
  status             TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused')),
  paused_at          INTEGER,
  resume_floor_date  TEXT,
  last_error         TEXT,
  last_attempt_at    INTEGER,
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL
);
CREATE INDEX idx_fin_rec_creator ON finance_recurring_templates (created_by);
CREATE INDEX idx_fin_rec_status ON finance_recurring_templates (status);

CREATE TABLE finance_recurring_skips (
  template_id INTEGER NOT NULL REFERENCES finance_recurring_templates(id) ON DELETE CASCADE,
  period_key  TEXT    NOT NULL,
  skipped_at  INTEGER NOT NULL,
  skipped_by  INTEGER REFERENCES users(id),
  reason      TEXT    NOT NULL,
  PRIMARY KEY (template_id, period_key)
);

CREATE TABLE finance_entries (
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
    (domain = 'loan' AND book_type = 'family' AND direction IN ('borrow','return') AND stance IS NOT NULL AND category_id IS NULL AND object_type IS NOT NULL AND object_id IS NOT NULL AND favor_reason IS NULL)
    OR
    (domain = 'favor' AND book_type = 'family' AND direction IN ('favor_in','favor_return') AND stance IS NULL AND category_id IS NOT NULL AND object_type IS NOT NULL AND object_id IS NOT NULL AND favor_reason IS NOT NULL)
  ),
  CHECK (book_type = 'family' OR (owner_user_id IS NOT NULL AND domain = 'family')),
  CHECK (festival_key IS NULL OR (domain = 'family' AND direction = 'expense' AND book_type = 'family'))
);
CREATE INDEX idx_fin_entry_date ON finance_entries (entry_date, id);
CREATE INDEX idx_fin_entry_book ON finance_entries (book_type, owner_user_id, entry_date, id);
CREATE INDEX idx_fin_entry_cat ON finance_entries (category_id, entry_date);
CREATE INDEX idx_fin_entry_domain ON finance_entries (domain, direction, entry_date);
CREATE INDEX idx_fin_entry_festival ON finance_entries (festival_key, entry_date);
CREATE INDEX idx_fin_entry_creator ON finance_entries (created_by, entry_date);
CREATE INDEX idx_fin_entry_object ON finance_entries (object_type, object_id, entry_date);
CREATE UNIQUE INDEX idx_fin_entry_recurring ON finance_entries (recurring_template_id, recurring_period_key) WHERE recurring_template_id IS NOT NULL;

CREATE TABLE finance_entry_tags (
  entry_id INTEGER NOT NULL REFERENCES finance_entries(id) ON DELETE CASCADE,
  tag      TEXT    NOT NULL,
  PRIMARY KEY (entry_id, tag)
);
CREATE INDEX idx_fin_tag ON finance_entry_tags (tag, entry_id);

CREATE TABLE finance_entry_todo_links (
  id             INTEGER PRIMARY KEY,
  entry_id       INTEGER NOT NULL REFERENCES finance_entries(id) ON DELETE CASCADE,
  member_user_id INTEGER NOT NULL REFERENCES users(id),
  task_id        INTEGER NOT NULL UNIQUE REFERENCES tasks(id) ON DELETE CASCADE,
  settled_by     INTEGER REFERENCES users(id),
  settled_at     INTEGER,
  created_at     INTEGER NOT NULL,
  UNIQUE (entry_id, member_user_id)
);
CREATE INDEX idx_fin_todo_entry ON finance_entry_todo_links (entry_id);

CREATE TABLE finance_entry_attachments (
  id            INTEGER PRIMARY KEY,
  entry_id      INTEGER NOT NULL REFERENCES finance_entries(id) ON DELETE CASCADE,
  client_key    TEXT,
  storage_key   TEXT    NOT NULL UNIQUE,
  original_name TEXT,
  mime_type     TEXT    NOT NULL,
  size_bytes    INTEGER NOT NULL,
  created_by    INTEGER NOT NULL REFERENCES users(id),
  created_at    INTEGER NOT NULL,
  position      INTEGER NOT NULL DEFAULT 0,
  UNIQUE (entry_id, client_key)
);
CREATE INDEX idx_fin_att_entry ON finance_entry_attachments (entry_id);

CREATE TABLE finance_exchange_links (
  id              INTEGER PRIMARY KEY,
  target_entry_id INTEGER NOT NULL REFERENCES finance_entries(id) ON DELETE CASCADE,
  source_entry_id INTEGER REFERENCES finance_entries(id) ON DELETE CASCADE,
  amount_cents    INTEGER NOT NULL CHECK (amount_cents > 0),
  is_manual       INTEGER NOT NULL DEFAULT 0,
  created_by      INTEGER NOT NULL REFERENCES users(id),
  created_at      INTEGER NOT NULL,
  UNIQUE (target_entry_id, source_entry_id)
);
CREATE UNIQUE INDEX idx_fin_exchange_source ON finance_exchange_links (source_entry_id) WHERE source_entry_id IS NOT NULL;
CREATE INDEX idx_fin_exchange_target ON finance_exchange_links (target_entry_id);

CREATE TABLE finance_budget_settings (
  id               INTEGER PRIMARY KEY CHECK (id = 1),
  base_budget_cents INTEGER NOT NULL DEFAULT 0,
  enabled          INTEGER NOT NULL DEFAULT 0,
  reminders_enabled INTEGER NOT NULL DEFAULT 1,
  updated_by       INTEGER REFERENCES users(id),
  updated_at       INTEGER NOT NULL
);
INSERT INTO finance_budget_settings (id, base_budget_cents, enabled, reminders_enabled, updated_at) VALUES (1, 0, 0, 1, strftime('%s','now'));

CREATE TABLE finance_budget_excluded_categories (
  category_id INTEGER PRIMARY KEY REFERENCES finance_categories(id) ON DELETE CASCADE,
  created_by  INTEGER REFERENCES users(id),
  created_at  INTEGER NOT NULL
);

CREATE TABLE finance_budget_festival_settings (
  festival_key         TEXT PRIMARY KEY,
  enabled              INTEGER NOT NULL DEFAULT 0,
  default_amount_cents INTEGER NOT NULL DEFAULT 0 CHECK (default_amount_cents >= 0),
  updated_by           INTEGER REFERENCES users(id),
  updated_at           INTEGER NOT NULL
);
INSERT INTO finance_budget_festival_settings (festival_key, enabled, default_amount_cents, updated_at) VALUES
  ('spring_festival', 1, 0, strftime('%s','now')),
  ('mid_autumn', 1, 0, strftime('%s','now')),
  ('national_day', 1, 0, strftime('%s','now')),
  ('labor_day', 1, 0, strftime('%s','now')),
  ('new_year', 0, 0, strftime('%s','now')),
  ('qingming', 0, 0, strftime('%s','now')),
  ('dragon_boat', 0, 0, strftime('%s','now')),
  ('children_day', 0, 0, strftime('%s','now')),
  ('school_season', 0, 0, strftime('%s','now')),
  ('double_eleven', 0, 0, strftime('%s','now'));

CREATE TABLE finance_budget_months (
  year       INTEGER NOT NULL,
  month      INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12),
  base_cents INTEGER NOT NULL DEFAULT 0,
  updated_by INTEGER REFERENCES users(id),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (year, month)
);

CREATE TABLE finance_budget_month_festivals (
  year         INTEGER NOT NULL,
  month        INTEGER NOT NULL CHECK (month BETWEEN 1 AND 12),
  festival_key TEXT    NOT NULL REFERENCES finance_budget_festival_settings(festival_key),
  enabled      INTEGER NOT NULL DEFAULT 1,
  amount_cents INTEGER NOT NULL DEFAULT 0 CHECK (amount_cents >= 0),
  updated_by   INTEGER REFERENCES users(id),
  updated_at   INTEGER NOT NULL,
  PRIMARY KEY (year, month, festival_key)
);

CREATE TABLE finance_savings_goals (
  id               INTEGER PRIMARY KEY,
  owner_user_id    INTEGER NOT NULL REFERENCES users(id),
  created_by       INTEGER NOT NULL REFERENCES users(id),
  name             TEXT    NOT NULL,
  target_cents     INTEGER NOT NULL CHECK (target_cents > 0),
  cycle            TEXT    NOT NULL DEFAULT 'once' CHECK (cycle IN ('once','weekly','monthly','yearly')),
  per_period_cents INTEGER NOT NULL CHECK (per_period_cents > 0),
  start_date       TEXT    NOT NULL,
  end_type         TEXT    NOT NULL DEFAULT 'target' CHECK (end_type IN ('target','date','never')),
  end_date         TEXT,
  icon             TEXT,
  color            TEXT,
  visibility       TEXT    NOT NULL DEFAULT 'private' CHECK (visibility IN ('private','family')),
  note             TEXT,
  status           TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('active','ended')),
  ended_at         INTEGER,
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL
);
CREATE INDEX idx_fin_goal_owner ON finance_savings_goals (owner_user_id, status);

CREATE TABLE finance_savings_periods (
  id            INTEGER PRIMARY KEY,
  goal_id       INTEGER NOT NULL REFERENCES finance_savings_goals(id) ON DELETE CASCADE,
  period_key    TEXT    NOT NULL,
  period_start  TEXT    NOT NULL,
  period_end    TEXT    NOT NULL,
  target_cents  INTEGER NOT NULL CHECK (target_cents > 0),
  status        TEXT    NOT NULL DEFAULT 'active' CHECK (status IN ('planned','active','achieved','exceeded','missed')),
  manual_status TEXT    CHECK (manual_status IS NULL OR manual_status IN ('achieved','missed')),
  manual_by     INTEGER REFERENCES users(id),
  manual_at     INTEGER,
  finalized_at  INTEGER,
  grace_until   INTEGER,
  locked_at     INTEGER,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL,
  UNIQUE (goal_id, period_key)
);
CREATE INDEX idx_fin_period_goal ON finance_savings_periods (goal_id, period_start);

CREATE TABLE finance_savings_deposits (
  id                INTEGER PRIMARY KEY,
  goal_id           INTEGER NOT NULL REFERENCES finance_savings_goals(id) ON DELETE CASCADE,
  period_id         INTEGER REFERENCES finance_savings_periods(id) ON DELETE SET NULL,
  entry_id          INTEGER NOT NULL REFERENCES finance_entries(id) ON DELETE CASCADE,
  depositor_user_id INTEGER NOT NULL REFERENCES users(id),
  amount_cents      INTEGER NOT NULL CHECK (amount_cents > 0),
  created_at        INTEGER NOT NULL
);
CREATE INDEX idx_fin_deposit_entry ON finance_savings_deposits (entry_id);
CREATE INDEX idx_fin_deposit_goal ON finance_savings_deposits (goal_id, period_id);

CREATE TABLE finance_records (
  id           INTEGER PRIMARY KEY,
  category_key TEXT    NOT NULL,
  name         TEXT    NOT NULL,
  content      TEXT    NOT NULL,
  note         TEXT,
  visibility   TEXT    NOT NULL DEFAULT 'finance' CHECK (visibility IN ('finance','family')),
  sort_order   INTEGER NOT NULL DEFAULT 0,
  created_by   INTEGER NOT NULL REFERENCES users(id),
  updated_by   INTEGER NOT NULL REFERENCES users(id),
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
);
CREATE INDEX idx_fin_record_cat ON finance_records (category_key, sort_order);

CREATE TABLE finance_record_attachments (
  id            INTEGER PRIMARY KEY,
  record_id     INTEGER NOT NULL REFERENCES finance_records(id) ON DELETE CASCADE,
  storage_key   TEXT    NOT NULL UNIQUE,
  original_name TEXT,
  mime_type     TEXT    NOT NULL,
  size_bytes    INTEGER NOT NULL,
  created_by    INTEGER NOT NULL REFERENCES users(id),
  created_at    INTEGER NOT NULL,
  position      INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_fin_record_att ON finance_record_attachments (record_id);

CREATE TABLE audit_logs (
  id            INTEGER PRIMARY KEY,
  actor_user_id INTEGER REFERENCES users(id),
  action        TEXT    NOT NULL,
  target_type   TEXT    NOT NULL,
  target_id     INTEGER,
  summary       TEXT,
  metadata      TEXT,
  request_id    TEXT,
  created_at    INTEGER NOT NULL
);
CREATE INDEX idx_audit_created ON audit_logs (created_at);
CREATE INDEX idx_audit_target ON audit_logs (target_type, target_id);

INSERT INTO finance_categories (applies_to, builtin_key, name, icon, sort_order, is_builtin, created_at, updated_at) VALUES
  ('expense','exp.food','餐饮','bowl',1,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.home','居住','home',2,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.transport','交通','car',3,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.comm','通讯','signal',4,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.daily','日用','bag',5,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.clothes','服饰','hanger',6,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.health','医疗健康','medical',7,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.education','教育','book',8,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.child','育儿','stroller',9,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.social','人情往来','gift',10,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.redpacket','红包','redpacket',11,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.cashgift','礼金','envelope',12,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.parents','赡养父母','people',13,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.fun','娱乐','music',14,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.beauty','美容理发','scissors',15,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.pet','宠物','paw',16,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.digital','数码家电','monitor',17,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.insurance','保险','shield',18,1,strftime('%s','now'),strftime('%s','now')),
  ('expense','exp.other','其他','dots',19,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.salary','工资','badge',1,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.bonus','奖金','medal',2,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.business','经营副业','shop',3,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.invest','投资理财','chart',4,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.social','社保公积金','card',5,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.refund','报销退款','return',6,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.redpacket','红包','redpacket',7,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.cashgift','礼金','envelope',8,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.family','亲属支持','people',9,1,strftime('%s','now'),strftime('%s','now')),
  ('income','inc.other','其他收入','dots',10,1,strftime('%s','now'),strftime('%s','now')),
  ('transfer','tr.main','内部转账','transfer',1,1,strftime('%s','now'),strftime('%s','now')),
  ('favor_out','favor.gift','礼金','envelope',1,1,strftime('%s','now'),strftime('%s','now')),
  ('favor_out','favor.redpacket','红包','redpacket',2,1,strftime('%s','now'),strftime('%s','now')),
  ('favor_in','favor.in_gift','礼金','envelope',1,1,strftime('%s','now'),strftime('%s','now')),
  ('favor_in','favor.in_redpacket','红包','redpacket',2,1,strftime('%s','now'),strftime('%s','now'));

WITH data(parent_key, key, name, sort) AS (VALUES
  ('exp.food','exp.food.breakfast','早餐',1),('exp.food','exp.food.lunch','午餐',2),('exp.food','exp.food.dinner','晚餐',3),
  ('exp.food','exp.food.takeout','外卖',4),('exp.food','exp.food.grocery','买菜/生鲜',5),('exp.food','exp.food.snack','零食饮料',6),
  ('exp.food','exp.food.alcohol','烟酒',7),('exp.food','exp.food.dining','聚餐请客',8),
  ('exp.home','exp.home.mortgage','房贷',1),('exp.home','exp.home.rent','房租',2),('exp.home','exp.home.property','物业费',3),
  ('exp.home','exp.home.water','水费',4),('exp.home','exp.home.electric','电费',5),('exp.home','exp.home.gas','燃气费',6),
  ('exp.home','exp.home.heating','取暖费',7),('exp.home','exp.home.clean','家政保洁',8),('exp.home','exp.home.repair','维修装修',9),
  ('exp.transport','exp.transport.bus','公交地铁',1),('exp.transport','exp.transport.taxi','打车/网约车',2),('exp.transport','exp.transport.fuel','加油',3),
  ('exp.transport','exp.transport.charge','充电',4),('exp.transport','exp.transport.parking','停车费',5),('exp.transport','exp.transport.toll','过路费',6),
  ('exp.transport','exp.transport.maintain','保养维修',7),('exp.transport','exp.transport.insurance','车辆保险',8),('exp.transport','exp.transport.fine','违章罚款',9),
  ('exp.comm','exp.comm.phone','话费',1),('exp.comm','exp.comm.broadband','宽带/网费',2),
  ('exp.daily','exp.daily.super','超市日用',1),('exp.daily','exp.daily.wash','洗护用品',2),('exp.daily','exp.daily.clean','清洁用品',3),
  ('exp.daily','exp.daily.paper','纸品',4),('exp.daily','exp.daily.hardware','五金杂货',5),
  ('exp.clothes','exp.clothes.cloth','衣服',1),('exp.clothes','exp.clothes.shoe','鞋子',2),('exp.clothes','exp.clothes.bag','箱包',3),
  ('exp.clothes','exp.clothes.jewelry','首饰',4),('exp.clothes','exp.clothes.laundry','洗衣干洗',5),
  ('exp.health','exp.health.clinic','门诊挂号',1),('exp.health','exp.health.medicine','药费',2),('exp.health','exp.health.hospital','住院',3),
  ('exp.health','exp.health.checkup','体检',4),('exp.health','exp.health.dental','牙科',5),('exp.health','exp.health.supplement','保健品',6),
  ('exp.education','exp.education.tuition','学费',1),('exp.education','exp.education.books','书本文具',2),('exp.education','exp.education.tutoring','补习班',3),
  ('exp.education','exp.education.hobby','兴趣班',4),('exp.education','exp.education.uniform','校服',5),('exp.education','exp.education.board','住校伙食',6),('exp.education','exp.education.exam','考试报名',7),
  ('exp.child','exp.child.formula','奶粉',1),('exp.child','exp.child.diaper','纸尿裤',2),('exp.child','exp.child.toy','玩具',3),
  ('exp.child','exp.child.care','托育',4),('exp.child','exp.child.cloth','儿童衣物',5),
  ('exp.social','exp.social.visit','探望礼品',1),('exp.social','exp.social.treat','请客送礼',2),('exp.social','exp.social.other','其他往来',3),
  ('exp.redpacket','exp.redpacket.give','发红包',1),('exp.redpacket','exp.redpacket.newyear','压岁钱',2),('exp.redpacket','exp.redpacket.online','微信/支付宝红包',3),('exp.redpacket','exp.redpacket.kids','给晚辈的零花红包',4),
  ('exp.cashgift','exp.cashgift.gift','随礼/份子钱',1),('exp.cashgift','exp.cashgift.wedding','婚礼礼金',2),('exp.cashgift','exp.cashgift.funeral','白事礼金',3),('exp.cashgift','exp.cashgift.milestone','满月/升学/乔迁礼金',4),
  ('exp.parents','exp.parents.living','生活费',1),('exp.parents','exp.parents.medical','医疗费',2),('exp.parents','exp.parents.care','护理费',3),
  ('exp.fun','exp.fun.movie','电影演出',1),('exp.fun','exp.fun.travel','旅游',2),('exp.fun','exp.fun.sport','运动健身',3),
  ('exp.fun','exp.fun.game','游戏',4),('exp.fun','exp.fun.member','会员订阅',5),('exp.fun','exp.fun.party','唱歌聚会',6),
  ('exp.beauty','exp.beauty.hair','理发',1),('exp.beauty','exp.beauty.makeup','化妆品',2),('exp.beauty','exp.beauty.nail','美容美甲',3),
  ('exp.pet','exp.pet.food','宠物食品',1),('exp.pet','exp.pet.medical','宠物医疗',2),('exp.pet','exp.pet.supply','宠物用品',3),
  ('exp.digital','exp.digital.phone','手机',1),('exp.digital','exp.digital.computer','电脑',2),('exp.digital','exp.digital.appliance','家电',3),('exp.digital','exp.digital.repair','配件维修',4),
  ('exp.insurance','exp.insurance.medical','医疗险',1),('exp.insurance','exp.insurance.life','重疾寿险',2),('exp.insurance','exp.insurance.accident','意外险',3),
  ('exp.other','exp.other.fee','手续费',1),('exp.other','exp.other.donate','捐赠',2),('exp.other','exp.other.fine','罚款',3),('exp.other','exp.other.lottery','彩票',4),('exp.other','exp.other.accident','意外支出',5),('exp.other','exp.other.unknown','未分类',6),
  ('inc.salary','inc.salary.month','月薪',1),('inc.salary','inc.salary.overtime','加班费',2),('inc.salary','inc.salary.allowance','补贴津贴',3),
  ('inc.bonus','inc.bonus.year','年终奖',1),('inc.bonus','inc.bonus.performance','绩效提成',2),('inc.bonus','inc.bonus.project','项目奖金',3),
  ('inc.business','inc.business.side','副业收入',1),('inc.business','inc.business.writing','稿费',2),('inc.business','inc.business.shop','店铺经营',3),
  ('inc.invest','inc.invest.interest','利息',1),('inc.invest','inc.invest.fund','基金股票收益',2),('inc.invest','inc.invest.dividend','分红',3),('inc.invest','inc.invest.rent','房租收入',4),
  ('inc.social','inc.social.fund','公积金提取',1),('inc.social','inc.social.medical','医保报销',2),('inc.social','inc.social.maternity','生育津贴',3),('inc.social','inc.social.unemployment','失业金',4),
  ('inc.refund','inc.refund.company','公司报销',1),('inc.refund','inc.refund.platform','平台退款',2),('inc.refund','inc.refund.deposit','押金退回',3),
  ('inc.redpacket','inc.redpacket.receive','收红包',1),('inc.redpacket','inc.redpacket.newyear','压岁钱',2),('inc.redpacket','inc.redpacket.online','微信/支付宝红包',3),('inc.redpacket','inc.redpacket.elders','长辈给的红包',4),
  ('inc.cashgift','inc.cashgift.wedding','结婚礼金',1),('inc.cashgift','inc.cashgift.milestone','满月/升学礼金',2),('inc.cashgift','inc.cashgift.move','乔迁礼金',3),('inc.cashgift','inc.cashgift.return','白事回礼',4),
  ('inc.family','inc.family.parents','父母给的',1),('inc.family','inc.family.children','子女给的',2),
  ('inc.other','inc.other.secondhand','卖二手',1),('inc.other','inc.other.lottery','中奖',2),('inc.other','inc.other.accident','意外所得',3),
  ('tr.main','tr.main.credit','信用卡还款',1),('tr.main','tr.main.huabei','花呗还款',2),('tr.main','tr.main.cash','取现',3),('tr.main','tr.main.transfer','账户互转',4),
  ('favor_out.gift','favor.gift.wedding','婚礼随礼',1),('favor_out.gift','favor.gift.funeral','白事随礼',2),('favor_out.gift','favor.gift.milestone','满月/升学/乔迁随礼',3),
  ('favor_out.redpacket','favor.redpacket.newyear','压岁钱',1),('favor_out.redpacket','favor.redpacket.give','发红包',2),('favor_out.redpacket','favor.redpacket.return','回礼红包',3),
  ('favor_in.gift','favor.in_gift.wedding','结婚礼金',1),('favor_in.gift','favor.in_gift.milestone','满月/升学/乔迁礼金',2),('favor_in.gift','favor.in_gift.funeral','白事回礼',3),
  ('favor_in.redpacket','favor.in_redpacket.newyear','压岁钱',1),('favor_in.redpacket','favor.in_redpacket.receive','收红包',2),('favor_in.redpacket','favor.in_redpacket.elders','长辈红包',3)
)
INSERT INTO finance_categories (applies_to, parent_id, builtin_key, name, sort_order, is_builtin, created_at, updated_at)
SELECT p.applies_to, p.id, d.key, d.name, d.sort, 1, strftime('%s','now'), strftime('%s','now')
FROM data d JOIN finance_categories p ON p.builtin_key = d.parent_key;

INSERT OR IGNORE INTO finance_budget_excluded_categories (category_id, created_at)
SELECT id, strftime('%s','now') FROM finance_categories WHERE builtin_key IN ('exp.home.mortgage', 'exp.home.rent', 'exp.home.property', 'exp.insurance', 'exp.education.tuition');

CREATE TABLE finance_record_categories (
  key         TEXT    PRIMARY KEY,
  name        TEXT    NOT NULL,
  icon        TEXT,
  is_disabled INTEGER NOT NULL DEFAULT 0,
  sort_order  INTEGER NOT NULL DEFAULT 0,
  updated_at  INTEGER NOT NULL
);

INSERT INTO finance_record_categories (key, name, icon, is_disabled, sort_order, updated_at) VALUES
  ('bank_account', '银行账户', 'bank', 0, 1, strftime('%s','now')),
  ('credit_card', '信用卡', 'card', 0, 2, strftime('%s','now')),
  ('mortgage', '房贷', 'home', 0, 3, strftime('%s','now')),
  ('car_loan', '车贷', 'car', 0, 4, strftime('%s','now')),
  ('insurance', '保险', 'shield', 0, 5, strftime('%s','now')),
  ('social_fund', '社保公积金', 'id', 0, 6, strftime('%s','now')),
  ('utilities', '水电气', 'bolt', 0, 7, strftime('%s','now')),
  ('telecom', '宽带/通讯', 'signal', 0, 8, strftime('%s','now')),
  ('property', '物业', 'building', 0, 9, strftime('%s','now')),
  ('education', '教育缴费', 'book', 0, 10, strftime('%s','now')),
  ('other', '其他备忘', 'note', 0, 11, strftime('%s','now'));

ALTER TABLE finance_budget_settings ADD COLUMN favor_in_stats INTEGER NOT NULL DEFAULT 0;
