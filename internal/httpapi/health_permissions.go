package httpapi

import (
	"context"
	"errors"
	"net/http"

	"mymoments/internal/model"
	"mymoments/internal/store"
)

func (s *Server) healthMember(ctx context.Context, id int64) (*model.User, error) {
	user, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, notFound("成员不存在或已停用")
		}
		return nil, serverError(err)
	}
	if user.Status != "active" {
		return nil, notFound("成员不存在或已停用")
	}
	return user, nil
}

func healthValidationError(message, field, reason string) *APIError {
	return &APIError{
		Status:  http.StatusBadRequest,
		Code:    "validation.invalid_field",
		Message: message,
		Fields:  []FieldError{{Field: field, Reason: reason}},
	}
}

// canViewHealth 所有有效成员可读全部有效成员健康信息。
func canViewHealth(actor *model.User) bool {
	return actor != nil && actor.Status == "active"
}

// canCheckinForMember 所有有效成员可为任意有效成员创建记录。
func canCheckinForMember(actor, member *model.User) bool {
	return actor != nil && actor.Status == "active" && member != nil && member.Status == "active"
}

// canEditHealthRecord 本人、记录创建者与管理员可修改记录。
func canEditHealthRecord(actor, member *model.User, record *store.HealthRecord) bool {
	if actor == nil || member == nil {
		return false
	}
	if actor.Role == "admin" || actor.ID == member.ID {
		return true
	}
	return record != nil && record.CreatedBy == actor.ID
}

// canDeleteHealthRecord 本人、记录创建者与管理员可删除记录。
func canDeleteHealthRecord(actor, member *model.User, record *store.HealthRecord) bool {
	return canEditHealthRecord(actor, member, record)
}

// canManageHealthConfig 只有管理员可以读写健康配置。
func canManageHealthConfig(actor *model.User) bool {
	return actor != nil && actor.Role == "admin" && actor.Status == "active"
}

// canEditMemberHealthProfile 本人与管理员可以维护成员的性别与出生日期。
func canEditMemberHealthProfile(actor, member *model.User) bool {
	if actor == nil || member == nil {
		return false
	}
	return actor.ID == member.ID || actor.Role == "admin"
}
