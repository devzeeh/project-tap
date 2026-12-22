package payment

import (
	"time"

	"github.com/shopspring/decimal"
)

// TransportFareConfig represents dynamic fare and promotional settings configured by a transit merchant.
type TransportFareConfig struct {
	ID                   int             `json:"id"`
	MerchantID           string          `json:"merchant_id"`
	BaseFare             decimal.Decimal `json:"base_fare"`               // Minimum fare for base distance (default ₱15.00)
	BaseKm               decimal.Decimal `json:"base_km"`                 // Base distance threshold (default 4.00 km)
	PerKmRate            decimal.Decimal `json:"per_km_rate"`             // Rate per additional km (default ₱2.00/km)
	PromoDiscountPercent decimal.Decimal `json:"promo_discount_percent"` // Merchant promotional discount percentage (0 - 100)
	PromoName            string          `json:"promo_name"`              // Optional name for promotion
	IsPromoActive        bool            `json:"is_promo_active"`         // Whether the promotion is currently active
	CreatedAt            time.Time       `json:"created_at"`
	UpdatedAt            time.Time       `json:"updated_at"`
}

// FareCalculation contains the breakdown of a transit fare.
type FareCalculation struct {
	DistanceKm          decimal.Decimal `json:"distance_km"`
	BaseFare            decimal.Decimal `json:"base_fare"`
	BaseKm              decimal.Decimal `json:"base_km"`
	PerKmRate           decimal.Decimal `json:"per_km_rate"`
	GrossFare           decimal.Decimal `json:"gross_fare"`
	ConcessionEligible  bool            `json:"concession_eligible"`
	ConcessionType      string          `json:"concession_type"`       // e.g. "student", "pwd", "senior"
	ConcessionDiscount  decimal.Decimal `json:"concession_discount"`   // 20% discount amount
	PromoDiscount       decimal.Decimal `json:"promo_discount"`        // Merchant promo amount
	PromoName           string          `json:"promo_name,omitempty"`
	FinalFare           decimal.Decimal `json:"final_fare"`            // Final amount to deduct
	CashbackPoints      decimal.Decimal `json:"cashback_points"`       // 0.2% reward points
	CardNumber          string          `json:"card_number,omitempty"`
	CardBalance         decimal.Decimal `json:"card_balance,omitempty"`
	HasSufficientFunds  bool            `json:"has_sufficient_funds"`
	DeficitAmount       decimal.Decimal `json:"deficit_amount,omitempty"`
}

// CalculateFareRequest request payload to preview fare breakdown.
type CalculateFareRequest struct {
	CardIdentifier string          `json:"card_identifier"` // Card number or RFID UID
	MerchantID     string          `json:"merchant_id"`
	DistanceKm     decimal.Decimal `json:"distance_km"`
}

// TransportTapRequest payload sent by transit hardware/terminal when a passenger taps card.
type TransportTapRequest struct {
	CardIdentifier string          `json:"card_identifier"` // Card number or RFID UID
	MerchantID     string          `json:"merchant_id"`
	TerminalID     string          `json:"terminal_id"`
	DistanceKm     decimal.Decimal `json:"distance_km"`
	RouteNote      string          `json:"route_note,omitempty"`
}

// RetailCartItem represents a single item line in a retail POS cart.
type RetailCartItem struct {
	ItemName  string          `json:"item_name"`
	UnitPrice decimal.Decimal `json:"unit_price"`
	Quantity  int             `json:"quantity"`
	Subtotal  decimal.Decimal `json:"subtotal"`
}

// RetailCheckoutRequest payload sent by retail POS upon card tap.
type RetailCheckoutRequest struct {
	CardIdentifier string           `json:"card_identifier"` // Card number or RFID UID
	MerchantID     string           `json:"merchant_id"`
	TerminalID     string           `json:"terminal_id"`
	Items          []RetailCartItem `json:"items,omitempty"`
	CustomAmount   decimal.Decimal  `json:"custom_amount,omitempty"`
	ApplyDiscount  bool             `json:"apply_discount"` // Whether 20% discount is permitted for this retail sale
	Notes          string           `json:"notes,omitempty"`
}

// CardPaymentProfile represents resolved cardholder identity and balance.
type CardPaymentProfile struct {
	CardNumber       string          `json:"card_number"`
	CardUID          string          `json:"card_uid"`
	UserID           string          `json:"user_id"`
	UserName         string          `json:"user_name"`
	UserEmail        string          `json:"user_email"`
	CardType         string          `json:"card_type"` // regular, student, pwd, senior
	DiscountVerified bool            `json:"discount_verified"`
	Balance          decimal.Decimal `json:"balance"`
	LoyaltyPoints    decimal.Decimal `json:"loyalty_points"`
	Status           string          `json:"status"`
}

