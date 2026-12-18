package httpapi

import "mymoments/internal/model"

func isAdminUser(u *model.User) bool {
	return u != nil && u.Role == "admin"
}

func isFinanceViewer(u *model.User) bool {
	return u != nil && (u.Role == "admin" || u.FinanceViewHousehold)
}

func canReadEntry(u *model.User, e *model.FinanceEntry) bool {
	if u == nil || e == nil {
		return false
	}
	if e.BookType == "family" {
		return true
	}
	if u.Role == "admin" {
		return true
	}
	if e.OwnerUserID != nil && *e.OwnerUserID == u.ID {
		return true
	}
	for _, l := range e.TodoLinks {
		if l.MemberUserID == u.ID {
			return true
		}
	}
	return false
}

func canEditEntry(u *model.User, e *model.FinanceEntry) bool {
	if u == nil || e == nil {
		return false
	}
	if e.BookType == "personal" {
		return e.OwnerUserID != nil && *e.OwnerUserID == u.ID
	}
	return e.CreatedBy == u.ID || u.Role == "admin"
}

func canDeleteEntry(u *model.User, e *model.FinanceEntry) bool {
	if u == nil || e == nil {
		return false
	}
	if u.Role == "admin" {
		return true
	}
	if e.BookType == "personal" {
		return e.OwnerUserID != nil && *e.OwnerUserID == u.ID
	}
	return e.CreatedBy == u.ID
}

func canManageCategory(u *model.User) bool {
	return isFinanceViewer(u)
}

func canDeleteCategory(u *model.User) bool {
	return isAdminUser(u)
}

func canManageBudget(u *model.User) bool {
	return isFinanceViewer(u)
}

func canManageRecurringTemplate(u *model.User, tplCreatedBy int64) bool {
	return u != nil && (u.Role == "admin" || u.ID == tplCreatedBy)
}

func canReadSavingsGoal(u *model.User, g *model.FinanceSavingsGoal) bool {
	if u == nil || g == nil {
		return false
	}
	if g.OwnerUserID == u.ID || u.Role == "admin" {
		return true
	}
	return g.Visibility == "family"
}

func canViewSavingsDeposits(u *model.User, g *model.FinanceSavingsGoal) bool {
	return u != nil && g != nil && (g.OwnerUserID == u.ID || u.Role == "admin")
}

func canEditSavingsGoal(u *model.User, g *model.FinanceSavingsGoal) bool {
	return u != nil && g != nil && (u.Role == "admin" || g.OwnerUserID == u.ID)
}

func canSettleExchange(u *model.User, e *model.FinanceEntry) bool {
	if u == nil || e == nil {
		return false
	}
	if u.Role == "admin" || e.CreatedBy == u.ID {
		return true
	}
	return e.ObjectType != nil && *e.ObjectType == "user" && e.ObjectID != nil && *e.ObjectID == u.ID
}

func canManualSettleEntry(u *model.User, e *model.FinanceEntry) bool {
	if u == nil || e == nil {
		return false
	}
	if e.BookType == "personal" {
		return e.OwnerUserID != nil && *e.OwnerUserID == u.ID
	}
	if isAdminUser(u) {
		return true
	}
	if e.CreatedBy == u.ID {
		return true
	}
	return e.ObjectType != nil && *e.ObjectType == "user" && e.ObjectID != nil && *e.ObjectID == u.ID
}

func canReadRecord(u *model.User, r *model.FinanceRecord) bool {
	if u == nil || r == nil {
		return false
	}
	if r.Visibility == "family" {
		return true
	}
	return isFinanceViewer(u)
}

func canWriteRecord(u *model.User) bool {
	return isFinanceViewer(u)
}

func canDeleteRecord(u *model.User) bool {
	return isAdminUser(u)
}

func canViewAudit(u *model.User) bool {
	return isAdminUser(u)
}
