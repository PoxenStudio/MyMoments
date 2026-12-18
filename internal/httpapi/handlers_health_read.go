package httpapi

import (
	"net/http"

	"mymoments/internal/health"
)

var healthAgeGroupOrder = []string{
	health.AgeGroupChild,
	health.AgeGroupYoung,
	health.AgeGroupMiddleAged,
	health.AgeGroupGeneral,
}

type healthSelfDTO struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type healthMetricMetaDTO struct {
	ID         int64            `json:"id"`
	Key        string           `json:"key"`
	Scope      string           `json:"scope"`
	Name       string           `json:"name"`
	Unit       string           `json:"unit"`
	Decimals   int              `json:"decimals"`
	InputShape string           `json:"inputShape"`
	Subtypes   []health.Subtype `json:"subtypes"`
	IsCore     bool             `json:"isCore"`
	Enabled    bool             `json:"enabled"`
}

type healthPriorityDTO struct {
	Group        string   `json:"group"`
	OrderedKeys  []string `json:"orderedKeys"`
	PrimaryCount int      `json:"primaryCount"`
}

type healthAgeBandDTO struct {
	Key    string `json:"key"`
	MinAge int    `json:"minAge"`
	MaxAge *int   `json:"maxAge"`
}

type healthMetaResponse struct {
	ConfigVersion string                `json:"configVersion"`
	Today         string                `json:"today"`
	Self          healthSelfDTO         `json:"self"`
	Metrics       []healthMetricMetaDTO `json:"metrics"`
	Priority      []healthPriorityDTO   `json:"priority"`
	AgeBands      []healthAgeBandDTO    `json:"ageBands"`
}

func toMetaMetric(metric health.Metric) healthMetricMetaDTO {
	subtypes := metric.Subtypes
	if subtypes == nil {
		subtypes = []health.Subtype{}
	}
	return healthMetricMetaDTO{
		ID:         metric.ID,
		Key:        metric.Key,
		Scope:      metric.Scope,
		Name:       metric.Name,
		Unit:       metric.Unit,
		Decimals:   metric.Decimals,
		InputShape: metric.InputShape,
		Subtypes:   subtypes,
		IsCore:     metric.IsCore,
		Enabled:    metric.Enabled,
	}
}

func healthAgeBands() []healthAgeBandDTO {
	childMax := 18
	youngMin := 19
	youngMax := 39
	middleMin := 40
	return []healthAgeBandDTO{
		{Key: health.AgeGroupChild, MinAge: 0, MaxAge: &childMax},
		{Key: health.AgeGroupYoung, MinAge: youngMin, MaxAge: &youngMax},
		{Key: health.AgeGroupMiddleAged, MinAge: middleMin},
	}
}

func (s *Server) handleHealthMeta(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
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
	metrics := make([]healthMetricMetaDTO, 0, len(cfg.Metrics))
	for _, metric := range cfg.EnabledMetrics() {
		metrics = append(metrics, toMetaMetric(metric))
	}
	priority := make([]healthPriorityDTO, 0, len(healthAgeGroupOrder))
	for _, group := range healthAgeGroupOrder {
		item, ok := cfg.PriorityFor(group)
		if !ok {
			continue
		}
		priority = append(priority, healthPriorityDTO{
			Group:        item.Group,
			OrderedKeys:  item.OrderedKeys,
			PrimaryCount: item.PrimaryCount,
		})
	}
	writeJSON(w, http.StatusOK, healthMetaResponse{
		ConfigVersion: engine.Version(),
		Today:         s.today(),
		Self:          healthSelfDTO{ID: user.ID, DisplayName: user.DisplayName, Role: user.Role},
		Metrics:       metrics,
		Priority:      priority,
		AgeBands:      healthAgeBands(),
	})
}
