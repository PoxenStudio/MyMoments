package httpapi

import "net/http"

func (s *Server) registerFinanceRecordRoutes(mux *http.ServeMux, api string) {
	mux.Handle("GET "+api+"/finance/records", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordsList)))
	mux.Handle("POST "+api+"/finance/records", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordCreate)))
	mux.Handle("GET "+api+"/finance/records/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordGet)))
	mux.Handle("PATCH "+api+"/finance/records/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordPatch)))
	mux.Handle("DELETE "+api+"/finance/records/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordDelete)))
	mux.Handle("GET "+api+"/finance/record-categories", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordCategoriesList)))
	mux.Handle("PATCH "+api+"/finance/record-categories/{key}", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordCategoryPatch)))
	mux.Handle("POST "+api+"/finance/records/{id}/attachments", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordAttachmentUpload)))
	mux.Handle("GET "+api+"/finance/record-attachments/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordAttachmentGet)))
	mux.Handle("DELETE "+api+"/finance/record-attachments/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceRecordAttachmentDelete)))
}