// TerminalMerchantProfile represents merchant and terminal authentication details.
type TerminalMerchantProfile struct {
	MerchantID     string          `json:"merchant_id"`
	BusinessName   string          `json:"business_name"`
	BusinessType   string          `json:"business_type"`
	CommissionRate decimal.Decimal `json:"commission_rate"`
	OwnerUserID    string          `json:"owner_user_id"`
	TerminalID     string          `json:"terminal_id"`
	TerminalSN     string          `json:"terminal_sn"`
	DeviceName     string          `json:"device_name"`
	TerminalStatus string          `json:"terminal_status"`
}

// PaymentReceipt detailed receipt returned after processing a payment.
type PaymentReceipt struct {
	TransactionID      string           `json:"transaction_id"`
	TransactionType    string           `json:"transaction_type"` // "Transport Fare" or "Retail POS"
	Timestamp          time.Time        `json:"timestamp"`
	CardNumber         string           `json:"card_number"`
	CardHolderName     string           `json:"card_holder_name"`
	CardType           string           `json:"card_type"`
	DiscountApplied    decimal.Decimal  `json:"discount_applied"`
	GrossAmount        decimal.Decimal  `json:"gross_amount"`
	FinalAmountPaid    decimal.Decimal  `json:"final_amount_paid"`
	RemainingBalance   decimal.Decimal  `json:"remaining_balance"`
	PointsEarned       decimal.Decimal  `json:"points_earned"`
	NewTotalPoints     decimal.Decimal  `json:"new_total_points"`
	ServiceFee         decimal.Decimal  `json:"service_fee"`
	MerchantName       string           `json:"merchant_name"`
	TerminalName       string           `json:"terminal_name"`
	Description        string           `json:"description"`
	Items              []RetailCartItem `json:"items,omitempty"`
	DistanceKm         decimal.Decimal  `json:"distance_km,omitempty"`
	EmailSent          bool             `json:"email_sent"`
}

// TerminalInfo holds active terminal data for dropdowns
type TerminalInfo struct {
	TerminalID      string `json:"terminal_id"`
	TerminalSN      string `json:"terminal_sn"`
	DeviceName      string `json:"device_name"`
	LocationDetails string `json:"location_details"`
}

// MerchantOption holds active merchant data with terminals
type MerchantOption struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	BusinessType string         `json:"business_type"`
	Terminals    []TerminalInfo `json:"terminals"`
}

// TerminalPageData provides data to retail_pos.html and transport_terminal.html views
type TerminalPageData struct {
	Title         string
	Mode          string // "retail" or "transport"
	Merchants     []MerchantOption
	MerchantsJSON any
}

// ManagerRefundRequest payload submitted by a manager or super admin to reverse a transaction
type ManagerRefundRequest struct {
	TransactionID string `json:"transaction_id"`
	Reason        string `json:"reason"`      // e.g. "Customer Return", "Accidental Double Tap", "Suspected Fraud"
	Notes         string `json:"notes,omitempty"`
	FreezeCard    bool   `json:"freeze_card"` // Whether to lock/freeze the card to prevent further unauthorized taps
}

// RefundResult details returned after a refund is successfully processed
type RefundResult struct {
	RefundTransactionID   string          `json:"refund_transaction_id"`
	OriginalTransactionID string          `json:"original_transaction_id"`
	CardNumber            string          `json:"card_number"`
	CardHolderName        string          `json:"card_holder_name"`
	StoreName             string          `json:"store_name,omitempty"`
	ApprovedBy            string          `json:"approved_by,omitempty"`
	RefundedAmount        decimal.Decimal `json:"refunded_amount"`
	NewBalance            decimal.Decimal `json:"new_balance"`
	ClawedBackPoints      decimal.Decimal `json:"clawed_back_points"`
	CardStatus            string          `json:"card_status"`
	Reason                string          `json:"reason"`
	RefundedAt            time.Time       `json:"refunded_at"`
}

// TransactionLookupResponse holds details for looking up a transaction before issuing a refund
type TransactionLookupResponse struct {
	TransactionID  string          `json:"transaction_id"`
	CardNumber     string          `json:"card_number"`
	CardHolderName string          `json:"card_holder_name"`
	CardStatus     string          `json:"card_status"`
	MerchantName   string          `json:"merchant_name"`
	TerminalName   string          `json:"terminal_name"`
	Amount         decimal.Decimal `json:"amount"`
	PointsEarned   decimal.Decimal `json:"points_earned"`
	Status         string          `json:"status"`
	Description    string          `json:"description"`
	CreatedAt      time.Time       `json:"created_at"`
	IsRefundable   bool            `json:"is_refundable"`
}



