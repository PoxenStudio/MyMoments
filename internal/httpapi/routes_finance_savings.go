package httpapi

import "net/http"

func (s *Server) registerFinanceSavingsRoutes(mux *http.ServeMux, api string) {
	mux.Handle("GET "+api+"/finance/savings-goals", s.requireAuth(http.HandlerFunc(s.handleSavingsGoalsList)))
	mux.Handle("POST "+api+"/finance/savings-goals", s.requireAuth(http.HandlerFunc(s.handleSavingsGoalCreate)))
	mux.Handle("GET "+api+"/finance/savings-goals/{id}", s.requireAuth(http.HandlerFunc(s.handleSavingsGoalGet)))
	mux.Handle("PATCH "+api+"/finance/savings-goals/{id}", s.requireAuth(http.HandlerFunc(s.handleSavingsGoalPatch)))
	mux.Handle("DELETE "+api+"/finance/savings-goals/{id}", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleSavingsGoalStatus(w, r, "delete")
	})))
	mux.Handle("POST "+api+"/finance/savings-goals/{id}/end", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleSavingsGoalStatus(w, r, "end")
	})))
	mux.Handle("POST "+api+"/finance/savings-goals/{id}/reopen", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.handleSavingsGoalStatus(w, r, "reopen")
	})))
	mux.Handle("POST "+api+"/finance/savings-goals/{id}/periods/{periodKey}/mark", s.requireAuth(http.HandlerFunc(s.handleSavingsPeriodMark)))
	mux.Handle("GET "+api+"/finance/savings-goals/{id}/periods", s.requireAuth(http.HandlerFunc(s.handleSavingsPeriodsList)))
	mux.Handle("GET "+api+"/finance/savings-goals/{id}/export.csv", s.requireAuth(http.HandlerFunc(s.handleSavingsGoalExportCSV)))
	mux.Handle("DELETE "+api+"/finance/savings-deposits/{id}", s.requireAuth(http.HandlerFunc(s.handleSavingsDepositDelete)))
}
