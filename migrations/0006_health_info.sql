-- 家庭健康信息：成员健康资料、指标与规则、记录与值、提醒配置与日志。

ALTER TABLE users ADD COLUMN gender TEXT
  CHECK (gender IS NULL OR gender IN ('male', 'female'));
ALTER TABLE users ADD COLUMN birth_date TEXT
  CHECK (birth_date IS NULL OR (length(birth_date) = 10 AND date(birth_date) = birth_date));

CREATE TABLE health_metrics (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  metric_key      TEXT    NOT NULL UNIQUE,
  scope           TEXT    NOT NULL CHECK (scope IN ('builtin', 'custom')),
  name            TEXT    NOT NULL,
  unit            TEXT,
  decimals        INTEGER NOT NULL CHECK (decimals BETWEEN 0 AND 2),
  input_shape     TEXT    NOT NULL CHECK (input_shape IN ('single', 'dual', 'typed_single')),
  subtype_options TEXT,
  is_core         INTEGER NOT NULL DEFAULT 0,
  enabled         INTEGER NOT NULL DEFAULT 1,
  sort_order      INTEGER NOT NULL DEFAULT 0,
  low_prompt      TEXT,
  high_prompt     TEXT,
  created_by      INTEGER REFERENCES users(id),
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL
);
CREATE INDEX idx_health_metrics_scope ON health_metrics (scope, sort_order, id);

CREATE TABLE health_standard_rules (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  metric_id       INTEGER NOT NULL REFERENCES health_metrics(id) ON DELETE CASCADE,
  rule_type       TEXT    NOT NULL CHECK (rule_type IN
                    ('simple_range', 'derived_bmi', 'blood_pressure', 'typed_condition', 'percentile_lookup')),
  age_min         INTEGER,
  age_max         INTEGER,
  sex             TEXT    NOT NULL DEFAULT 'any' CHECK (sex IN ('any', 'male', 'female')),
  subtype         TEXT,
  params_json     TEXT    NOT NULL,
  range_text      TEXT,
  source_note     TEXT,
  editable        INTEGER NOT NULL DEFAULT 0,
  override_params TEXT,
  updated_by      INTEGER REFERENCES users(id),
  updated_at      INTEGER NOT NULL
);
CREATE UNIQUE INDEX uq_health_rules_dimension ON health_standard_rules
  (metric_id, rule_type, COALESCE(age_min, -1), COALESCE(age_max, 999), sex, COALESCE(subtype, ''));

CREATE TABLE health_priority_configs (
  group_key             TEXT    PRIMARY KEY
                          CHECK (group_key IN ('child', 'young', 'middle_aged', 'general')),
  ordered_keys          TEXT    NOT NULL,
  default_order         TEXT    NOT NULL,
  primary_count         INTEGER NOT NULL DEFAULT 3 CHECK (primary_count BETWEEN 1 AND 6),
  default_primary_count INTEGER NOT NULL DEFAULT 3,
  updated_by            INTEGER REFERENCES users(id),
  updated_at            INTEGER NOT NULL
);

CREATE TABLE health_records (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  member_user_id INTEGER NOT NULL REFERENCES users(id),
  record_date    TEXT    NOT NULL,
  created_by     INTEGER NOT NULL REFERENCES users(id),
  updated_by     INTEGER NOT NULL REFERENCES users(id),
  version        INTEGER NOT NULL DEFAULT 1,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  UNIQUE (member_user_id, record_date)
);

CREATE TABLE health_record_values (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  record_id       INTEGER NOT NULL REFERENCES health_records(id) ON DELETE CASCADE,
  metric_id       INTEGER NOT NULL REFERENCES health_metrics(id),
  primary_value   INTEGER NOT NULL,
  secondary_value INTEGER,
  subtype         TEXT,
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL,
  UNIQUE (record_id, metric_id)
);
CREATE INDEX idx_health_values_metric ON health_record_values (metric_id, record_id);

CREATE TABLE health_reminder_settings (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  enabled    INTEGER NOT NULL DEFAULT 0,
  updated_by INTEGER REFERENCES users(id),
  updated_at INTEGER NOT NULL
);

CREATE TABLE health_reminder_recipients (
  user_id    INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL
);

