package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"mymoments/internal/health"
	"mymoments/internal/store"
)

type healthRuleDTO struct {
	RuleID        int64           `json:"ruleId"`
	RuleType      string          `json:"ruleType"`
	AgeMin        *int            `json:"ageMin"`
	AgeMax        *int            `json:"ageMax"`
	Sex           string          `json:"sex"`
	Subtype       *string         `json:"subtype"`
	Editable      bool            `json:"editable"`
	IsOverride    bool            `json:"isOverride"`
	RangeText     string          `json:"rangeText"`
	SourceNote    string          `json:"sourceNote"`
	CurrentParams json.RawMessage `json:"currentParams"`
	DefaultParams json.RawMessage `json:"defaultParams"`
}

type healthConfigMetricDTO struct {
	healthMetricMetaDTO
	SortOrder int             `json:"sortOrder"`
	Rules     []healthRuleDTO `json:"rules"`
}

type healthConfigPriorityDTO struct {
	Group               string   `json:"group"`
	OrderedKeys         []string `json:"orderedKeys"`
	PrimaryCount        int      `json:"primaryCount"`
	DefaultOrder        []string `json:"defaultOrder"`
	DefaultPrimaryCount int      `json:"defaultPrimaryCount"`
	UpdatedAt           int64    `json:"updatedAt"`
}

type healthStandardsDTO struct {
	Version         string   `json:"version"`
	Source          string   `json:"source"`
	AvailableTables []string `json:"availableTables"`
	Readonly        bool     `json:"readonly"`
}

type healthPromptsDTO struct {
	Version  string                  `json:"version"`
	Readonly bool                    `json:"readonly"`
	Preview  []health.PromptTemplate `json:"preview"`
}

type healthCustomMetricDTO struct {
	ID               int64   `json:"id"`
	Key              string  `json:"key"`
	Name             string  `json:"name"`
	Unit             string  `json:"unit"`
	Decimals         int     `json:"decimals"`
	Enabled          bool    `json:"enabled"`
	SortOrder        int     `json:"sortOrder"`
	NormalMin        *string `json:"normalMin"`
	NormalMax        *string `json:"normalMax"`
	LowPrompt        string  `json:"lowPrompt"`
	HighPrompt       string  `json:"highPrompt"`
	HasHistoryValues bool    `json:"hasHistoryValues"`
	UnitLocked       bool    `json:"unitLocked"`
	CreatedAt        int64   `json:"createdAt"`
	UpdatedAt        int64   `json:"updatedAt"`
}

type healthUserRefDTO struct {
	ID          int64   `json:"id"`
	DisplayName string  `json:"displayName"`
	Relation    *string `json:"relation"`
	Active      bool    `json:"active"`
}

type healthReminderDTO struct {
	Enabled            bool               `json:"enabled"`
	RecipientUserIDs   []int64            `json:"recipientUserIds"`
	Recipients         []healthUserRefDTO `json:"recipients"`
	PausedNoRecipients bool               `json:"pausedNoRecipients"`
	UpdatedBy          *healthUserRefDTO  `json:"updatedBy"`
	UpdatedAt          int64              `json:"updatedAt"`
}

type healthConfigResponse struct {
	ConfigVersion string                    `json:"configVersion"`
	Metrics       []healthConfigMetricDTO   `json:"metrics"`
	Priorities    []healthConfigPriorityDTO `json:"priorities"`
	Standards     healthStandardsDTO        `json:"standards"`
	Prompts       healthPromptsDTO          `json:"prompts"`
	CustomMetrics []healthCustomMetricDTO   `json:"customMetrics"`
	Reminder      healthReminderDTO         `json:"reminder"`
}

