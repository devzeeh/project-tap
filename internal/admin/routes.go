package admin

import "net/http"

// RegisterRoutes wires all administrative endpoints onto the given mux, wrapping them in an authentication middleware.
func RegisterRoutes(mux *http.ServeMux, h *Handler, requireAdmin func(http.Handler) http.Handler) {
	mux.Handle("GET /v1/admin/{username}/dashboard-data", requireAdmin(http.HandlerFunc(h.AdminDashboardDataHandler)))
	mux.Handle("GET /v1/admin/{username}/merchants-data", requireAdmin(http.HandlerFunc(h.MerchantManagementDataHandler)))
	mux.Handle("GET /v1/admin/{username}/terminals-data", requireAdmin(http.HandlerFunc(h.TerminalRegistryDataHandler)))
	mux.Handle("GET /v1/admin/{username}/terminals/unassigned", requireAdmin(http.HandlerFunc(h.GetUnassignedTerminalsHandler)))
	mux.Handle("GET /v1/admin/{username}/terminals/{sn}/logs", requireAdmin(http.HandlerFunc(h.GetTerminalLogsHandler)))
	mux.Handle("POST /v1/admin/{username}/terminals/add", requireAdmin(http.HandlerFunc(h.AddTerminalHandler)))
	mux.Handle("GET /v1/admin/{username}/terminal-requests-data", requireAdmin(http.HandlerFunc(h.TerminalRequestsDataHandler)))
	mux.Handle("POST /v1/admin/{username}/terminal-requests/{id}/approve", requireAdmin(http.HandlerFunc(h.ApproveTerminalRequestHandler)))
	mux.Handle("POST /v1/admin/{username}/terminal-requests/{id}/reject", requireAdmin(http.HandlerFunc(h.RejectTerminalRequestHandler)))
	mux.Handle("GET /v1/admin/{username}/transactions", requireAdmin(http.HandlerFunc(h.AllTransactionsJSONHandler)))
	mux.Handle("POST /v1/admin/{username}/merchants/add", requireAdmin(http.HandlerFunc(h.AddMerchantHandler)))
	mux.Handle("GET /v1/admin/{username}/merchants/{id}/data", requireAdmin(http.HandlerFunc(h.MerchantInfoDataHandler)))
	mux.Handle("POST /v1/admin/{username}/merchants/{id}/approve", requireAdmin(http.HandlerFunc(h.ApproveMerchantHandler)))
	mux.Handle("POST /v1/admin/{username}/merchants/{id}/approve-documents", requireAdmin(http.HandlerFunc(h.ApproveMerchantDocumentsHandler)))
	mux.Handle("POST /v1/admin/{username}/merchants/{id}/reject", requireAdmin(http.HandlerFunc(h.RejectMerchantHandler)))
	mux.Handle("POST /v1/admin/{username}/merchants/{id}/suspend", requireAdmin(http.HandlerFunc(h.SuspendMerchantHandler)))
	mux.Handle("DELETE /v1/admin/{username}/merchants/{id}/delete", requireAdmin(http.HandlerFunc(h.DeleteMerchantHandler)))
	mux.Handle("GET /v1/admin/{username}/card-inventory-data", requireAdmin(http.HandlerFunc(h.CardInventoryDataHandler)))
	mux.Handle("POST /v1/admin/{username}/cards/{id}/block", requireAdmin(http.HandlerFunc(h.BlockCardHandler)))
	mux.Handle("POST /v1/admin/{username}/addcardauth", requireAdmin(http.HandlerFunc(h.AddCardHandler)))
	mux.Handle("POST /v1/admin/{username}/deactivatecardauth", requireAdmin(http.HandlerFunc(h.DeactivateCardHanlder)))
	mux.Handle("POST /v1/admin/{username}/deletecardauth", requireAdmin(http.HandlerFunc(h.DeleteCardHandler)))
}