CREATE TABLE health_reminder_logs (
  id                   INTEGER PRIMARY KEY AUTOINCREMENT,
  member_user_id       INTEGER NOT NULL REFERENCES users(id),
  record_id            INTEGER REFERENCES health_records(id) ON DELETE SET NULL,
  record_date          TEXT    NOT NULL,
  triggered_at         INTEGER NOT NULL,
  operator_user_id     INTEGER NOT NULL REFERENCES users(id),
  config_version       TEXT    NOT NULL,
  abnormal_metrics     TEXT    NOT NULL,
  notification_summary TEXT    NOT NULL,
  recipient_ids        TEXT    NOT NULL,
  delivered_ids        TEXT    NOT NULL DEFAULT '[]',
  status               TEXT    NOT NULL CHECK (status IN ('pending', 'delivered', 'partial', 'skipped', 'failed')),
  skip_reason          TEXT,
  attempts             INTEGER NOT NULL DEFAULT 0,
  last_error           TEXT,
  created_at           INTEGER NOT NULL,
  updated_at           INTEGER NOT NULL,
  UNIQUE (member_user_id, record_date)
);
CREATE INDEX idx_health_reminder_logs_status ON health_reminder_logs (status, updated_at);

CREATE TABLE health_config_state (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  revision   INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL
);

INSERT INTO health_metrics
  (id, metric_key, scope, name, unit, decimals, input_shape, subtype_options, is_core, enabled, sort_order, created_at, updated_at)
VALUES
  (1, 'height', 'builtin', '身高', 'cm', 1, 'single', NULL, 1, 1, 1, strftime('%s', 'now'), strftime('%s', 'now')),
  (2, 'weight', 'builtin', '体重', 'kg', 1, 'single', NULL, 1, 1, 2, strftime('%s', 'now'), strftime('%s', 'now')),
  (3, 'vision', 'builtin', '视力', '', 1, 'single', NULL, 1, 1, 3, strftime('%s', 'now'), strftime('%s', 'now')),
  (4, 'blood_pressure', 'builtin', '血压', 'mmHg', 0, 'dual', NULL, 0, 1, 4, strftime('%s', 'now'), strftime('%s', 'now')),
  (5, 'blood_glucose', 'builtin', '血糖', 'mmol/L', 1, 'typed_single',
    '[{"key":"fasting","label":"空腹"},{"key":"postprandial","label":"餐后 2 小时"}]', 0, 1, 5,
    strftime('%s', 'now'), strftime('%s', 'now')),
  (6, 'body_fat', 'builtin', '体脂率', '%', 1, 'single', NULL, 0, 1, 6, strftime('%s', 'now'), strftime('%s', 'now'));

INSERT INTO health_standard_rules
  (metric_id, rule_type, age_min, age_max, sex, subtype, params_json, range_text, source_note, editable, updated_at)
