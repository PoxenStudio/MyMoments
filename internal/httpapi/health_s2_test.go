package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"

	"mymoments/internal/store"
)

func setupHouseholdStore(t *testing.T) (string, *http.Client, int64, *store.Store) {
	t.Helper()
	ts, admin, st := newTestServerWithStore(t, nil)
	base := ts.URL + "/api/v1"
	status, body := call(t, admin, http.MethodPost, base+"/setup", map[string]any{
		"username": "admin", "displayName": "管理员", "password": "password12345",
	})
	if status != http.StatusCreated {
		t.Fatalf("setup: %d %v", status, body)
	}
	user := body["user"].(map[string]any)
	return base, admin, int64(user["id"].(float64)), st
}

func addMemberClient(t *testing.T, base string, admin *http.Client, username, display string) (*http.Client, int64) {
	t.Helper()
	status, body := call(t, admin, http.MethodPost, base+"/family/members", map[string]any{
		"username": username, "displayName": display, "relation": "家人",
	})
	if status != http.StatusCreated {
		t.Fatalf("create member: %d %v", status, body)
	}
	temp, _ := body["temporaryPassword"].(string)
	id := int64(body["user"].(map[string]any)["id"].(float64))
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	status, body = call(t, client, http.MethodPost, base+"/auth/login", map[string]any{"username": username, "password": temp})
	if status != http.StatusOK {
		t.Fatalf("member login: %d %v", status, body)
	}
	status, _ = call(t, client, http.MethodPost, base+"/auth/password", map[string]any{
		"currentPassword": temp, "newPassword": "newpassword123",
	})
	if status != http.StatusNoContent {
		t.Fatalf("change password: %d", status)
	}
	return client, id
}

func setHealthProfile(t *testing.T, base string, admin *http.Client, memberID int64, gender, birthDate string) {
	t.Helper()
	status, body := call(t, admin, http.MethodPatch, base+fmt.Sprintf("/family/members/%d", memberID), map[string]any{
		"gender": gender, "birthDate": birthDate,
	})
	if status != http.StatusOK {
		t.Fatalf("set health profile: %d %v", status, body)
	}
}

func callWithHeaders(t *testing.T, client *http.Client, method, url string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return res.StatusCode, out
}

func yesterdayString() string {
	loc, _ := time.LoadLocation("Asia/Shanghai")
	return time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
}

func healthRecordsURL(base string, memberID int64) string {
	return base + fmt.Sprintf("/health/members/%d/records", memberID)
}

func errorDetail(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	raw, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("missing error body: %v", body)
	}
	return raw
}

func errorDetails(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	raw, ok := errorDetail(t, body)["details"].(map[string]any)
	if !ok {
		t.Fatalf("missing error details: %v", body)
	}
	return raw
}

func findChart(charts []any, key string) map[string]any {
	for _, item := range charts {
		chart, _ := item.(map[string]any)
		if chart["metricKey"] == key {
			return chart
		}
	}
	return nil
}