func (s *Server) handleHealthConfigGet(w http.ResponseWriter, r *http.Request) {
	response, err := s.healthConfigPayload(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) healthConfigPayload(ctx context.Context) (healthConfigResponse, error) {
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		return healthConfigResponse{}, err
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		return healthConfigResponse{}, err
	}
	counts, err := s.store.HealthMetricValueCounts(ctx)
	if err != nil {
		return healthConfigResponse{}, err
	}
	reminder, err := s.store.GetHealthReminderConfig(ctx)
	if err != nil {
		return healthConfigResponse{}, err
	}
	response := healthConfigResponse{
		ConfigVersion: engine.Version(),
		Metrics:       make([]healthConfigMetricDTO, 0, len(cfg.Metrics)),
		Priorities:    make([]healthConfigPriorityDTO, 0, len(cfg.Priorities)),
		Standards: healthStandardsDTO{
			Version:         s.standards.Manifest.Version,
			Source:          s.standards.Manifest.Source,
			AvailableTables: s.standards.TableKeys(),
			Readonly:        true,
		},
		Prompts: healthPromptsDTO{
			Version:  health.PromptVersion,
			Readonly: true,
			Preview:  health.PreviewPromptTemplates(),
		},
		CustomMetrics: make([]healthCustomMetricDTO, 0),
	}
	for _, metric := range cfg.MetricsInOrder() {
		response.Metrics = append(response.Metrics, configMetric(cfg, metric))
	}
	for _, group := range healthAgeGroupOrder {
		item, ok := cfg.PriorityFor(group)
		if !ok {
			continue
		}
		response.Priorities = append(response.Priorities, healthConfigPriorityDTO{
			Group:               item.Group,
			OrderedKeys:         item.OrderedKeys,
			PrimaryCount:        item.PrimaryCount,
			DefaultOrder:        item.DefaultOrder,
			DefaultPrimaryCount: item.DefaultPrimaryCount,
			UpdatedAt:           item.UpdatedAt,
		})
	}
	for _, metric := range cfg.CustomMetrics() {
		response.CustomMetrics = append(response.CustomMetrics, configCustomMetric(cfg, metric, counts[metric.ID]))
	}
	response.Reminder = s.reminderView(ctx, reminder)
	return response, nil
}

func configMetric(cfg *health.Config, metric health.Metric) healthConfigMetricDTO {
	rules := make([]healthRuleDTO, 0)
	for _, rule := range cfg.RulesFor(metric.ID) {
		rules = append(rules, healthRuleDTO{
			RuleID:        rule.ID,
			RuleType:      rule.RuleType,
			AgeMin:        rule.AgeMin,
			AgeMax:        rule.AgeMax,
			Sex:           rule.Sex,
			Subtype:       rule.Subtype,
			Editable:      rule.Editable,
			IsOverride:    rule.HasOverride(),
			RangeText:     rule.RangeText,
			SourceNote:    rule.SourceNote,
			CurrentParams: rawJSON(rule.Params()),
			DefaultParams: rawJSON(rule.DefaultParams),
		})
	}
	return healthConfigMetricDTO{
		healthMetricMetaDTO: toMetaMetric(metric),
		SortOrder:           metric.SortOrder,
		Rules:               rules,
	}
}

func rawJSON(raw string) json.RawMessage {
	if json.Valid([]byte(raw)) {
		return json.RawMessage(raw)
	}
	return json.RawMessage("{}")
}

func configCustomMetric(cfg *health.Config, metric health.Metric, count int64) healthCustomMetricDTO {
	view := healthCustomMetricDTO{
		ID:               metric.ID,
		Key:              metric.Key,
		Name:             metric.Name,
		Unit:             metric.Unit,
		Decimals:         metric.Decimals,
		Enabled:          metric.Enabled,
		SortOrder:        metric.SortOrder,
		LowPrompt:        metric.LowPrompt,
		HighPrompt:       metric.HighPrompt,
		HasHistoryValues: count > 0,
		UnitLocked:       count > 0,
		CreatedAt:        metric.CreatedAt,
		UpdatedAt:        metric.UpdatedAt,
	}
	for _, rule := range cfg.RulesFor(metric.ID) {
		if rule.RuleType != health.RuleTypeSimpleRange {
			continue
		}
		params, err := health.ParseRuleParams(metric.Key, rule.RuleType, rule.Params())
		if err != nil {
			continue
		}
		min, hasMin, max, hasMax := params.NormalRange()
		if hasMin {
			value := health.FormatDecimal(min, metric.Decimals)
			view.NormalMin = &value
		}
		if hasMax {
			value := health.FormatDecimal(max, metric.Decimals)
			view.NormalMax = &value
		}
		break
	}
	return view
}