VALUES
  (1, 'percentile_lookup', 0, 18, 'any', NULL,
    '{"tableKey":"height_for_age"}',
    'P3–P97（0–<7 岁）/ -2SD～+2SD（7–18 岁）', 'WS/T 423-2022 + WS/T 612-2018', 0, strftime('%s', 'now')),
  (1, 'simple_range', 19, NULL, 'any', NULL,
    '{"bands":[],"unjudgedReason":"no_rule"}',
    '仅记录趋势', '成人身高不做标准判定', 0, strftime('%s', 'now')),
  (2, 'derived_bmi', 0, 17, 'any', NULL,
    '{"lookup":{"tableKey":"bmi_for_age"}}',
    '年龄性别 BMI 界值', 'WS/T 423-2022 + WS/T 456-2014 + WS/T 586-2018', 0, strftime('%s', 'now')),
  (2, 'derived_bmi', 18, NULL, 'any', NULL,
    '{"bands":[{"level":"attention","direction":"low","max":18.5,"maxInclusive":false},{"level":"normal","direction":"none","min":18.5,"minInclusive":true,"max":24.0,"maxInclusive":false},{"level":"attention","direction":"high","min":24.0,"minInclusive":true,"max":28.0,"maxInclusive":false},{"level":"recheck","direction":"high","min":28.0,"minInclusive":true}]}',
    'BMI <18.5 偏瘦；18.5–<24.0 正常；24.0–<28.0 超重；≥28.0 肥胖', 'WS/T 428-2013', 1, strftime('%s', 'now')),
  (3, 'simple_range', 0, 2, 'any', NULL,
    '{"bands":[],"unjudgedReason":"age_not_applicable"}',
    '不适用', '婴幼儿视力不判定', 0, strftime('%s', 'now')),
  (3, 'simple_range', 3, 3, 'any', NULL,
    '{"bands":[{"level":"recheck","direction":"low","max":4.4,"maxInclusive":false},{"level":"attention","direction":"low","min":4.4,"minInclusive":true,"max":4.7,"maxInclusive":false},{"level":"normal","direction":"none","min":4.7,"minInclusive":true}]}',
    '≥4.7 正常；4.4–<4.7 需关注；<4.4 建议复查', '3 岁视力参考', 1, strftime('%s', 'now')),
  (3, 'simple_range', 4, 4, 'any', NULL,
    '{"bands":[{"level":"recheck","direction":"low","max":4.5,"maxInclusive":false},{"level":"attention","direction":"low","min":4.5,"minInclusive":true,"max":4.8,"maxInclusive":false},{"level":"normal","direction":"none","min":4.8,"minInclusive":true}]}',
    '≥4.8 正常；4.5–<4.8 需关注；<4.5 建议复查', '4 岁视力参考', 1, strftime('%s', 'now')),
  (3, 'simple_range', 5, 5, 'any', NULL,
    '{"bands":[{"level":"recheck","direction":"low","max":4.6,"maxInclusive":false},{"level":"attention","direction":"low","min":4.6,"minInclusive":true,"max":4.9,"maxInclusive":false},{"level":"normal","direction":"none","min":4.9,"minInclusive":true}]}',
    '≥4.9 正常；4.6–<4.9 需关注；<4.6 建议复查', '5 岁视力参考', 1, strftime('%s', 'now')),
  (3, 'simple_range', 6, NULL, 'any', NULL,
    '{"bands":[{"level":"recheck","direction":"low","max":4.7,"maxInclusive":false},{"level":"attention","direction":"low","min":4.7,"minInclusive":true,"max":5.0,"maxInclusive":false},{"level":"normal","direction":"none","min":5.0,"minInclusive":true}]}',
    '≥5.0 正常；4.7–<5.0 需关注；<4.7 建议复查', '6 岁及以上视力参考', 1, strftime('%s', 'now')),
  (4, 'blood_pressure', 0, 2, 'any', NULL,
    '{"bands":[],"unjudgedReason":"age_not_applicable"}',
    '不适用', '婴幼儿血压不判定', 0, strftime('%s', 'now')),
  (4, 'blood_pressure', 3, 17, 'any', NULL,
    '{"lookup":{"tableKey":"bp_age_height","match":["ageYears","heightCmRounded"]},"extreme":{"sbp":140,"dbp":90}}',
    '儿童血压参照标准（2017）', '中国 3～17 岁儿童性别、年龄别和身高别血压参照标准（2017）', 0, strftime('%s', 'now')),
  (4, 'blood_pressure', 18, NULL, 'any', NULL,
    '{"bands":[{"level":"recheck","direction":"high","match":"any","conditions":[{"field":"sbp","min":160,"minInclusive":true},{"field":"dbp","min":100,"minInclusive":true}]},{"level":"attention","direction":"high","match":"any","conditions":[{"field":"sbp","min":140,"minInclusive":true},{"field":"dbp","min":90,"minInclusive":true}]},{"level":"attention","direction":"high","match":"any","conditions":[{"field":"sbp","min":120,"minInclusive":true},{"field":"dbp","min":80,"minInclusive":true}]},{"level":"attention","direction":"low","match":"any","conditions":[{"field":"sbp","max":90,"maxInclusive":false},{"field":"dbp","max":60,"maxInclusive":false}]},{"level":"normal","direction":"none","match":"any","conditions":[{"field":"sbp","min":0,"minInclusive":true},{"field":"dbp","min":0,"minInclusive":true}]}]}',
    '正常 <120/80；正常高值 120–139/80–89；偏高 140–159/90–99；≥160/100 建议复查；<90/60 偏低', '《中国高血压防治指南》成人血压分类', 1, strftime('%s', 'now')),
  (5, 'typed_condition', NULL, NULL, 'any', 'fasting',
    '{"bands":[{"level":"recheck","direction":"low","max":3.0,"maxInclusive":false},{"level":"attention","direction":"low","min":3.0,"minInclusive":true,"max":3.9,"maxInclusive":false},{"level":"normal","direction":"none","min":3.9,"minInclusive":true,"max":6.1,"maxInclusive":false},{"level":"attention","direction":"high","min":6.1,"minInclusive":true,"max":7.0,"maxInclusive":false},{"level":"recheck","direction":"high","min":7.0,"minInclusive":true}]}',
    '3.9–<6.1 正常；6.1–<7.0 偏高；≥7.0 建议复查', '糖尿病血糖筛查常用阈值', 1, strftime('%s', 'now')),
  (5, 'typed_condition', NULL, NULL, 'any', 'postprandial',
    '{"bands":[{"level":"recheck","direction":"low","max":3.0,"maxInclusive":false},{"level":"attention","direction":"low","min":3.0,"minInclusive":true,"max":3.9,"maxInclusive":false},{"level":"normal","direction":"none","min":3.9,"minInclusive":true,"max":7.8,"maxInclusive":false},{"level":"attention","direction":"high","min":7.8,"minInclusive":true,"max":11.1,"maxInclusive":false},{"level":"recheck","direction":"high","min":11.1,"minInclusive":true}]}',
    '3.9–<7.8 正常；7.8–<11.1 偏高；≥11.1 建议复查', '糖尿病血糖筛查常用阈值', 1, strftime('%s', 'now')),
  (6, 'simple_range', 0, 18, 'male', NULL,
    '{"bands":[{"level":"attention","direction":"low","max":10,"maxInclusive":false},{"level":"normal","direction":"none","min":10,"minInclusive":true,"max":25,"maxInclusive":true},{"level":"attention","direction":"high","min":25,"minInclusive":false}]}',
    '10–25% 正常，超出需关注', '儿童体脂宽松参考', 1, strftime('%s', 'now')),
  (6, 'simple_range', 0, 18, 'female', NULL,
    '{"bands":[{"level":"attention","direction":"low","max":15,"maxInclusive":false},{"level":"normal","direction":"none","min":15,"minInclusive":true,"max":30,"maxInclusive":true},{"level":"attention","direction":"high","min":30,"minInclusive":false}]}',
    '15–30% 正常，超出需关注', '儿童体脂宽松参考', 1, strftime('%s', 'now')),
  (6, 'simple_range', 19, NULL, 'male', NULL,
    '{"bands":[{"level":"attention","direction":"low","max":10,"maxInclusive":false},{"level":"normal","direction":"none","min":10,"minInclusive":true,"max":20,"maxInclusive":false},{"level":"attention","direction":"high","min":20,"minInclusive":true,"max":25,"maxInclusive":false},{"level":"recheck","direction":"high","min":25,"minInclusive":true}]}',
    '<10 偏低；10–<20 正常；20–<25 偏高；≥25 建议复查', '成人体成分常用参考值', 1, strftime('%s', 'now')),
  (6, 'simple_range', 19, NULL, 'female', NULL,
    '{"bands":[{"level":"attention","direction":"low","max":18,"maxInclusive":false},{"level":"normal","direction":"none","min":18,"minInclusive":true,"max":28,"maxInclusive":false},{"level":"attention","direction":"high","min":28,"minInclusive":true,"max":32,"maxInclusive":false},{"level":"recheck","direction":"high","min":32,"minInclusive":true}]}',
    '<18 偏低；18–<28 正常；28–<32 偏高；≥32 建议复查', '成人体成分常用参考值', 1, strftime('%s', 'now'));