func TestHealthRecordWriteAndRead(t *testing.T) {
	base, admin, adminID, _ := setupHouseholdStore(t)
	member, memberID := addMemberClient(t, base, admin, "xiaoming", "小明")
	setHealthProfile(t, base, admin, memberID, "male", "2019-01-01")
	today := todayString()

	status, body := call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/checkin-context?date=%s", memberID, today), nil)
	if status != http.StatusOK {
		t.Fatalf("initial context: %d %v", status, body)
	}
	if body["source"] != "none" || body["group"] != "child" {
		t.Fatalf("initial context source/group = %v/%v", body["source"], body["group"])
	}
	if body["canEdit"] != true || body["canDelete"] != false {
		t.Fatalf("initial context permissions = %v/%v", body["canEdit"], body["canDelete"])
	}
	if values, _ := body["values"].([]any); len(values) != 0 {
		t.Fatalf("initial context values = %v", body["values"])
	}
	if order, _ := body["order"].([]any); len(order) != 6 {
		t.Fatalf("initial context order = %v", body["order"])
	}

	changes := []map[string]any{
		{"metricKey": "height", "action": "set", "value": "150.2"},
		{"metricKey": "weight", "action": "set", "value": "42.1"},
		{"metricKey": "blood_pressure", "action": "set", "value": "110", "secondary": "65"},
		{"metricKey": "blood_glucose", "action": "set", "value": "4.8", "subtype": "fasting"},
	}
	status, body = call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0, "baseValues": []any{}, "changes": changes,
	})
	if status != http.StatusCreated {
		t.Fatalf("create record: %d %v", status, body)
	}
	record := body["record"].(map[string]any)
	recordID := int64(record["id"].(float64))
	if record["version"].(float64) != 1 || record["canEdit"] != true || record["canDelete"] != true {
		t.Fatalf("record meta = %v", record)
	}
	values := record["values"].([]any)
	if len(values) != 4 {
		t.Fatalf("record values = %d, want 4", len(values))
	}
	heightValue := values[0].(map[string]any)
	if heightValue["metricKey"] != "height" || heightValue["value"] != "150.2" || heightValue["level"] != "normal" {
		t.Fatalf("height value = %v", heightValue)
	}
	evaluations, _ := body["evaluations"].([]any)
	if len(evaluations) != 4 {
		t.Fatalf("evaluations = %d", len(evaluations))
	}
	if body["configVersion"] == "" {
		t.Fatalf("missing configVersion")
	}

	status, body = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/checkin-context?date=%s", memberID, today), nil)
	if status != http.StatusOK {
		t.Fatalf("existing context: %d %v", status, body)
	}
	if body["source"] != "existing" || int64(body["recordId"].(float64)) != recordID || body["version"].(float64) != 1 {
		t.Fatalf("existing context = %v", body)
	}
	if got := body["values"].([]any); len(got) != 4 {
		t.Fatalf("existing context values = %v", got)
	}
	if body["lastGlucoseSubtype"] != "fasting" {
		t.Fatalf("lastGlucoseSubtype = %v", body["lastGlucoseSubtype"])
	}

	status, body = call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0, "changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "150.2"}},
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate create = %d %v", status, body)
	}
	if errorDetail(t, body)["code"] != "health.version_conflict" {
		t.Fatalf("duplicate create code = %v", errorDetail(t, body))
	}
	if details := errorDetails(t, body); details["reason"] != "record_exists" || details["latestVersion"].(float64) != 1 {
		t.Fatalf("duplicate create details = %v", details)
	}

	status, body = call(t, admin, http.MethodGet, base+"/health/overview", nil)
	if status != http.StatusOK {
		t.Fatalf("overview: %d %v", status, body)
	}
	members := body["members"].([]any)
	var overview map[string]any
	for _, raw := range members {
		item := raw.(map[string]any)
		if int64(item["id"].(float64)) == memberID {
			overview = item
			break
		}
	}
	if overview == nil {
		t.Fatalf("member missing from overview")
	}
	if overview["ageYears"].(float64) != 7 || overview["profileComplete"] != true {
		t.Fatalf("overview profile = %v", overview)
	}
	current := overview["current"].(map[string]any)
	heightCurrent := current["height"].(map[string]any)
	if heightCurrent["value"] != "150.2" || heightCurrent["recordDate"] != today {
		t.Fatalf("overview height = %v", heightCurrent)
	}
	weightCurrent := current["weight"].(map[string]any)
	if weightCurrent["bmi"] == nil {
		t.Fatalf("overview weight missing bmi: %v", weightCurrent)
	}
	if current["vision"] != nil {
		t.Fatalf("overview vision should be null: %v", current["vision"])
	}

	status, body = call(t, admin, http.MethodGet, base+"/health/self/today", nil)
	if status != http.StatusOK || body["hasRecord"] != false {
		t.Fatalf("admin self today = %d %v", status, body)
	}
	status, body = call(t, member, http.MethodGet, base+"/health/self/today", nil)
	if status != http.StatusOK || body["hasRecord"] != true {
		t.Fatalf("member self today = %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/summary?range=12m", memberID), nil)
	if status != http.StatusOK {
		t.Fatalf("summary: %d %v", status, body)
	}
	if body["rangeHasData"] != true || body["hasAnyRecords"] != true {
		t.Fatalf("summary flags = %v", body)
	}
	charts := body["charts"].([]any)
	if len(charts) != 4 {
		t.Fatalf("summary charts = %d, want 4", len(charts))
	}
	heightChart := findChart(charts, "height")
	if heightChart == nil || heightChart["latest"] == nil {
		t.Fatalf("height chart missing")
	}
	points := heightChart["points"].([]any)
	if len(points) != 1 {
		t.Fatalf("height points = %v", points)
	}
	if heightChart["bandNote"] == nil {
		t.Fatalf("height bandNote missing")
	}
	pressureChart := findChart(charts, "blood_pressure")
	if pressureChart == nil {
		t.Fatalf("pressure chart missing")
	}
	pressurePoints := pressureChart["points"].([]any)
	pressurePoint := pressurePoints[0].(map[string]any)
	if pressurePoint["value"] != "110" || pressurePoint["secondary"] != "65" {
		t.Fatalf("pressure point = %v", pressurePoint)
	}

	status, body = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/records?range=12m", memberID), nil)
	if status != http.StatusOK {
		t.Fatalf("records: %d %v", status, body)
	}
	records := body["records"].([]any)
	if len(records) != 1 {
		t.Fatalf("records = %d", len(records))
	}
	item := records[0].(map[string]any)
	if item["canEdit"] != true || item["canDelete"] != true {
		t.Fatalf("records permissions = %v", item)
	}
	if createdBy := item["createdBy"].(map[string]any); int64(createdBy["id"].(float64)) != adminID {
		t.Fatalf("records createdBy = %v", createdBy)
	}

	status, body = call(t, member, http.MethodPost, healthRecordsURL(base, adminID), map[string]any{
		"recordDate": today, "baseVersion": 0,
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "170.0"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("member create for admin: %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodGet, base+"/health/self/today", nil)
	if status != http.StatusOK || body["hasRecord"] != true {
		t.Fatalf("admin self today after record = %d %v", status, body)
	}
}

func TestHealthRecordPatchConflictAndDelete(t *testing.T) {
	base, admin, _, st := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaohong", "小红")
	other, _ := addMemberClient(t, base, admin, "xiaogang", "小刚")
	setHealthProfile(t, base, admin, memberID, "female", "2015-03-04")
	today := todayString()

	status, body := call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0,
		"changes": []map[string]any{
			{"metricKey": "height", "action": "set", "value": "150.0"},
			{"metricKey": "weight", "action": "set", "value": "42.0"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create record: %d %v", status, body)
	}
	recordID := int64(body["record"].(map[string]any)["id"].(float64))
	recordURL := fmt.Sprintf("%s/health/members/%d/records/%d", base, memberID, recordID)

	status, body = call(t, other, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 1,
		"changes":     []map[string]any{{"metricKey": "height", "action": "set", "value": "151.0"}},
	})
	if status != http.StatusForbidden {
		t.Fatalf("member patch other record = %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 1,
		"baseValues": []map[string]any{
			{"metricKey": "height", "value": "150.0"},
			{"metricKey": "weight", "value": "42.0"},
		},
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "151.0"}},
	})
	if status != http.StatusOK {
		t.Fatalf("patch record: %d %v", status, body)
	}
	patched := body["record"].(map[string]any)
	if patched["version"].(float64) != 2 {
		t.Fatalf("patched version = %v", patched["version"])
	}
	patchedValues := patched["values"].([]any)
	if len(patchedValues) != 2 {
		t.Fatalf("patched values = %v", patchedValues)
	}
	valueByKey := map[string]map[string]any{}
	for _, raw := range patchedValues {
		value := raw.(map[string]any)
		valueByKey[value["metricKey"].(string)] = value
	}
	if valueByKey["height"]["value"] != "151.0" || valueByKey["weight"]["value"] != "42.0" {
		t.Fatalf("patched values = %v", valueByKey)
	}
	var total int
	if err := st.DB.QueryRow(`SELECT COUNT(1) FROM health_record_values WHERE record_id = ?`, recordID).Scan(&total); err != nil {
		t.Fatalf("count values: %v", err)
	}
	if total != 2 {
		t.Fatalf("record values row count = %d", total)
	}

	status, body = call(t, admin, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 1,
		"baseValues":  []map[string]any{{"metricKey": "height", "value": "150.0"}},
		"changes":     []map[string]any{{"metricKey": "height", "action": "set", "value": "152.0"}},
	})
	if status != http.StatusConflict {
		t.Fatalf("stale patch = %d %v", status, body)
	}
	details := errorDetails(t, body)
	if details["reason"] != "version_mismatch" || details["latestVersion"].(float64) != 2 {
		t.Fatalf("conflict details = %v", details)
	}
	otherKeys := details["otherChangedKeys"].([]any)
	overlapKeys := details["overlapKeys"].([]any)
	if len(otherKeys) == 0 || len(overlapKeys) != 1 || overlapKeys[0] != "height" {
		t.Fatalf("conflict keys = %v / %v", otherKeys, overlapKeys)
	}
	latestRecord := details["latestRecord"].(map[string]any)
	if int64(latestRecord["version"].(float64)) != 2 || latestRecord["updatedBy"].(map[string]any)["displayName"] == "" {
		t.Fatalf("conflict latestRecord = %v", latestRecord)
	}

	status, body = call(t, admin, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 2,
		"changes":     []map[string]any{{"metricKey": "height", "action": "clear"}},
	})
	if status != http.StatusOK {
		t.Fatalf("clear height: %d %v", status, body)
	}
	cleared := body["record"].(map[string]any)
	if cleared["version"].(float64) != 3 {
		t.Fatalf("cleared version = %v", cleared["version"])
	}
	if len(cleared["values"].([]any)) != 1 {
		t.Fatalf("cleared values = %v", cleared["values"])
	}

	status, body = call(t, admin, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 3,
		"changes":     []map[string]any{{"metricKey": "weight", "action": "clear"}},
	})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("empty record patch = %d %v", status, body)
	}
	if errorDetail(t, body)["code"] != "health.empty_record_use_delete" {
		t.Fatalf("empty record code = %v", errorDetail(t, body))
	}

	status, body = call(t, admin, http.MethodDelete, recordURL+"?baseVersion=2", nil)
	if status != http.StatusConflict {
		t.Fatalf("stale delete = %d %v", status, body)
	}
	status, _ = call(t, admin, http.MethodDelete, recordURL+"?baseVersion=3", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete record = %d", status)
	}
	status, body = call(t, admin, http.MethodDelete, recordURL+"?baseVersion=3", nil)
	if status != http.StatusConflict || errorDetail(t, body)["code"] != "health.record_deleted" {
		t.Fatalf("delete deleted = %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/checkin-context?date=%s", memberID, today), nil)
	if status != http.StatusOK || body["source"] != "none" {
		t.Fatalf("context after delete = %d %v", status, body)
	}
}

