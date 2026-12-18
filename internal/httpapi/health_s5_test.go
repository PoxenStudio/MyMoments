package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"mymoments/internal/store"
)

func getHealthConfig(t *testing.T, client *http.Client, base string) map[string]any {
	t.Helper()
	status, body := call(t, client, http.MethodGet, base+"/health/config", nil)
	if status != http.StatusOK {
		t.Fatalf("get config: %d %v", status, body)
	}
	return body
}

func findConfigMetric(t *testing.T, cfg map[string]any, key string) map[string]any {
	t.Helper()
	for _, item := range cfg["metrics"].([]any) {
		metric := item.(map[string]any)
		if metric["key"] == key {
			return metric
		}
	}
	t.Fatalf("metric %s not found", key)
	return nil
}

func findConfigRule(t *testing.T, metric map[string]any, match func(map[string]any) bool) map[string]any {
	t.Helper()
	for _, item := range metric["rules"].([]any) {
		rule := item.(map[string]any)
		if match(rule) {
			return rule
		}
	}
	t.Fatalf("rule not found in metric %v", metric["key"])
	return nil
}

func TestHealthConfigMetricAndRuleWrite(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	before := getHealthConfig(t, admin, base)

	status, body := call(t, admin, http.MethodPatch, base+"/health/config/metrics/blood_glucose", map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("disable blood_glucose: %d %v", status, body)
	}
	if body["enabled"] != false || body["configVersion"] == before["configVersion"] {
		t.Fatalf("disable response = %v", body)
	}
	after := getHealthConfig(t, admin, base)
	if findConfigMetric(t, after, "blood_glucose")["enabled"] != false {
		t.Fatalf("blood_glucose still enabled")
	}

	status, body = call(t, admin, http.MethodPatch, base+"/health/config/metrics/height", map[string]any{"enabled": false})
	if status != http.StatusUnprocessableEntity || errorDetail(t, body)["code"] != "health.metric_not_toggleable" {
		t.Fatalf("disable core metric = %d %v", status, body)
	}
	status, _ = call(t, admin, http.MethodPatch, base+"/health/config/metrics/nope", map[string]any{"enabled": false})
	if status != http.StatusNotFound {
		t.Fatalf("disable unknown metric = %d", status)
	}

	vision := findConfigMetric(t, after, "vision")
	rule := findConfigRule(t, vision, func(item map[string]any) bool {
		return item["ageMin"] == float64(6) && item["ageMax"] == nil
	})
	ruleID := int64(rule["ruleId"].(float64))
	ruleURL := fmt.Sprintf("%s/health/config/standard-rules/%d", base, ruleID)

	status, body = call(t, admin, http.MethodPut, ruleURL, map[string]any{"params": map[string]any{
		"bands": []map[string]any{
			{"level": "recheck", "direction": "low", "max": 4.7, "maxInclusive": false},
			{"level": "attention", "direction": "low", "min": 4.7, "minInclusive": true, "max": 5.0, "maxInclusive": false},
			{"level": "normal", "direction": "none", "min": 5.1, "minInclusive": true},
		},
	}})
	if status != http.StatusOK {
		t.Fatalf("save rule: %d %v", status, body)
	}
	updated := findConfigRule(t, findConfigMetric(t, getHealthConfig(t, admin, base), "vision"), func(item map[string]any) bool {
		return int64(item["ruleId"].(float64)) == ruleID
	})
	if updated["isOverride"] != true {
		t.Fatalf("rule isOverride = %v", updated["isOverride"])
	}
	bands := updated["currentParams"].(map[string]any)["bands"].([]any)
	if last := bands[len(bands)-1].(map[string]any); last["min"] != float64(5.1) {
		t.Fatalf("saved band min = %v", last["min"])
	}

	status, body = call(t, admin, http.MethodPut, ruleURL, map[string]any{"params": map[string]any{
		"bands": []map[string]any{
			{"level": "normal", "direction": "none", "min": 5.0, "minInclusive": true, "max": 5.5, "maxInclusive": false},
			{"level": "attention", "direction": "high", "min": 5.2, "minInclusive": true},
		},
	}})
	if status != http.StatusBadRequest || errorDetail(t, body)["code"] != "validation.invalid_field" {
		t.Fatalf("overlapping bands = %d %v", status, body)
	}

	height := findConfigMetric(t, after, "height")
	lookup := findConfigRule(t, height, func(item map[string]any) bool {
		return item["ruleType"] == "percentile_lookup"
	})
	status, body = call(t, admin, http.MethodPut, fmt.Sprintf("%s/health/config/standard-rules/%d", base, int64(lookup["ruleId"].(float64))), map[string]any{
		"params": map[string]any{"tableKey": "height_for_age"},
	})
	if status != http.StatusUnprocessableEntity || errorDetail(t, body)["code"] != "health.rule_not_editable" {
		t.Fatalf("readonly rule = %d %v", status, body)
	}

	status, _ = call(t, admin, http.MethodPost, base+"/health/config/restore-defaults", map[string]any{"scope": "rules"})
	if status != http.StatusOK {
		t.Fatalf("restore rules = %d", status)
	}
	restored := findConfigRule(t, findConfigMetric(t, getHealthConfig(t, admin, base), "vision"), func(item map[string]any) bool {
		return int64(item["ruleId"].(float64)) == ruleID
	})
	if restored["isOverride"] != false {
		t.Fatalf("restored rule isOverride = %v", restored["isOverride"])
	}
	status, _ = call(t, admin, http.MethodPost, base+"/health/config/restore-defaults", map[string]any{"scope": "nope"})
	if status != http.StatusBadRequest {
		t.Fatalf("restore invalid scope = %d", status)
	}
}

