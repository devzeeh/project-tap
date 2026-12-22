package payment

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	authentication "project-tap/internal/auth"
	"project-tap/internal/middleware"
	jsonwrite "project-tap/internal/pkg/handler"
)

// Handler handles HTTP requests for payments, POS checkouts, and transit taps.
type Handler struct {
	svc *Service
}

// NewHandler initializes a payment HTTP handler.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// CalculateFareHandler calculates transit fare and discounts for a given distance and card.
func (h *Handler) CalculateFareHandler(w http.ResponseWriter, r *http.Request) {
	var req CalculateFareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	calc, err := h.svc.CalculateTransportFare(req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Fare calculated successfully",
		Data:    calc,
	})
}

// TransportTapHandler handles contactless transport taps from hardware or transit displays.
func (h *Handler) TransportTapHandler(w http.ResponseWriter, r *http.Request) {
	var req TransportTapRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	receipt, err := h.svc.ProcessTransportTap(r.Context(), req)
	if err != nil {
		log.Printf("TransportTapHandler error: %v", err)
		if errors.Is(err, ErrDoubleTapDetected) {
			writeErr(w, http.StatusTooManyRequests, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Fare payment processed successfully",
		Data:    receipt,
	})
}

// RetailCheckoutHandler handles itemized POS checkouts and card taps.
func (h *Handler) RetailCheckoutHandler(w http.ResponseWriter, r *http.Request) {
	var req RetailCheckoutRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	receipt, err := h.svc.ProcessRetailCheckout(r.Context(), req)
	if err != nil {
		log.Printf("RetailCheckoutHandler error: %v", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Retail payment processed successfully",
		Data:    receipt,
	})
}

// GetFareConfigHandler returns the transit fare configuration for a merchant.
func (h *Handler) GetFareConfigHandler(w http.ResponseWriter, r *http.Request) {
	merchantID := r.PathValue("merchant_id")
	if merchantID == "" {
		merchantID = r.URL.Query().Get("merchant_id")
	}
	if merchantID == "" {
		writeErr(w, http.StatusBadRequest, "Merchant ID is required")
		return
	}

	cfg, err := h.svc.GetFareConfig(merchantID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Failed to fetch fare configuration")
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Fare configuration fetched successfully",
		Data:    cfg,
	})
}

// UpdateFareConfigHandler updates the dynamic per-km fare and promotions.
func (h *Handler) UpdateFareConfigHandler(w http.ResponseWriter, r *http.Request) {
	merchantID := r.PathValue("merchant_id")
	if merchantID == "" {
		writeErr(w, http.StatusBadRequest, "Merchant ID is required in URL path")
		return
	}

	var cfg TransportFareConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request payload")
		return
	}
	cfg.MerchantID = merchantID

	if err := h.svc.UpdateFareConfig(cfg); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Fare configuration updated successfully",
	})
}

// CardLookupHandler provides pre-flight card balance and discount verification checks.
func (h *Handler) CardLookupHandler(w http.ResponseWriter, r *http.Request) {
	identifier := r.PathValue("identifier")
	if identifier == "" {
		identifier = r.URL.Query().Get("identifier")
	}
	if identifier == "" {
		writeErr(w, http.StatusBadRequest, "Card number or UID is required")
		return
	}

	card, err := h.svc.LookupCard(identifier)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Card verified",
		Data:    card,
	})
}

// ManagerRefundHandler processes financial refunds and card freezing authorized by managers or super admins.
func (h *Handler) ManagerRefundHandler(w http.ResponseWriter, r *http.Request) {
	var req ManagerRefundRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	if txnID := r.PathValue("txn_id"); txnID != "" {
		req.TransactionID = txnID
	}

	var managerUserID string
	if claims, ok := r.Context().Value(middleware.UserClaimsKey).(*authentication.JWTClaims); ok && claims != nil {
		managerUserID = claims.UserID
	}

	result, err := h.svc.ProcessManagerRefund(r.Context(), managerUserID, req)
	if err != nil {
		log.Printf("ManagerRefundHandler error: %v", err)
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Refund processed and balance restored successfully",
		Data:    result,
	})
}

// TransactionLookupHandler retrieves details of a specific transaction ID for refund inspection.
func (h *Handler) TransactionLookupHandler(w http.ResponseWriter, r *http.Request) {
	txnID := r.PathValue("txn_id")
	if txnID == "" {
		txnID = r.URL.Query().Get("txn_id")
	}
	if txnID == "" {
		writeErr(w, http.StatusBadRequest, "Transaction ID is required")
		return
	}

	details, err := h.svc.GetTransactionDetails(txnID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}

	jsonwrite.WriteJSON(w, http.StatusOK, jsonwrite.APIResponse{
		Success: true,
		Message: "Transaction details retrieved",
		Data:    details,
	})
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	jsonwrite.WriteJSON(w, status, jsonwrite.APIResponse{
		Success: false,
		Message: msg,
	})
}
