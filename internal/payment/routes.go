package payment

import "net/http"

// RegisterRoutes registers payment, POS, and transport endpoints on the ServeMux.
func RegisterRoutes(mux *http.ServeMux, h *Handler, requireManager func(http.Handler) http.Handler) {
	// API Endpoints
	mux.HandleFunc("POST /v1/payment/transport/calculate-fare", h.CalculateFareHandler)
	mux.HandleFunc("POST /v1/payment/transport/tap", h.TransportTapHandler)
	mux.HandleFunc("POST /v1/payment/retail/checkout", h.RetailCheckoutHandler)
	mux.HandleFunc("GET /v1/payment/merchant/{merchant_id}/fare-config", h.GetFareConfigHandler)
	mux.HandleFunc("POST /v1/payment/merchant/{merchant_id}/fare-config", h.UpdateFareConfigHandler)
	mux.HandleFunc("GET /v1/payment/card/{identifier}", h.CardLookupHandler)

	// Transaction Inspection Endpoint
	mux.HandleFunc("GET /v1/payment/transactions/{txn_id}", h.TransactionLookupHandler)

	// Manager-Only Refund Endpoints (Protected: only merchant_admin and super_admin permitted)
	mux.Handle("POST /v1/merchant/{username}/transactions/{txn_id}/refund", requireManager(http.HandlerFunc(h.ManagerRefundHandler)))
	mux.Handle("POST /v1/payment/transactions/{txn_id}/refund", requireManager(http.HandlerFunc(h.ManagerRefundHandler)))
}


