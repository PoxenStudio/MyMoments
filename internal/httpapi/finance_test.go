package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

func firstID(t *testing.T, items []any) int64 {
	t.Helper()
	if len(items) == 0 {
		t.Fatal("empty list")
	}
	return int64(items[0].(map[string]any)["id"].(float64))
}

func TestFinanceEntryPermissionsAndExchangeFlow(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	memberA, _ := addMember(t, base, admin, "alice", "小爱")
	memberB, _ := addMember(t, base, admin, "bob", "小博")

	status, meta := call(t, admin, http.MethodGet, base+"/finance/meta", nil)
	if status != http.StatusOK {
		t.Fatalf("meta: %d %v", status, meta)
	}
	cats := meta["categories"].([]any)
	if len(cats) == 0 {
		t.Fatal("expected seeded categories")
	}
	var expenseCatID int64
	for _, raw := range cats {
		c := raw.(map[string]any)
		if c["appliesTo"] == "expense" {
			expenseCatID = int64(c["id"].(float64))
			break
		}
	}
	if expenseCatID == 0 {
		t.Fatal("expense category not found")
	}
	date := todayString()
	status, created := call(t, memberA, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "personal", "domain": "family", "direction": "expense",
		"categoryId": expenseCatID, "amountCents": 1200, "entryDate": date,
	})
	if status != http.StatusCreated {
		t.Fatalf("create personal entry: %d %v", status, created)
	}
	entryID := int64(created["entry"].(map[string]any)["id"].(float64))

	status, _ = call(t, memberB, http.MethodGet, fmt.Sprintf("%s/finance/entries/%d", base, entryID), nil)
	if status != http.StatusForbidden && status != http.StatusNotFound {
		t.Fatalf("expected 403/404 for other member personal entry, got %d", status)
	}
	status, detail := call(t, admin, http.MethodGet, fmt.Sprintf("%s/finance/entries/%d", base, entryID), nil)
	if status != http.StatusOK || detail["viewingOtherPersonal"] != true {
		t.Fatalf("admin view personal: %d %v", status, detail)
	}
	status, _ = call(t, memberB, http.MethodPatch, fmt.Sprintf("%s/finance/entries/%d", base, entryID), map[string]any{"note": "hack"})
	if status != http.StatusForbidden && status != http.StatusNotFound {
		t.Fatalf("expected 403/404 for other member patch, got %d", status)
	}

	status, fam := call(t, memberA, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "family", "direction": "expense",
		"categoryId": expenseCatID, "amountCents": 800, "entryDate": date,
	})
	if status != http.StatusCreated {
		t.Fatalf("create family entry: %d %v", status, fam)
	}
	famID := int64(fam["entry"].(map[string]any)["id"].(float64))
	status, _ = call(t, memberB, http.MethodGet, fmt.Sprintf("%s/finance/entries/%d", base, famID), nil)
	if status != http.StatusOK {
		t.Fatalf("expected family entry readable by member, got %d", status)
	}
	status, _ = call(t, memberB, http.MethodPatch, fmt.Sprintf("%s/finance/entries/%d", base, famID), map[string]any{"note": "edit"})
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 for non-creator non-admin family patch, got %d", status)
	}

	status, borrow := call(t, memberA, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "loan", "direction": "borrow", "stance": "receivable",
		"objectType": "user", "objectId": 9999, "amountCents": 5000, "entryDate": date,
	})
	if status == http.StatusCreated {
		t.Fatalf("expected invalid object to fail: %v", borrow)
	}
	var bobID int64
	_, members := call(t, admin, http.MethodGet, base+"/family/members", nil)
	for _, raw := range members["items"].([]any) {
		m := raw.(map[string]any)
		if m["username"] == "bob" {
			bobID = int64(m["id"].(float64))
		}
	}
	if bobID == 0 {
		// 兼容接口仅返回已有成员列表的情形，使用 exchange-objects 查询
		_, objs := call(t, memberA, http.MethodGet, base+"/finance/exchange-objects?q=bob", nil)
		for _, raw := range objs["users"].([]any) {
			u := raw.(map[string]any)
			bobID = int64(u["id"].(float64))
		}
	}
	if bobID == 0 {
		t.Fatal("bob id not found")
	}
	status, borrow = call(t, memberA, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "loan", "direction": "borrow", "stance": "receivable",
		"objectType": "user", "objectId": bobID, "amountCents": 5000, "entryDate": date,
		"paymentMethod": "cash",
	})
	if status != http.StatusCreated {
		t.Fatalf("create loan borrow: %d %v", status, borrow)
	}
	borrowID := int64(borrow["entry"].(map[string]any)["id"].(float64))
	status, ret := call(t, memberA, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "loan", "direction": "return", "stance": "receivable",
		"objectType": "user", "objectId": bobID, "amountCents": 3000, "entryDate": date,
		"paymentMethod": "cash",
	})
	if status != http.StatusCreated {
		t.Fatalf("create loan return: %d %v", status, ret)
	}
	retID := int64(ret["entry"].(map[string]any)["id"].(float64))
	status, settle := call(t, memberA, http.MethodPost, base+"/finance/exchanges/settle", map[string]any{
		"targetEntryId": borrowID, "sourceEntryIds": []int64{retID},
	})
	if status != http.StatusOK {
		t.Fatalf("settle exchange: %d %v", status, settle)
	}
	if settle["target"].(map[string]any)["outstandingCents"].(float64) != 2000 {
		t.Fatalf("unexpected outstanding: %v", settle["target"])
	}

	status, rec := call(t, admin, http.MethodPost, base+"/finance/records", map[string]any{
		"categoryKey": "bank_account", "name": "工资卡", "content": "6222020200001234", "visibility": "family",
	})
	if status != http.StatusCreated {
		t.Fatalf("create record: %d %v", status, rec)
	}
	recID := int64(rec["record"].(map[string]any)["id"].(float64))
	status, list := call(t, memberA, http.MethodGet, base+"/finance/records", nil)
	if status != http.StatusOK {
		t.Fatalf("list records: %d %v", status, list)
	}
	found := false
	for _, raw := range list["items"].([]any) {
		r := raw.(map[string]any)
		if int64(r["id"].(float64)) == recID {
			found = true
			if r["content"] == "6222020200001234" {
				t.Fatal("record content should be masked in list")
			}
		}
	}
	if !found {
		t.Fatal("created record not in list")
	}
	status, revealed := call(t, memberA, http.MethodGet, fmt.Sprintf("%s/finance/records/%d?reveal=1", base, recID), nil)
	if status != http.StatusOK || revealed["record"].(map[string]any)["content"] != "6222020200001234" {
		t.Fatalf("reveal record: %d %v", status, revealed)
	}
}

