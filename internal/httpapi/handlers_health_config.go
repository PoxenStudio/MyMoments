package httpapi

import (
	"encoding/json"
	"net/http"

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
	cfg, err := s.store.LoadHealthConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	counts, err := s.store.HealthMetricValueCounts(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	reminder, err := s.store.GetHealthReminderConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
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
	response.Reminder = s.reminderView(r, reminder)
	writeJSON(w, http.StatusOK, response)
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

func (s *Server) reminderView(r *http.Request, cfg store.HealthReminderConfig) healthReminderDTO {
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
		user, err := s.store.GetUserByID(r.Context(), *cfg.UpdatedBy)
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
