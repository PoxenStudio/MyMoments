package httpapi

import "net/http"

func (s *Server) registerFinanceExchangeRoutes(mux *http.ServeMux, api string) {
	mux.Handle("GET "+api+"/finance/exchanges/summary", s.requireAuth(http.HandlerFunc(s.handleFinanceExchangeSummary)))
	mux.Handle("GET "+api+"/finance/exchanges/export.csv", s.requireAuth(http.HandlerFunc(s.handleFinanceExchangeExportCSV)))
	mux.Handle("POST "+api+"/finance/entries/{id}/settle", s.requireAuth(http.HandlerFunc(s.handleFinanceExchangeSettle)))
	mux.Handle("DELETE "+api+"/finance/entries/{id}/settle", s.requireAuth(http.HandlerFunc(s.handleFinanceExchangeClear)))
	mux.Handle("GET "+api+"/family/members/{id}/finance", s.requireAuth(http.HandlerFunc(s.handleMemberFinanceTab)))
	mux.Handle("GET "+api+"/contacts/{id}/finance", s.requireAuth(http.HandlerFunc(s.handleContactFinanceTab)))
}
