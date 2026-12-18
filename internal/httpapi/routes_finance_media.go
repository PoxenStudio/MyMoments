package httpapi

import "net/http"

func (s *Server) registerFinanceMediaRoutes(mux *http.ServeMux, api string) {
	mux.Handle("POST "+api+"/finance/entries/{id}/attachments", s.requireAuth(http.HandlerFunc(s.handleFinanceEntryAttachmentUpload)))
	mux.Handle("GET "+api+"/finance/entries/{id}/attachments", s.requireAuth(http.HandlerFunc(s.handleFinanceEntryAttachmentsList)))
	mux.Handle("GET "+api+"/finance/attachments/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceAttachmentGet)))
	mux.Handle("DELETE "+api+"/finance/attachments/{id}", s.requireAuth(http.HandlerFunc(s.handleFinanceAttachmentDelete)))
}