func (s *Server) reminderView(ctx context.Context, cfg store.HealthReminderConfig) healthReminderDTO {
	view := healthReminderDTO{
		Enabled:          cfg.Enabled,
		RecipientUserIDs: make([]int64, 0, len(cfg.Recipients)),
		Recipients:       make([]healthUserRefDTO, 0, len(cfg.Recipients)),
		UpdatedAt:        cfg.UpdatedAt,
	}
	active := 0
	for _, recipient := range cfg.Recipients {
		view.RecipientUserIDs = append(view.RecipientUserIDs, recipient.UserID)
		view.Recipients = append(view.Recipients, healthUserRefDTO{
			ID:          recipient.UserID,
			DisplayName: recipient.DisplayName,
			Relation:    recipient.Relation,
			Active:      recipient.Active,
		})
		if recipient.Active {
			active++
		}
	}
	view.PausedNoRecipients = cfg.Enabled && active == 0
	if cfg.UpdatedBy != nil {
		user, err := s.store.GetUserByID(ctx, *cfg.UpdatedBy)
		if err == nil {
			view.UpdatedBy = &healthUserRefDTO{
				ID:          user.ID,
				DisplayName: user.DisplayName,
				Relation:    user.Relation,
				Active:      user.Status == "active",
			}
		}
	}
	return view
}

func healthConfigError(err error) *APIError {
	switch {
	case errors.Is(err, store.ErrHealthMetricNotFound), errors.Is(err, store.ErrHealthRuleNotFound):
		return notFound("配置不存在")
	case errors.Is(err, store.ErrHealthMetricCore):
		return &APIError{Status: http.StatusUnprocessableEntity, Code: "health.metric_not_toggleable", Message: "身高、体重、视力固定启用，不能关闭"}
	case errors.Is(err, store.ErrHealthRuleNotEditable):
		return &APIError{Status: http.StatusUnprocessableEntity, Code: "health.rule_not_editable", Message: "这条标准使用只读标准表，不能修改阈值"}
	case errors.Is(err, store.ErrHealthMetricNameTaken):
		return &APIError{Status: http.StatusConflict, Code: "health.metric_name_taken", Message: "指标名称已被使用"}
	case errors.Is(err, store.ErrHealthMetricInUse):
		return &APIError{Status: http.StatusConflict, Code: "health.metric_in_use", Message: "这个指标已有历史记录，只能停用"}
	case errors.Is(err, store.ErrHealthUnitLocked):
		return &APIError{Status: http.StatusConflict, Code: "health.unit_locked", Message: "指标已有历史记录，单位不能再修改"}
	case errors.Is(err, store.ErrHealthMetricLimit):
		return &APIError{Status: http.StatusUnprocessableEntity, Code: "health.metric_limit_reached", Message: "自定义指标最多 20 个"}
	case errors.Is(err, store.ErrHealthPriorityInvalid), errors.Is(err, store.ErrHealthMetricOrderInvalid):
		return healthValidationError("配置参数不正确", "groups", "分组、指标顺序或展开数量不合法")
	case errors.Is(err, store.ErrHealthAdminRequired):
		return forbidden("仅管理员可以修改健康配置")
	default:
		return serverError(err)
	}
}

func (s *Server) writeHealthConfigVersion(ctx context.Context, w http.ResponseWriter, status int, scope string, actorID int64, extra map[string]any) {
	response, err := s.healthConfigPayload(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	slog.Info("health.config.updated", "scope", scope, "actor_id", actorID, "config_version", response.ConfigVersion)
	payload := map[string]any{"configVersion": response.ConfigVersion}
	for key, value := range extra {
		payload[key] = value
	}
	writeJSON(w, status, payload)
}

func (s *Server) handleHealthMetricPatch(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	key := r.PathValue("key")
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Enabled == nil {
		writeError(w, healthValidationError("缺少启用状态", "enabled", "请提供 enabled"))
		return
	}
	if err := s.store.SetHealthMetricEnabled(r.Context(), key, *req.Enabled, actor.ID); err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusOK, "metric", actor.ID, map[string]any{"metricKey": key, "enabled": *req.Enabled})
}

