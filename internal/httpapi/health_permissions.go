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
