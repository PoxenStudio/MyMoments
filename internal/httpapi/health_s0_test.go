package httpapi

import (
	"net/http"
	"testing"
)

func TestMemberHealthProfileFields(t *testing.T) {
	base, admin, _ := setupHousehold(t)

	status, created := call(t, admin, http.MethodPost, base+"/family/members", map[string]any{
		"username": "kid", "displayName": "小孩", "relation": "儿子",
		"gender": "male", "birthDate": "2014-05-20",
	})
	if status != http.StatusCreated {
		t.Fatalf("create member: %d %v", status, created)
	}
	member := created["user"].(map[string]any)
	if member["gender"] != "male" || member["birthDate"] != "2014-05-20" {
		t.Fatalf("created member missing health fields: %v", member)
	}
	id := int64(member["id"].(float64))

	status, listed := call(t, admin, http.MethodGet, base+"/family/members", nil)
	if status != http.StatusOK {
		t.Fatalf("list members: %d %v", status, listed)
	}
	var found map[string]any
	for _, raw := range listed["items"].([]any) {
		item := raw.(map[string]any)
		if int64(item["id"].(float64)) == id {
			found = item
			break
		}
	}
	if found == nil || found["gender"] != "male" || found["birthDate"] != "2014-05-20" {
		t.Fatalf("member list missing health fields: %v", found)
	}

	status, _ = call(t, admin, http.MethodPatch, base+"/family/members/"+itoa(id), map[string]any{
		"gender": "other",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid gender expected 400, got %d", status)
	}
	status, _ = call(t, admin, http.MethodPatch, base+"/family/members/"+itoa(id), map[string]any{
		"birthDate": tomorrowString(),
	})
	if status != http.StatusBadRequest {
		t.Fatalf("future birthDate expected 400, got %d", status)
	}

	status, patched := call(t, admin, http.MethodPatch, base+"/family/members/"+itoa(id), map[string]any{
		"gender": "female", "birthDate": "2015-06-21",
	})
	if status != http.StatusOK {
		t.Fatalf("patch member: %d %v", status, patched)
	}
	if patched["user"].(map[string]any)["gender"] != "female" {
		t.Fatalf("patched member gender: %v", patched)
	}

	status, cleared := call(t, admin, http.MethodPatch, base+"/family/members/"+itoa(id), map[string]any{
		"gender": "", "birthDate": "",
	})
	if status != http.StatusOK {
		t.Fatalf("clear member health fields: %d %v", status, cleared)
	}
	user := cleared["user"].(map[string]any)
	if user["gender"] != nil || user["birthDate"] != nil {
		t.Fatalf("cleared fields not nil: %v", user)
	}
}

func TestMemberHealthProfilePermission(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	alice, aliceID := addMember(t, base, admin, "alice", "小爱")
	_, bobID := addMember(t, base, admin, "bob", "小博")

	status, body := call(t, alice, http.MethodPatch, base+"/family/members/"+itoa(aliceID), map[string]any{
		"gender": "female", "birthDate": "1990-03-04",
	})
	if status != http.StatusOK {
		t.Fatalf("self patch: %d %v", status, body)
	}
	if body["user"].(map[string]any)["gender"] != "female" {
		t.Fatalf("self patch gender not saved: %v", body)
	}

	status, _ = call(t, alice, http.MethodPatch, base+"/family/members/"+itoa(bobID), map[string]any{
		"gender": "male",
	})
	if status != http.StatusForbidden {
		t.Fatalf("patch other member expected 403, got %d", status)
	}
}