func (s *Server) handleHealthStandardRulePut(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	ruleID, err := parseID(r, "ruleId")
	if err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		Params json.RawMessage `json:"params"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if len(req.Params) == 0 || string(req.Params) == "null" {
		writeError(w, healthValidationError("缺少阈值参数", "params", "请提供规则参数"))
		return
	}
	cfg, err := s.store.LoadHealthConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	var rule health.Rule
	found := false
	for _, item := range cfg.Rules {
		if item.ID == ruleID {
			rule = item
			found = true
			break
		}
	}
	if !found {
		writeError(w, notFound("规则不存在"))
		return
	}
	metric, ok := cfg.MetricByID(rule.MetricID)
	if !ok || !rule.Editable || metric.Scope != health.ScopeBuiltin {
		writeError(w, healthConfigError(store.ErrHealthRuleNotEditable))
		return
	}
	if _, err := health.ParseRuleParams(metric.Key, rule.RuleType, string(req.Params)); err != nil {
		writeError(w, healthValidationError("阈值参数不正确", "params", err.Error()))
		return
	}
	if err := s.store.SaveHealthRuleOverride(r.Context(), ruleID, string(req.Params), actor.ID); err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusOK, "rule", actor.ID, map[string]any{"ruleId": ruleID})
}

func (s *Server) handleHealthRestoreDefaults(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req struct {
		Scope string `json:"scope"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	scope := strings.TrimSpace(req.Scope)
	if scope != "rules" && scope != "priority" && scope != "all" {
		writeError(w, healthValidationError("恢复范围不正确", "scope", "仅支持 rules、priority、all"))
		return
	}
	if err := s.store.RestoreHealthDefaults(r.Context(), scope, actor.ID); err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusOK, "restore_defaults", actor.ID, map[string]any{"scope": scope})
}

func (s *Server) handleHealthPriorityPut(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req struct {
		Groups []struct {
			Group        string   `json:"group"`
			OrderedKeys  []string `json:"orderedKeys"`
			PrimaryCount int      `json:"primaryCount"`
		} `json:"groups"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	groups := make([]store.HealthPriorityInput, 0, len(req.Groups))
	for _, group := range req.Groups {
		groups = append(groups, store.HealthPriorityInput{
			Group:        strings.TrimSpace(group.Group),
			OrderedKeys:  group.OrderedKeys,
			PrimaryCount: group.PrimaryCount,
		})
	}
	if err := s.store.SaveHealthPriorities(r.Context(), groups, actor.ID); err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusOK, "priority", actor.ID, nil)
}

func (s *Server) handleHealthReminderPut(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req struct {
		Enabled          *bool   `json:"enabled"`
		RecipientUserIDs []int64 `json:"recipientUserIDs"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Enabled == nil {
		writeError(w, healthValidationError("缺少提醒开关", "enabled", "请提供 enabled"))
		return
	}
	seen := make(map[int64]bool, len(req.RecipientUserIDs))
	recipients := make([]int64, 0, len(req.RecipientUserIDs))
	for _, id := range req.RecipientUserIDs {
		if id <= 0 || seen[id] {
			continue
		}
		user, err := s.store.GetUserByID(r.Context(), id)
		if err != nil || user.Status != "active" {
			writeError(w, healthValidationError("接收人不可用", "recipientUserIDs", "只能选择有效的家庭成员"))
			return
		}
		seen[id] = true
		recipients = append(recipients, id)
	}
	if *req.Enabled && len(recipients) == 0 {
		writeError(w, &APIError{Status: http.StatusUnprocessableEntity, Code: "health.reminder_recipients_required", Message: "开启提醒时至少选择一位接收人"})
		return
	}
	if err := s.store.SaveHealthReminderConfig(r.Context(), *req.Enabled, recipients, actor.ID); err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	cfg, err := s.store.GetHealthReminderConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	slog.Info("health.reminder.config_updated", "actor_id", actor.ID, "enabled", *req.Enabled, "recipients", len(recipients))
	writeJSON(w, http.StatusOK, map[string]any{"reminder": s.reminderView(r.Context(), cfg)})
}

type healthCustomMetricRequest struct {
	Name             *string `json:"name"`
	Unit             *string `json:"unit"`
	Decimals         *int    `json:"decimals"`
	NormalMin        *string `json:"normalMin"`
	NormalMax        *string `json:"normalMax"`
	LowPrompt        *string `json:"lowPrompt"`
	HighPrompt       *string `json:"highPrompt"`
	Enabled          *bool   `json:"enabled"`
	SortOrder        *int    `json:"sortOrder"`
	ClearNormalRange bool    `json:"clearNormalRange"`
}

func healthCustomMetricIssues(issues []store.FieldIssue) *APIError {
	fields := make([]FieldError, 0, len(issues))
	for _, issue := range issues {
		fields = append(fields, FieldError{Field: issue.Field, Reason: issue.Reason})
	}
	return &APIError{
		Status:  http.StatusBadRequest,
		Code:    "validation.invalid_field",
		Message: "自定义指标填写有误",
		Fields:  fields,
	}
}

func (s *Server) handleHealthCustomMetricCreate(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req healthCustomMetricRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Name == nil {
		writeError(w, healthValidationError("缺少指标名称", "name", "请填写指标名称"))
		return
	}
	input := store.HealthMetricInput{Name: *req.Name, Enabled: true, Decimals: 1}
	if req.Unit != nil {
		input.Unit = *req.Unit
	}
	if req.Decimals != nil {
		input.Decimals = *req.Decimals
	}
	if req.NormalMin != nil {
		input.NormalMin = req.NormalMin
	}
	if req.NormalMax != nil {
		input.NormalMax = req.NormalMax
	}
	if req.LowPrompt != nil {
		input.LowPrompt = *req.LowPrompt
	}
	if req.HighPrompt != nil {
		input.HighPrompt = *req.HighPrompt
	}
	if issues := store.ValidateHealthMetricInput(&input); len(issues) > 0 {
		writeError(w, healthCustomMetricIssues(issues))
		return
	}
	id, err := s.store.CreateHealthMetric(r.Context(), input, actor.ID)
	if err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusCreated, "custom_metric_create", actor.ID, map[string]any{"metricId": id})
}