func TestHealthConfigPriorityWrite(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	cfg := getHealthConfig(t, admin, base)

	groups := make([]map[string]any, 0, 4)
	for _, item := range cfg["priorities"].([]any) {
		priority := item.(map[string]any)
		keys := make([]string, 0, 6)
		for _, key := range priority["orderedKeys"].([]any) {
			keys = append(keys, key.(string))
		}
		if priority["group"] == "child" {
			for left, right := 0, len(keys)-1; left < right; left, right = left+1, right-1 {
				keys[left], keys[right] = keys[right], keys[left]
			}
		}
		groups = append(groups, map[string]any{
			"group":        priority["group"],
			"orderedKeys":  keys,
			"primaryCount": priority["primaryCount"],
		})
	}
	status, body := call(t, admin, http.MethodPut, base+"/health/config/priority", map[string]any{"groups": groups})
	if status != http.StatusOK {
		t.Fatalf("save priority: %d %v", status, body)
	}
	updated := getHealthConfig(t, admin, base)
	for _, item := range updated["priorities"].([]any) {
		priority := item.(map[string]any)
		if priority["group"] == "child" && priority["orderedKeys"].([]any)[0] != "body_fat" {
			t.Fatalf("child order = %v", priority["orderedKeys"])
		}
	}

	bad := []map[string]any{
		{"group": "child", "orderedKeys": []string{"height", "weight", "vision", "blood_pressure", "blood_glucose", "body_fat"}, "primaryCount": 9},
		{"group": "nope", "orderedKeys": []string{"height"}, "primaryCount": 1},
	}
	status, body = call(t, admin, http.MethodPut, base+"/health/config/priority", map[string]any{"groups": bad})
	if status != http.StatusBadRequest || errorDetail(t, body)["code"] != "validation.invalid_field" {
		t.Fatalf("invalid priority = %d %v", status, body)
	}

	unknown := make([]map[string]any, 0, 4)
	for index, group := range groups {
		copied := map[string]any{"group": group["group"], "orderedKeys": group["orderedKeys"], "primaryCount": group["primaryCount"]}
		if index == len(groups)-1 {
			copied["group"] = "unknown"
		}
		unknown = append(unknown, copied)
	}
	status, body = call(t, admin, http.MethodPut, base+"/health/config/priority", map[string]any{"groups": unknown})
	if status != http.StatusBadRequest {
		t.Fatalf("unknown priority group = %d %v", status, body)
	}
}