func TestHealthRecordValidationAndCrossMember(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	alice, aliceID := addMemberClient(t, base, admin, "alice", "小爱")
	_, bobID := addMemberClient(t, base, admin, "bob", "小博")
	setHealthProfile(t, base, admin, aliceID, "female", "2019-01-01")
	setHealthProfile(t, base, admin, bobID, "male", "2019-01-01")
	today := todayString()

	status, body := call(t, alice, http.MethodPost, healthRecordsURL(base, aliceID), map[string]any{
		"recordDate": today, "baseVersion": 0,
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "120.0"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create own record: %d %v", status, body)
	}
	recordID := int64(body["record"].(map[string]any)["id"].(float64))

	status, _ = call(t, alice, http.MethodPatch, fmt.Sprintf("%s/health/members/%d/records/%d", base, bobID, recordID), map[string]any{
		"baseVersion": 1,
		"changes":     []map[string]any{{"metricKey": "height", "action": "set", "value": "121.0"}},
	})
	if status != http.StatusNotFound {
		t.Fatalf("cross member patch = %d, want 404", status)
	}
	status, _ = call(t, alice, http.MethodDelete, fmt.Sprintf("%s/health/members/%d/records/%d?baseVersion=1", base, bobID, recordID), nil)
	if status != http.StatusNotFound {
		t.Fatalf("cross member delete = %d, want 404", status)
	}

	cases := []struct {
		name string
		body map[string]any
	}{
		{"future", map[string]any{"recordDate": tomorrowString(), "baseVersion": 0, "changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "120.0"}}}},
		{"before birth", map[string]any{"recordDate": "2018-12-31", "baseVersion": 0, "changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "120.0"}}}},
		{"unknown metric", map[string]any{"recordDate": yesterdayString(), "baseVersion": 0, "changes": []map[string]any{{"metricKey": "unknown", "action": "set", "value": "1"}}}},
		{"duplicate metric", map[string]any{"recordDate": yesterdayString(), "baseVersion": 0, "changes": []map[string]any{
			{"metricKey": "height", "action": "set", "value": "120.0"},
			{"metricKey": "height", "action": "set", "value": "121.0"},
		}}},
		{"clear on create", map[string]any{"recordDate": yesterdayString(), "baseVersion": 0, "changes": []map[string]any{{"metricKey": "height", "action": "clear"}}}},
		{"base version", map[string]any{"recordDate": yesterdayString(), "baseVersion": 1, "changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "120.0"}}}},
		{"empty changes", map[string]any{"recordDate": yesterdayString(), "baseVersion": 0, "changes": []any{}}},
		{"decimals", map[string]any{"recordDate": yesterdayString(), "baseVersion": 0, "changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "120.25"}}}},
		{"pressure", map[string]any{"recordDate": yesterdayString(), "baseVersion": 0, "changes": []map[string]any{{"metricKey": "blood_pressure", "action": "set", "value": "70", "secondary": "90"}}}},
	}
	for _, tc := range cases {
		status, body := call(t, alice, http.MethodPost, healthRecordsURL(base, aliceID), tc.body)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d %v", tc.name, status, body)
		}
		if errorDetail(t, body)["code"] != "validation.invalid_field" {
			t.Fatalf("%s: code = %v", tc.name, errorDetail(t, body))
		}
	}
}

func TestHealthRecordIdempotency(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaogang", "小刚")
	setHealthProfile(t, base, admin, memberID, "male", "2016-06-01")
	today := todayString()

	payload := map[string]any{
		"recordDate": today, "baseVersion": 0,
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "130.0"}},
	}
	headers := map[string]string{"Idempotency-Key": "health-checkin-1"}
	status, body := callWithHeaders(t, admin, http.MethodPost, healthRecordsURL(base, memberID), payload, headers)
	if status != http.StatusCreated {
		t.Fatalf("first create: %d %v", status, body)
	}
	firstID := int64(body["record"].(map[string]any)["id"].(float64))
	status, body = callWithHeaders(t, admin, http.MethodPost, healthRecordsURL(base, memberID), payload, headers)
	if status != http.StatusCreated {
		t.Fatalf("replay create: %d %v", status, body)
	}
	if int64(body["record"].(map[string]any)["id"].(float64)) != firstID {
		t.Fatalf("replay record id changed: %v", body["record"])
	}

	status, body = callWithHeaders(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0,
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "131.0"}},
	}, headers)
	if status != http.StatusConflict || errorDetail(t, body)["code"] != "idempotency.conflict" {
		t.Fatalf("idempotency conflict = %d %v", status, body)
	}
}

func TestHealthTokenDeniedAndFamilyProjection(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaolan", "小蓝")
	setHealthProfile(t, base, admin, memberID, "female", "2018-02-03")

	status, body := call(t, admin, http.MethodPost, base+"/tokens", map[string]any{
		"name": "家庭只读", "scopes": map[string][]string{"family": {"read"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create token: %d %v", status, body)
	}
	raw := body["token"].(string)
	tokenClient := &http.Client{}

	status, _ = callBearer(t, tokenClient, http.MethodGet, base+"/health/meta", raw, nil)
	if status != http.StatusForbidden {
		t.Fatalf("token health meta = %d, want 403", status)
	}
	status, _ = callBearer(t, tokenClient, http.MethodGet, base+"/health/overview", raw, nil)
	if status != http.StatusForbidden {
		t.Fatalf("token health overview = %d, want 403", status)
	}
	status, body = callBearer(t, tokenClient, http.MethodGet, base+"/family/members", raw, nil)
	if status != http.StatusOK {
		t.Fatalf("token members = %d %v", status, body)
	}
	for _, item := range body["items"].([]any) {
		member := item.(map[string]any)
		if _, ok := member["gender"]; ok {
			t.Fatalf("token member leaked gender: %v", member)
		}
		if _, ok := member["birthDate"]; ok {
			t.Fatalf("token member leaked birthDate: %v", member)
		}
	}
}

func TestHealthDisabledMemberAndRecipientCleanup(t *testing.T) {
	base, admin, _, st := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaoyu", "小雨")
	setHealthProfile(t, base, admin, memberID, "male", "2017-07-08")
	if _, err := st.DB.Exec(`INSERT INTO health_reminder_recipients (user_id, created_at) VALUES (?, ?)`, memberID, time.Now().Unix()); err != nil {
		t.Fatalf("seed recipient: %v", err)
	}

	status, body := call(t, admin, http.MethodPatch, base+fmt.Sprintf("/family/members/%d", memberID), map[string]any{
		"status": "inactive",
	})
	if status != http.StatusOK {
		t.Fatalf("deactivate member: %d %v", status, body)
	}
	var count int
	if err := st.DB.QueryRow(`SELECT COUNT(1) FROM health_reminder_recipients WHERE user_id = ?`, memberID).Scan(&count); err != nil {
		t.Fatalf("count recipients: %v", err)
	}
	if count != 0 {
		t.Fatalf("recipient not cleaned: %d", count)
	}

	status, _ = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/summary", memberID), nil)
	if status != http.StatusNotFound {
		t.Fatalf("inactive summary = %d, want 404", status)
	}
	status, _ = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/checkin-context", memberID), nil)
	if status != http.StatusNotFound {
		t.Fatalf("inactive context = %d, want 404", status)
	}
	status, _ = call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": todayString(), "baseVersion": 0,
		"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "130.0"}},
	})
	if status != http.StatusNotFound {
		t.Fatalf("inactive create = %d, want 404", status)
	}
}

func TestHealthRecordsPagination(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaopi", "小皮")
	setHealthProfile(t, base, admin, memberID, "male", "2016-01-01")
	loc, _ := time.LoadLocation("Asia/Shanghai")
	for offset := 0; offset < 3; offset++ {
		date := time.Now().In(loc).AddDate(0, 0, -offset).Format("2006-01-02")
		status, body := call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
			"recordDate": date, "baseVersion": 0,
			"changes": []map[string]any{{"metricKey": "height", "action": "set", "value": "12" + fmt.Sprint(offset) + ".0"}},
		})
		if status != http.StatusCreated {
			t.Fatalf("create record %s: %d %v", date, status, body)
		}
	}
	status, body := call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/records?range=12m&limit=2", memberID), nil)
	if status != http.StatusOK {
		t.Fatalf("records page 1: %d %v", status, body)
	}
	if len(body["records"].([]any)) != 2 || body["nextCursor"] == "" {
		t.Fatalf("page 1 = %v", body)
	}
	cursor, _ := body["nextCursor"].(string)
	status, body = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/records?range=12m&limit=2&cursor=%s", memberID, cursor), nil)
	if status != http.StatusOK {
		t.Fatalf("records page 2: %d %v", status, body)
	}
	if len(body["records"].([]any)) != 1 || body["nextCursor"] != "" {
		t.Fatalf("page 2 = %v", body)
	}
	status, _ = call(t, admin, http.MethodGet, base+fmt.Sprintf("/health/members/%d/records?range=nope", memberID), nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid range = %d", status)
	}
}

func TestHealthDisabledMetricValuePreserved(t *testing.T) {
	base, admin, _, st := setupHouseholdStore(t)
	_, memberID := addMemberClient(t, base, admin, "xiaomi", "小米")
	setHealthProfile(t, base, admin, memberID, "male", "2014-04-05")
	today := todayString()

	status, body := call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0,
		"changes": []map[string]any{
			{"metricKey": "height", "action": "set", "value": "150.0"},
			{"metricKey": "body_fat", "action": "set", "value": "20.0"},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("create record: %d %v", status, body)
	}
	recordID := int64(body["record"].(map[string]any)["id"].(float64))
	recordURL := fmt.Sprintf("%s/health/members/%d/records/%d", base, memberID, recordID)

	if _, err := st.DB.Exec(`UPDATE health_metrics SET enabled = 0 WHERE metric_key = 'body_fat'`); err != nil {
		t.Fatalf("disable body fat: %v", err)
	}
	if _, err := st.DB.Exec(`UPDATE health_config_state SET revision = revision + 1 WHERE id = 1`); err != nil {
		t.Fatalf("bump revision: %v", err)
	}
	st.InvalidateHealthConfig()

	status, body = call(t, admin, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 1,
		"changes":     []map[string]any{{"metricKey": "height", "action": "set", "value": "151.0"}},
	})
	if status != http.StatusOK {
		t.Fatalf("patch record: %d %v", status, body)
	}
	if values := body["record"].(map[string]any)["values"].([]any); len(values) != 1 {
		t.Fatalf("disabled metric should be hidden: %v", values)
	}
	var hidden int
	if err := st.DB.QueryRow(`SELECT COUNT(1) FROM health_record_values v
		JOIN health_metrics m ON m.id = v.metric_id
		WHERE v.record_id = ? AND m.metric_key = 'body_fat'`, recordID).Scan(&hidden); err != nil {
		t.Fatalf("count hidden value: %v", err)
	}
	if hidden != 1 {
		t.Fatalf("disabled body fat value not preserved: %d", hidden)
	}

	status, body = call(t, admin, http.MethodPatch, recordURL, map[string]any{
		"baseVersion": 2,
		"changes":     []map[string]any{{"metricKey": "height", "action": "clear"}},
	})
	if status != http.StatusOK {
		t.Fatalf("clear visible height: %d %v", status, body)
	}
	if values := body["record"].(map[string]any)["values"].([]any); len(values) != 0 {
		t.Fatalf("record values should be empty: %v", values)
	}
}