func TestFinanceBudgetAndSavingsBasics(t *testing.T) {
	base, admin, adminID := setupHousehold(t)
	status, meta := call(t, admin, http.MethodGet, base+"/finance/meta", nil)
	if status != http.StatusOK {
		t.Fatalf("meta: %d %v", status, meta)
	}
	var incomeCatID int64
	for _, raw := range meta["categories"].([]any) {
		c := raw.(map[string]any)
		if c["appliesTo"] == "income" {
			incomeCatID = int64(c["id"].(float64))
			break
		}
	}
	date := todayString()
	status, goal := call(t, admin, http.MethodPost, base+"/finance/savings-goals", map[string]any{
		"ownerUserId": adminID, "name": "旅行基金", "targetCents": 60000, "cycle": "monthly",
		"perPeriodCents": 10000, "startDate": date, "endType": "target", "visibility": "private",
	})
	if status != http.StatusCreated {
		t.Fatalf("create goal: %d %v", status, goal)
	}
	goalID := int64(goal["goal"].(map[string]any)["id"].(float64))
	status, entry := call(t, admin, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "family", "direction": "income",
		"categoryId": incomeCatID, "amountCents": 20000, "entryDate": date,
		"savingsAllocations": []map[string]any{{"goalId": goalID, "amountCents": 15000}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create income with savings: %d %v", status, entry)
	}
	status, detail := call(t, admin, http.MethodGet, fmt.Sprintf("%s/finance/savings-goals/%d", base, goalID), nil)
	if status != http.StatusOK {
		t.Fatalf("goal detail: %d %v", status, detail)
	}
	g := detail["goal"].(map[string]any)
	if g["savedCents"].(float64) != 15000 {
		t.Fatalf("unexpected saved cents: %v", g["savedCents"])
	}

	status, budget := call(t, admin, http.MethodGet, base+"/finance/budget?year="+date[:4], nil)
	if status != http.StatusOK {
		t.Fatalf("budget year: %d %v", status, budget)
	}
	months := budget["months"].([]any)
	if len(months) != 12 {
		t.Fatalf("expected 12 budget months, got %d", len(months))
	}
	status, upd := call(t, admin, http.MethodPatch, fmt.Sprintf("%s/finance/budget/%s/%s", base, date[:4], date[5:7]), map[string]any{
		"baseCents": 500000, "scope": "month",
	})
	if status != http.StatusOK {
		t.Fatalf("update budget month: %d %v", status, upd)
	}
}
