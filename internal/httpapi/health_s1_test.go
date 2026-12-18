package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestHealthMeta(t *testing.T) {
	base, admin, adminID := setupHousehold(t)
	status, body := call(t, admin, http.MethodGet, base+"/health/meta", nil)
	if status != http.StatusOK {
		t.Fatalf("meta status = %d %v", status, body)
	}
	if body["today"] != todayString() {
		t.Fatalf("today = %v, want %s", body["today"], todayString())
	}
	version, _ := body["configVersion"].(string)
	if !strings.HasPrefix(version, "0:") || !strings.HasSuffix(version, ":prompt.1") {
		t.Fatalf("configVersion = %q", version)
	}
	metrics, _ := body["metrics"].([]any)
	if len(metrics) != 6 {
		t.Fatalf("metrics = %d, want 6", len(metrics))
	}
	priority, _ := body["priority"].([]any)
	if len(priority) != 4 {
		t.Fatalf("priority groups = %d, want 4", len(priority))
	}
	ageBands, _ := body["ageBands"].([]any)
	if len(ageBands) != 3 {
		t.Fatalf("ageBands = %d, want 3", len(ageBands))
	}
	self, _ := body["self"].(map[string]any)
	if int64(self["id"].(float64)) != adminID {
		t.Fatalf("self = %v", self)
	}
	glucose := findMetric(metrics, "blood_glucose")
	subtypes, _ := glucose["subtypes"].([]any)
	if len(subtypes) != 2 {
		t.Fatalf("glucose subtypes = %v", glucose["subtypes"])
	}
}

func findMetric(metrics []any, key string) map[string]any {
	for _, item := range metrics {
		metric, _ := item.(map[string]any)
		if metric["key"] == key {
			return metric
		}
	}
	return map[string]any{}
}

func TestHealthAssess(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	member, memberID := addMember(t, base, admin, "xiaoming", "小明")
	status, body := call(t, admin, http.MethodPatch, base+fmt.Sprintf("/family/members/%d", memberID), map[string]any{
		"gender": "male", "birthDate": "2019-01-01",
	})
	if status != http.StatusOK {
		t.Fatalf("patch member: %d %v", status, body)
	}
	_, meta := call(t, admin, http.MethodGet, base+"/health/meta", nil)
	version, _ := meta["configVersion"].(string)

	status, body = call(t, member, http.MethodPost, base+"/health/assess", map[string]any{
		"memberId":      memberID,
		"recordDate":    todayString(),
		"configVersion": version,
		"draft": []map[string]any{
			{"metricKey": "height", "value": "150.2"},
			{"metricKey": "weight", "value": "42.1"},
			{"metricKey": "blood_pressure", "value": "110", "secondary": "65"},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("assess status = %d %v", status, body)
	}
	if body["stale"] != false {
		t.Fatalf("stale = %v", body["stale"])
	}
	items, _ := body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	height, _ := items[0].(map[string]any)
	if height["level"] != "normal" {
		t.Fatalf("height level = %v", height["level"])
	}
	weight, _ := items[1].(map[string]any)
	if weight["bmi"] == nil || weight["usedHeightDate"] != todayString() {
		t.Fatalf("weight bmi = %v", weight)
	}
	pressure, _ := items[2].(map[string]any)
	if pressure["level"] != "normal" {
		t.Fatalf("pressure level = %v", pressure["level"])
	}

	status, body = call(t, member, http.MethodPost, base+"/health/assess", map[string]any{
		"memberId":      memberID,
		"recordDate":    todayString(),
		"configVersion": "99:old:prompt.0",
		"draft":         []map[string]any{{"metricKey": "height", "value": "150.2"}},
	})
	if status != http.StatusOK || body["stale"] != true {
		t.Fatalf("stale assess = %d %v", status, body)
	}
}

func TestHealthAssessValidation(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	_, memberID := addMember(t, base, admin, "xiaohong", "小红")
	status, body := call(t, admin, http.MethodPost, base+"/health/assess", map[string]any{
		"memberId":   int64(999),
		"recordDate": todayString(),
		"draft":      []map[string]any{{"metricKey": "height", "value": "150"}},
	})
	if status != http.StatusNotFound {
		t.Fatalf("unknown member = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPost, base+"/health/assess", map[string]any{
		"memberId":   memberID,
		"recordDate": todayString(),
		"draft":      []map[string]any{{"metricKey": "unknown", "value": "150"}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("unknown metric = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPost, base+"/health/assess", map[string]any{
		"memberId":   memberID,
		"recordDate": tomorrowString(),
		"draft":      []map[string]any{{"metricKey": "height", "value": "150"}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("future date = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPost, base+"/health/assess", map[string]any{
		"memberId":   memberID,
		"recordDate": todayString(),
		"draft":      []map[string]any{{"metricKey": "blood_pressure", "value": "70", "secondary": "90"}},
	})
	if status != http.StatusOK {
		t.Fatalf("invalid bp = %d %v", status, body)
	}
	items, _ := body["items"].([]any)
	item, _ := items[0].(map[string]any)
	if item["valueValid"] != false {
		t.Fatalf("bp valueValid = %v", item["valueValid"])
	}
	fields, _ := item["fieldErrors"].([]any)
	if len(fields) == 0 {
		t.Fatalf("bp fieldErrors = %v", item["fieldErrors"])
	}
}

func TestHealthConfigPermission(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	member, _ := addMember(t, base, admin, "xiaogang", "小刚")
	status, _ := call(t, member, http.MethodGet, base+"/health/config", nil)
	if status != http.StatusForbidden {
		t.Fatalf("member config status = %d, want 403", status)
	}
	status, body := call(t, admin, http.MethodGet, base+"/health/config", nil)
	if status != http.StatusOK {
		t.Fatalf("admin config status = %d %v", status, body)
	}
	metrics, _ := body["metrics"].([]any)
	if len(metrics) != 6 {
		t.Fatalf("config metrics = %d", len(metrics))
	}
	height := findMetric(metrics, "height")
	rules, _ := height["rules"].([]any)
	if len(rules) != 2 {
		t.Fatalf("height rules = %d, want 2", len(rules))
	}
	standards, _ := body["standards"].(map[string]any)
	if standards["readonly"] != true || standards["version"] == "" {
		t.Fatalf("standards = %v", standards)
	}
	tables, _ := standards["availableTables"].([]any)
	if len(tables) != 3 {
		t.Fatalf("availableTables = %v", standards["availableTables"])
	}
	prompts, _ := body["prompts"].(map[string]any)
	if prompts["version"] != "prompt.1" {
		t.Fatalf("prompts = %v", prompts)
	}
	preview, _ := prompts["preview"].([]any)
	if len(preview) == 0 {
		t.Fatalf("prompt preview empty")
	}
	reminder, _ := body["reminder"].(map[string]any)
	if reminder["enabled"] != false || reminder["pausedNoRecipients"] != false {
		t.Fatalf("reminder = %v", reminder)
	}
	customMetrics, _ := body["customMetrics"].([]any)
	if len(customMetrics) != 0 {
		t.Fatalf("customMetrics = %v", customMetrics)
	}
	priorities, _ := body["priorities"].([]any)
	if len(priorities) != 4 {
		t.Fatalf("priorities = %d", len(priorities))
	}
}