func TestHealthCustomMetricLifecycle(t *testing.T) {
	base, admin, _, _ := setupHouseholdStore(t)
	today := todayString()
	_, memberID := addMemberClient(t, base, admin, "huanhuan", "欢欢")

	status, body := call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{
		"name": "腰围", "unit": "cm", "decimals": 1, "normalMin": "60", "normalMax": "100",
	})
	if status != http.StatusCreated {
		t.Fatalf("create custom metric: %d %v", status, body)
	}
	metricID := int64(body["metricId"].(float64))
	cfg := getHealthConfig(t, admin, base)
	custom := cfg["customMetrics"].([]any)[0].(map[string]any)
	key := custom["key"].(string)
	if custom["name"] != "腰围" || custom["unit"] != "cm" || custom["normalMin"] != "60.0" || custom["unitLocked"] != false {
		t.Fatalf("custom metric = %v", custom)
	}

	status, body = call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{"name": "腰围", "unit": "cm"})
	if status != http.StatusConflict || errorDetail(t, body)["code"] != "health.metric_name_taken" {
		t.Fatalf("duplicate name = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{"name": "臀围", "unit": "abcdefgh"})
	if status != http.StatusBadRequest {
		t.Fatalf("long unit = %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodPatch, fmt.Sprintf("%s/health/config/custom-metrics/%d", base, metricID), map[string]any{
		"normalMin": "62", "normalMax": "98", "lowPrompt": "注意腰围偏小", "highPrompt": "注意腰围偏大",
	})
	if status != http.StatusOK {
		t.Fatalf("update custom metric: %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodPost, healthRecordsURL(base, memberID), map[string]any{
		"recordDate": today, "baseVersion": 0, "baseValues": []any{},
		"changes": []map[string]any{{"metricKey": key, "action": "set", "value": "88"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create record with custom metric: %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodPatch, fmt.Sprintf("%s/health/config/custom-metrics/%d", base, metricID), map[string]any{"unit": "mm"})
	if status != http.StatusConflict || errorDetail(t, body)["code"] != "health.unit_locked" {
		t.Fatalf("unit lock = %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodDelete, fmt.Sprintf("%s/health/config/custom-metrics/%d", base, metricID), nil)
	if status != http.StatusConflict || errorDetail(t, body)["code"] != "health.metric_in_use" {
		t.Fatalf("delete in use = %d %v", status, body)
	}

	status, body = call(t, admin, http.MethodPatch, fmt.Sprintf("%s/health/config/custom-metrics/%d", base, metricID), map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("disable custom metric: %d %v", status, body)
	}
	status, body = call(t, admin, http.MethodGet, base+"/health/meta", nil)
	if status != http.StatusOK {
		t.Fatalf("meta: %d %v", status, body)
	}
	for _, item := range body["metrics"].([]any) {
		if item.(map[string]any)["key"] == key {
			t.Fatalf("disabled metric still in meta")
		}
	}

	status, body = call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{"name": "肩宽", "unit": "cm"})
	if status != http.StatusCreated {
		t.Fatalf("create second custom metric: %d %v", status, body)
	}
	secondID := int64(body["metricId"].(float64))
	status, body = call(t, admin, http.MethodPut, base+"/health/config/custom-metrics/order", map[string]any{
		"metricIds": []int64{secondID, metricID},
	})
	if status != http.StatusOK {
		t.Fatalf("reorder custom metrics: %d %v", status, body)
	}
	sorted := getHealthConfig(t, admin, base)["customMetrics"].([]any)
	if int64(sorted[0].(map[string]any)["id"].(float64)) != secondID {
		t.Fatalf("custom order = %v", sorted)
	}
	status, body = call(t, admin, http.MethodPut, base+"/health/config/custom-metrics/order", map[string]any{
		"metricIds": []int64{secondID},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("incomplete order = %d %v", status, body)
	}

	status, _ = call(t, admin, http.MethodDelete, fmt.Sprintf("%s/health/config/custom-metrics/%d", base, secondID), nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete unused custom metric = %d", status)
	}

	for index := 0; index < 19; index++ {
		status, body = call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{
			"name": fmt.Sprintf("扩展%02d", index),
		})
		if status != http.StatusCreated {
			t.Fatalf("create custom metric %d: %d %v", index, status, body)
		}
	}
	status, body = call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{"name": "溢出指标"})
	if status != http.StatusUnprocessableEntity || errorDetail(t, body)["code"] != "health.metric_limit_reached" {
		t.Fatalf("custom metric limit = %d %v", status, body)
	}
}

func TestHealthCustomMetricRangeIncludesBounds(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	today := todayString()
	_, memberID := addMember(t, base, admin, "kangkang", "康康")
	status, body := call(t, admin, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{
		"name": "腰围", "unit": "cm", "decimals": 1, "normalMin": "60", "normalMax": "100",
	})
	if status != http.StatusCreated {
		t.Fatalf("create custom metric: %d %v", status, body)
	}
	key := getHealthConfig(t, admin, base)["customMetrics"].([]any)[0].(map[string]any)["key"].(string)
	cases := []struct{ value, level, direction string }{
		{"60.0", "normal", "none"},
		{"100.0", "normal", "none"},
		{"100.1", "attention", "high"},
		{"59.9", "attention", "low"},
	}
	for _, tc := range cases {
		status, body = call(t, admin, http.MethodPost, base+"/health/assess", map[string]any{
			"memberId": memberID, "recordDate": today,
			"draft": []map[string]any{{"metricKey": key, "value": tc.value}},
		})
		if status != http.StatusOK {
			t.Fatalf("assess %s: %d %v", tc.value, status, body)
		}
		item := body["items"].([]any)[0].(map[string]any)
		if item["level"] != tc.level || item["direction"] != tc.direction {
			t.Fatalf("value %s => %v/%v, want %s/%s", tc.value, item["level"], item["direction"], tc.level, tc.direction)
		}
	}
}

func TestHealthConfigWritePermissions(t *testing.T) {
	base, admin, _, st := setupHouseholdStore(t)
	member, _ := addMemberClient(t, base, admin, "member", "成员")

	status, _ := call(t, member, http.MethodGet, base+"/health/config", nil)
	if status != http.StatusForbidden {
		t.Fatalf("member get config = %d", status)
	}
	status, _ = call(t, member, http.MethodPatch, base+"/health/config/metrics/blood_glucose", map[string]any{"enabled": false})
	if status != http.StatusForbidden {
		t.Fatalf("member patch metric = %d", status)
	}
	status, _ = call(t, member, http.MethodPost, base+"/health/config/custom-metrics", map[string]any{"name": "腰围"})
	if status != http.StatusForbidden {
		t.Fatalf("member create metric = %d", status)
	}

	_, memberID := addMemberClient(t, base, admin, "actor", "操作者")
	if err := st.SetHealthMetricEnabled(context.Background(), "blood_glucose", false, memberID); !errors.Is(err, store.ErrHealthAdminRequired) {
		t.Fatalf("store admin check = %v", err)
	}
}
