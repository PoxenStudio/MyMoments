package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHealthReminderConfigAndDelivery(t *testing.T) {
	base, admin, adminID, st := setupHouseholdStore(t)
	member, memberID := addMemberClient(t, base, admin, "xiaoming", "小明")
	setHealthProfile(t, base, admin, memberID, "male", "2019-01-01")
	today := todayString()

	versionBefore := getHealthConfig(t, admin, base)["configVersion"]

	status, body := call(t, admin, http.MethodPut, base+"/health/config/reminder", map[string]any{
		"enabled": true, "recipientUserIDs": []int64{},
	})
	if status != http.StatusUnprocessableEntity || errorDetail(t, body)["code"] != "health.reminder_recipients_required" {
		t.Fatalf("enable without recipients = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPut, base+"/health/config/reminder", map[string]any{
		"enabled": true, "recipientUserIDs": []int64{9999},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid recipient = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPut, base+"/health/config/reminder", map[string]any{
		"enabled": true, "recipientUserIDs": []int64{adminID, memberID, memberID},
	})
	if status != http.StatusOK {
		t.Fatalf("save reminder config = %d %v", status, body)
	}
	reminder := body["reminder"].(map[string]any)
	if reminder["enabled"] != true || len(reminder["recipientUserIds"].([]any)) != 2 {
		t.Fatalf("reminder = %v", reminder)
	}
	if versionAfter := getHealthConfig(t, admin, base)["configVersion"]; versionAfter != versionBefore {
		t.Fatalf("reminder config changed revision: %v -> %v", versionBefore, versionAfter)
	}

	status, body = call(t, member, http.MethodPut, base+"/health/config/reminder", map[string]any{
		"enabled": false, "recipientUserIDs": []int64{},
	})
	if status != http.StatusForbidden {
		t.Fatalf("member save reminder = %d %v", status, body)
	}

	status, body = call(t, member, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0, "baseValues": []any{},
		"changes": []map[string]any{{"metricKey": "vision", "action": "set", "value": "4.0"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create abnormal record: %d %v", status, body)
	}
	var logID int64
	var logStatus, summary, recipients, delivered string
	err := st.DB.QueryRow(`SELECT id, status, notification_summary, recipient_ids, delivered_ids
		FROM health_reminder_logs WHERE member_user_id = ? AND record_date = ?`, memberID, today).
		Scan(&logID, &logStatus, &summary, &recipients, &delivered)
	if err != nil {
		t.Fatalf("read reminder log: %v", err)
	}
	if logStatus != "delivered" || recipients != fmt.Sprintf("[%d]", adminID) || delivered != recipients {
		t.Fatalf("reminder log status=%s recipients=%s delivered=%s", logStatus, recipients, delivered)
	}
	if !strings.Contains(summary, "视力") || !strings.Contains(summary, "偏低") {
		t.Fatalf("reminder summary = %q", summary)
	}

	status, body = call(t, admin, http.MethodGet, base+"/notifications", nil)
	if status != http.StatusOK {
		t.Fatalf("admin notifications: %d %v", status, body)
	}
	found := false
	for _, item := range body["items"].([]any) {
		notification := item.(map[string]any)
		if notification["sourceType"] != "health_reminder" {
			continue
		}
		found = true
		if int64(notification["sourceId"].(float64)) != logID || notification["summary"] != summary {
			t.Fatalf("health notification = %v", notification)
		}
	}
	if !found {
		t.Fatalf("admin did not receive health reminder")
	}
	status, body = call(t, member, http.MethodGet, base+"/notifications", nil)
	if status != http.StatusOK {
		t.Fatalf("member notifications: %d %v", status, body)
	}
	for _, item := range body["items"].([]any) {
		if item.(map[string]any)["sourceType"] == "health_reminder" {
			t.Fatalf("operator received own reminder: %v", item)
		}
	}

	status, body = call(t, member, http.MethodGet, fmt.Sprintf("%s/health/reminder-logs/%d/target", base, logID), nil)
	if status != http.StatusOK {
		t.Fatalf("reminder target: %d %v", status, body)
	}
	if int64(body["memberId"].(float64)) != memberID || body["recordDate"] != today || body["memberActive"] != true {
		t.Fatalf("target = %v", body)
	}
	status, _ = call(t, member, http.MethodGet, fmt.Sprintf("%s/health/reminder-logs/%d/target", base, logID+9999), nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing target = %d", status)
	}

	status, body = call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0, "baseValues": []any{},
		"changes": []map[string]any{{"metricKey": "vision", "action": "set", "value": "4.1"}},
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate day = %d %v", status, body)
	}
	var logs int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM health_reminder_logs WHERE member_user_id = ? AND record_date = ?`, memberID, today).Scan(&logs); err != nil {
		t.Fatalf("count logs: %v", err)
	}
	if logs != 1 {
		t.Fatalf("reminder log count = %d, want 1", logs)
	}
}

func TestHealthReminderSkipsNormalRecords(t *testing.T) {
	base, admin, adminID, st := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaoyun", "小云")
	setHealthProfile(t, base, admin, memberID, "female", "2018-05-06")
	today := todayString()

	status, body := call(t, admin, http.MethodPut, base+"/health/config/reminder", map[string]any{
		"enabled": true, "recipientUserIDs": []int64{adminID},
	})
	if status != http.StatusOK {
		t.Fatalf("save reminder config = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0, "baseValues": []any{},
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "150.0"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create normal record: %d %v", status, body)
	}
	var logs int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM health_reminder_logs WHERE member_user_id = ?`, memberID).Scan(&logs); err != nil {
		t.Fatalf("count logs: %v", err)
	}
	if logs != 0 {
		t.Fatalf("normal record created reminder log: %d", logs)
	}
}

func TestHealthReminderReconcile(t *testing.T) {
	base, admin, adminID, st := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaotong", "小童")
	today := todayString()
	now := time.Now().Unix()
	result, err := st.DB.Exec(`INSERT INTO health_reminder_logs
		(member_user_id, record_date, triggered_at, operator_user_id, config_version,
		 abnormal_metrics, notification_summary, recipient_ids, delivered_ids, status, attempts, created_at, updated_at)
		VALUES (?, ?, ?, ?, '0:test:prompt.1', '[]', '小童 健康记录：视力 4.0 偏低 需要关注', ?, '[]', 'pending', 0, ?, ?)`,
		memberID, today, now, adminID, fmt.Sprintf("[%d]", adminID), now, now)
	if err != nil {
		t.Fatalf("seed pending log: %v", err)
	}
	logID, _ := result.LastInsertId()

	reconciled, err := st.ReconcileHealthReminders(context.Background(), 100)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if reconciled.Scanned != 1 || reconciled.Delivered != 1 {
		t.Fatalf("reconcile result = %+v", reconciled)
	}
	var statusValue, delivered string
	var attempts int
	if err := st.DB.QueryRow(`SELECT status, delivered_ids, attempts FROM health_reminder_logs WHERE id = ?`, logID).
		Scan(&statusValue, &delivered, &attempts); err != nil {
		t.Fatalf("read reconciled log: %v", err)
	}
	if statusValue != "delivered" || delivered != fmt.Sprintf("[%d]", adminID) || attempts != 1 {
		t.Fatalf("reconciled log = %s %s %d", statusValue, delivered, attempts)
	}
	var notifications int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM inbox_notifications
		WHERE user_id = ? AND source_type = 'health_reminder' AND source_id = ?`, adminID, logID).Scan(&notifications); err != nil {
		t.Fatalf("count notifications: %v", err)
	}
	if notifications != 1 {
		t.Fatalf("reconcile notifications = %d", notifications)
	}
	reconciled, err = st.ReconcileHealthReminders(context.Background(), 100)
	if err != nil || reconciled.Scanned != 0 {
		t.Fatalf("second reconcile = %+v %v", reconciled, err)
	}
}
