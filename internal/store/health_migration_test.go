package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"mymoments/migrations"
)

var preHealthMigrations = []string{
	"0001_init.sql",
	"0002_photo_album.sql",
	"0003_birthday_dates.sql",
	"0004_family_finance.sql",
	"0005_finance_manual_settle.sql",
}

func openStoreBeforeHealthMigration(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "test.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at INTEGER NOT NULL
	)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	for i, name := range preHealthMigrations {
		body, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, 0)`, i+1, name); err != nil {
			t.Fatalf("record migration %s: %v", name, err)
		}
	}
	return &Store{DB: db}
}

func insertTestUser(t *testing.T, db *sql.DB, id int64, username string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO users
		(id, username, display_name, password_hash, role, status, must_change_password, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, 'hash', 'member', 'active', 0, 0, 0, 0)`, id, username, username); err != nil {
		t.Fatalf("insert user %d: %v", id, err)
	}
}

func insertTestBirthdayDate(t *testing.T, db *sql.DB, userID int64, calendar string, month, day int, yearUnknown bool, birthYear any) {
	t.Helper()
	res, err := db.Exec(`INSERT INTO birthdays (name, user_id, created_by, created_at, updated_at) VALUES ('成员', ?, 1, 0, 0)`, userID)
	if err != nil {
		t.Fatalf("insert birthday: %v", err)
	}
	birthdayID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("birthday id: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO birthday_dates
		(birthday_id, calendar, month, day, year_unknown, birth_year, reminder_offset, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0)`, birthdayID, calendar, month, day, yearUnknown, birthYear); err != nil {
		t.Fatalf("insert birthday date: %v", err)
	}
}

func TestHealthMigrationBackfill(t *testing.T) {
	st := openStoreBeforeHealthMigration(t)
	insertTestUser(t, st.DB, 1, "unique")
	insertTestUser(t, st.DB, 2, "multiple")
	insertTestUser(t, st.DB, 3, "lunar")
	insertTestUser(t, st.DB, 4, "year_unknown")
	insertTestUser(t, st.DB, 5, "invalid")
	insertTestUser(t, st.DB, 6, "none")

	insertTestBirthdayDate(t, st.DB, 1, "solar", 5, 20, false, 1990)
	insertTestBirthdayDate(t, st.DB, 2, "solar", 5, 20, false, 1990)
	insertTestBirthdayDate(t, st.DB, 2, "solar", 6, 21, false, 1990)
	insertTestBirthdayDate(t, st.DB, 3, "lunar", 5, 20, false, 1990)
	insertTestBirthdayDate(t, st.DB, 4, "solar", 5, 20, true, nil)
	insertTestBirthdayDate(t, st.DB, 5, "solar", 2, 30, false, 2001)

	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cases := []struct {
		id   int64
		want any
	}{
		{1, "1990-05-20"},
		{2, nil},
		{3, nil},
		{4, nil},
		{5, nil},
		{6, nil},
	}
	for _, tc := range cases {
		var got sql.NullString
		if err := st.DB.QueryRow(`SELECT birth_date FROM users WHERE id = ?`, tc.id).Scan(&got); err != nil {
			t.Fatalf("query user %d: %v", tc.id, err)
		}
		if tc.want == nil {
			if got.Valid {
				t.Fatalf("user %d birth_date = %q, want NULL", tc.id, got.String)
			}
			continue
		}
		if !got.Valid || got.String != tc.want {
			t.Fatalf("user %d birth_date = %v, want %v", tc.id, got, tc.want)
		}
	}

	insertTestUser(t, st.DB, 7, "preset")
	insertTestBirthdayDate(t, st.DB, 7, "solar", 5, 20, false, 1990)
	if _, err := st.DB.Exec(`UPDATE users SET birth_date = '1985-01-01' WHERE id = 7`); err != nil {
		t.Fatalf("preset birth_date: %v", err)
	}
	body, err := migrations.FS.ReadFile("0006_health_info.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	idx := strings.Index(string(body), "UPDATE users")
	if idx < 0 {
		t.Fatal("backfill statement not found in migration")
	}
	if _, err := st.DB.Exec(string(body)[idx:]); err != nil {
		t.Fatalf("rerun backfill: %v", err)
	}
	var preset sql.NullString
	if err := st.DB.QueryRow(`SELECT birth_date FROM users WHERE id = 7`).Scan(&preset); err != nil {
		t.Fatalf("query preset: %v", err)
	}
	if !preset.Valid || preset.String != "1985-01-01" {
		t.Fatalf("preset birth_date overwritten: %v", preset)
	}
}

func TestHealthSeedRulesAndPriority(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(context.Background(), "file:"+filepath.Join(dir, "test.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	var metricCount int
	if err := st.DB.QueryRow(`SELECT COUNT(1) FROM health_metrics WHERE scope='builtin'`).Scan(&metricCount); err != nil {
		t.Fatalf("count metrics: %v", err)
	}
	if metricCount != 6 {
		t.Fatalf("builtin metrics = %d, want 6", metricCount)
	}

	var ruleCount int
	if err := st.DB.QueryRow(`SELECT COUNT(1) FROM health_standard_rules`).Scan(&ruleCount); err != nil {
		t.Fatalf("count rules: %v", err)
	}
	if ruleCount != 18 {
		t.Fatalf("standard rules = %d, want 18", ruleCount)
	}

	switchPoints := []struct {
		metricKey string
		childMax  int
		adultMin  int
	}{
		{"height", 18, 19},
		{"weight", 17, 18},
		{"blood_pressure", 17, 18},
	}
	for _, sp := range switchPoints {
		var childAge, adultAge sql.NullInt64
		err := st.DB.QueryRow(`SELECT age_max FROM health_standard_rules r
			JOIN health_metrics m ON m.id = r.metric_id
			WHERE m.metric_key = ? AND r.age_max IS NOT NULL ORDER BY r.age_max DESC LIMIT 1`, sp.metricKey).Scan(&childAge)
		if err != nil {
			t.Fatalf("query child age for %s: %v", sp.metricKey, err)
		}
		err = st.DB.QueryRow(`SELECT age_min FROM health_standard_rules r
			JOIN health_metrics m ON m.id = r.metric_id
			WHERE m.metric_key = ? AND r.age_min IS NOT NULL ORDER BY r.age_min DESC LIMIT 1`, sp.metricKey).Scan(&adultAge)
		if err != nil {
			t.Fatalf("query adult age for %s: %v", sp.metricKey, err)
		}
		if int(childAge.Int64) != sp.childMax || int(adultAge.Int64) != sp.adultMin {
			t.Fatalf("%s switch point = %d/%d, want %d/%d", sp.metricKey, childAge.Int64, adultAge.Int64, sp.childMax, sp.adultMin)
		}
	}

	var priorityCount, primaryCount int
	if err := st.DB.QueryRow(`SELECT COUNT(1), MIN(primary_count) FROM health_priority_configs`).Scan(&priorityCount, &primaryCount); err != nil {
		t.Fatalf("query priority: %v", err)
	}
	if priorityCount != 4 || primaryCount != 3 {
		t.Fatalf("priority configs = %d/%d, want 4/3", priorityCount, primaryCount)
	}

	var revision int
	if err := st.DB.QueryRow(`SELECT revision FROM health_config_state WHERE id = 1`).Scan(&revision); err != nil {
		t.Fatalf("query config state: %v", err)
	}
	if revision != 0 {
		t.Fatalf("config revision = %d, want 0", revision)
	}
}