INSERT INTO health_priority_configs
  (group_key, ordered_keys, default_order, primary_count, default_primary_count, updated_at)
VALUES
  ('child', '["height","weight","vision","blood_pressure","blood_glucose","body_fat"]',
    '["height","weight","vision","blood_pressure","blood_glucose","body_fat"]', 3, 3, strftime('%s', 'now')),
  ('young', '["weight","body_fat","height","vision","blood_pressure","blood_glucose"]',
    '["weight","body_fat","height","vision","blood_pressure","blood_glucose"]', 3, 3, strftime('%s', 'now')),
  ('middle_aged', '["blood_pressure","blood_glucose","weight","body_fat","vision","height"]',
    '["blood_pressure","blood_glucose","weight","body_fat","vision","height"]', 3, 3, strftime('%s', 'now')),
  ('general', '["height","weight","vision","blood_pressure","blood_glucose","body_fat"]',
    '["height","weight","vision","blood_pressure","blood_glucose","body_fat"]', 3, 3, strftime('%s', 'now'));

INSERT INTO health_reminder_settings (id, enabled, updated_by, updated_at)
VALUES (1, 0, NULL, strftime('%s', 'now'));

INSERT INTO health_config_state (id, revision, updated_at)
VALUES (1, 0, strftime('%s', 'now'));

UPDATE users
SET birth_date = (
  SELECT printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day)
  FROM birthday_dates bd
  JOIN birthdays b ON b.id = bd.birthday_id
  WHERE b.user_id = users.id
    AND bd.calendar = 'solar'
    AND bd.year_unknown = 0
    AND bd.birth_year IS NOT NULL
    AND date(printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day))
        = printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day)
)
WHERE users.birth_date IS NULL
  AND (
    SELECT COUNT(*)
    FROM birthday_dates bd
    JOIN birthdays b ON b.id = bd.birthday_id
    WHERE b.user_id = users.id
      AND bd.calendar = 'solar'
      AND bd.year_unknown = 0
      AND bd.birth_year IS NOT NULL
      AND date(printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day))
          = printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day)
  ) = 1;