func (s *Server) handleHealthCustomMetricPatch(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var req healthCustomMetricRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	cfg, err := s.store.LoadHealthConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	metric, ok := cfg.MetricByID(id)
	if !ok || metric.Scope != health.ScopeCustom {
		writeError(w, notFound("自定义指标不存在"))
		return
	}
	view := configCustomMetric(cfg, metric, 0)
	input := store.HealthMetricInput{
		Name:       metric.Name,
		Unit:       metric.Unit,
		Decimals:   metric.Decimals,
		NormalMin:  view.NormalMin,
		NormalMax:  view.NormalMax,
		LowPrompt:  metric.LowPrompt,
		HighPrompt: metric.HighPrompt,
		Enabled:    metric.Enabled,
		SortOrder:  metric.SortOrder,
	}
	if req.Name != nil {
		input.Name = *req.Name
	}
	if req.Unit != nil {
		input.Unit = *req.Unit
	}
	if req.Decimals != nil {
		input.Decimals = *req.Decimals
	}
	if req.LowPrompt != nil {
		input.LowPrompt = *req.LowPrompt
	}
	if req.HighPrompt != nil {
		input.HighPrompt = *req.HighPrompt
	}
	if req.Enabled != nil {
		input.Enabled = *req.Enabled
	}
	if req.SortOrder != nil {
		input.SortOrder = *req.SortOrder
	}
	if req.ClearNormalRange {
		input.ClearNormalRange = true
		input.NormalMin = nil
		input.NormalMax = nil
	} else {
		if req.NormalMin != nil {
			input.NormalMin = req.NormalMin
		}
		if req.NormalMax != nil {
			input.NormalMax = req.NormalMax
		}
	}
	if issues := store.ValidateHealthMetricInput(&input); len(issues) > 0 {
		writeError(w, healthCustomMetricIssues(issues))
		return
	}
	if err := s.store.UpdateHealthMetric(r.Context(), id, input, actor.ID); err != nil {
		if errors.Is(err, store.ErrHealthUnitLocked) {
			slog.Warn("health.metric.unit_locked_rejected", "actor_id", actor.ID, "metric_id", id, "reason", "has_history_values")
		}
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusOK, "custom_metric_update", actor.ID, map[string]any{"metricId": id})
}

func (s *Server) handleHealthCustomMetricDelete(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.store.DeleteHealthMetric(r.Context(), id, actor.ID); err != nil {
		if errors.Is(err, store.ErrHealthMetricInUse) {
			slog.Warn("health.metric_delete_rejected", "actor_id", actor.ID, "metric_id", id, "reason", "has_history_values")
		}
		writeError(w, healthConfigError(err))
		return
	}
	slog.Info("health.config.updated", "scope", "custom_metric_delete", "actor_id", actor.ID, "metric_id", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHealthCustomMetricOrder(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req struct {
		MetricIDs []int64 `json:"metricIds"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := s.store.ReorderHealthMetrics(r.Context(), req.MetricIDs, actor.ID); err != nil {
		writeError(w, healthConfigError(err))
		return
	}
	s.writeHealthConfigVersion(r.Context(), w, http.StatusOK, "custom_metric_order", actor.ID, nil)
}
