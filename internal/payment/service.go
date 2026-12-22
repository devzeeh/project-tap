package payment

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"project-tap/internal/user"
)

// ErrDoubleTapDetected is returned when a card is tapped within the anti-passback cooldown window.
var ErrDoubleTapDetected = errors.New("Card was recently tapped. Please wait a moment before tapping again.")

// Service coordinates business logic for retail POS and transport payments.
type Service struct {
	repo         *Repository
	mailer       *user.SMTPMailer
	tapMutex     sync.Mutex
	recentTaps   map[string]time.Time
	cooldownSecs time.Duration
}

// NewService creates a new payment service instance.
func NewService(repo *Repository, mailer *user.SMTPMailer) *Service {
	return &Service{
		repo:         repo,
		mailer:       mailer,
		recentTaps:   make(map[string]time.Time),
		cooldownSecs: 7 * time.Second,
	}
}

// checkAndRecordTap ensures a card cannot be tapped multiple times in rapid succession (anti-passback & double-tap guard).
func (s *Service) checkAndRecordTap(cardNum, terminalID string) error {
	s.tapMutex.Lock()
	defer s.tapMutex.Unlock()

	if s.recentTaps == nil {
		s.recentTaps = make(map[string]time.Time)
	}

	key := strings.ToLower(strings.TrimSpace(cardNum)) + ":" + strings.ToLower(strings.TrimSpace(terminalID))
	now := time.Now()

	// Prune stale entries
	for k, t := range s.recentTaps {
		if now.Sub(t) > s.cooldownSecs*2 {
			delete(s.recentTaps, k)
		}
	}

	if lastTime, exists := s.recentTaps[key]; exists {
		elapsed := now.Sub(lastTime)
		if elapsed < s.cooldownSecs {
			remaining := s.cooldownSecs - elapsed
			return fmt.Errorf("%w (cooldown: %.0fs remaining)", ErrDoubleTapDetected, remaining.Seconds()+1)
		}
	}

	s.recentTaps[key] = now
	return nil
}

// clearTap removes a card's cooldown lock if a transaction aborted prior to completion.
func (s *Service) clearTap(cardNum, terminalID string) {
	s.tapMutex.Lock()
	defer s.tapMutex.Unlock()
	key := strings.ToLower(strings.TrimSpace(cardNum)) + ":" + strings.ToLower(strings.TrimSpace(terminalID))
	delete(s.recentTaps, key)
}

// CalculateTransportFare calculates the distance-based fare, discounts, and cashback points.
func (s *Service) CalculateTransportFare(req CalculateFareRequest) (*FareCalculation, error) {
	if req.DistanceKm.LessThanOrEqual(decimal.Zero) {
		return nil, errors.New("Distance must be greater than 0 km.")
	}

	cfg, err := s.repo.GetFareConfig(req.MerchantID)
	if err != nil {
		return nil, fmt.Errorf("retrieve fare config: %w", err)
	}

	// 1. Calculate Gross Fare: Base Fare + (Total Km - Base Km) * Per Km Rate
	grossFare := cfg.BaseFare
	if req.DistanceKm.GreaterThan(cfg.BaseKm) {
		extraKm := req.DistanceKm.Sub(cfg.BaseKm)
		extraFare := extraKm.Mul(cfg.PerKmRate)
		grossFare = grossFare.Add(extraFare)
	}

	// 2. Resolve Card Details to check 20% concession eligibility
	var concessionEligible bool
	var concessionType string
	var cardBalance decimal.Decimal
	var cardNumber string

	if strings.TrimSpace(req.CardIdentifier) != "" {
		card, err := s.repo.GetCardForPayment(strings.TrimSpace(req.CardIdentifier))
		if err == nil {
			cardNumber = card.CardNumber
			cardBalance = card.Balance
			cType := strings.ToLower(card.CardType)
			if (cType == "student" || cType == "pwd" || cType == "senior") && card.DiscountVerified {
				concessionEligible = true
				concessionType = cType
			}
		}
	}

	// 3. Concession Discount: 20% for Student, Senior, or PWD
	concessionDiscount := decimal.Zero
	if concessionEligible {
		concessionDiscount = grossFare.Mul(decimal.NewFromFloat(0.20))
	}

	// 4. Merchant Promotional Discount
	promoDiscount := decimal.Zero
	if cfg.IsPromoActive && cfg.PromoDiscountPercent.GreaterThan(decimal.Zero) {
		promoRate := cfg.PromoDiscountPercent.Div(decimal.NewFromInt(100))
		promoDiscount = grossFare.Mul(promoRate)
	}

	// 5. Final Fare = Gross - Concession - Promo
	finalFare := grossFare.Sub(concessionDiscount).Sub(promoDiscount)
	if finalFare.IsNegative() {
		finalFare = decimal.Zero
	}

	// 6. Cashback Points: 0.2% of Final Fare
	cashbackPoints := finalFare.Mul(decimal.NewFromFloat(0.002))

	hasSufficient := true
	deficit := decimal.Zero
	if cardNumber != "" && cardBalance.LessThan(finalFare) {
		hasSufficient = false
		deficit = finalFare.Sub(cardBalance)
	}

	return &FareCalculation{
		DistanceKm:         req.DistanceKm,
		BaseFare:           cfg.BaseFare,
		BaseKm:             cfg.BaseKm,
		PerKmRate:          cfg.PerKmRate,
		GrossFare:          grossFare,
		ConcessionEligible: concessionEligible,
		ConcessionType:     concessionType,
		ConcessionDiscount: concessionDiscount,
		PromoDiscount:      promoDiscount,
		PromoName:          cfg.PromoName,
		FinalFare:          finalFare,
		CashbackPoints:     cashbackPoints,
		CardNumber:         cardNumber,
		CardBalance:        cardBalance,
		HasSufficientFunds: hasSufficient,
		DeficitAmount:      deficit,
	}, nil
}

// ProcessTransportTap processes a contactless card tap for a transit trip.
func (s *Service) ProcessTransportTap(ctx context.Context, req TransportTapRequest) (*PaymentReceipt, error) {
	req.CardIdentifier = strings.TrimSpace(req.CardIdentifier)
	req.MerchantID = strings.TrimSpace(req.MerchantID)
	req.TerminalID = strings.TrimSpace(req.TerminalID)

	if req.CardIdentifier == "" {
		return nil, errors.New("Card number or RFID UID is required.")
	}
	if req.MerchantID == "" || req.TerminalID == "" {
		return nil, errors.New("Merchant and terminal IDs are required.")
	}
	if req.DistanceKm.LessThanOrEqual(decimal.Zero) {
		return nil, errors.New("Trip distance must be greater than 0 km.")
	}

	// 1. Verify Card
	card, err := s.repo.GetCardForPayment(req.CardIdentifier)
	if err != nil {
		return nil, err
	}
	if card.Status != "active" {
		return nil, fmt.Errorf("Card is %s. Tap denied.", card.Status)
	}

	// Double-Tap Security Guard: Reject duplicate taps within anti-passback cooldown window
	if err := s.checkAndRecordTap(card.CardNumber, req.TerminalID); err != nil {
		return nil, err
	}

	// 2. Verify Terminal and Merchant
	termMerchant, err := s.repo.GetTerminalMerchant(req.TerminalID, req.MerchantID)
	if err != nil {
		s.clearTap(card.CardNumber, req.TerminalID)
		return nil, err
	}

	// 3. Calculate Fare Breakdown
	calc, err := s.CalculateTransportFare(CalculateFareRequest{
		CardIdentifier: card.CardNumber,
		MerchantID:     req.MerchantID,
		DistanceKm:     req.DistanceKm,
	})
	if err != nil {
		s.clearTap(card.CardNumber, req.TerminalID)
		return nil, err
	}

	if card.Balance.LessThan(calc.FinalFare) {
		s.clearTap(card.CardNumber, req.TerminalID)
		return nil, fmt.Errorf("Insufficient balance. Fare is ₱%s, but card has ₱%s.",
			calc.FinalFare.StringFixed(2), card.Balance.StringFixed(2))
	}

	// 4. Commission / Service Fee Calculation
	serviceFee := calc.FinalFare.Mul(termMerchant.CommissionRate.Div(decimal.NewFromInt(100)))

	totalDiscount := calc.ConcessionDiscount.Add(calc.PromoDiscount)
	desc := fmt.Sprintf("Transit fare (%s km) via %s", req.DistanceKm.StringFixed(1), termMerchant.DeviceName)
	if req.RouteNote != "" {
		desc += fmt.Sprintf(" - %s", req.RouteNote)
	}

	// 5. Execute Atomic Payment
	receipt, err := s.repo.ExecutePaymentTx(
		ctx, card, termMerchant, calc.FinalFare, calc.GrossFare,
		totalDiscount, calc.CashbackPoints, serviceFee, desc, nil,
	)
	if err != nil {
		s.clearTap(card.CardNumber, req.TerminalID)
		return nil, err
	}
	receipt.TransactionType = "Transport Fare"
	receipt.DistanceKm = req.DistanceKm

	// 6. Send Email Receipt Asynchronously
	if card.UserEmail != "" && s.mailer != nil {
		go s.dispatchEmailReceipt(card.UserEmail, receipt)
	}

	return receipt, nil
}

// ProcessRetailCheckout processes itemized retail sales or custom amounts.
func (s *Service) ProcessRetailCheckout(ctx context.Context, req RetailCheckoutRequest) (*PaymentReceipt, error) {
	req.CardIdentifier = strings.TrimSpace(req.CardIdentifier)
	req.MerchantID = strings.TrimSpace(req.MerchantID)
	req.TerminalID = strings.TrimSpace(req.TerminalID)

	if req.CardIdentifier == "" {
		return nil, errors.New("Card number or RFID UID is required.")
	}
	if req.MerchantID == "" || req.TerminalID == "" {
		return nil, errors.New("Merchant and terminal IDs are required.")
	}

	// Calculate Gross Total from items or custom amount
	grossAmount := decimal.Zero
	if len(req.Items) > 0 {
		for i := range req.Items {
			sub := req.Items[i].UnitPrice.Mul(decimal.NewFromInt(int64(req.Items[i].Quantity)))
			req.Items[i].Subtotal = sub
			grossAmount = grossAmount.Add(sub)
		}
	} else if req.CustomAmount.GreaterThan(decimal.Zero) {
		grossAmount = req.CustomAmount
		req.Items = []RetailCartItem{
			{ItemName: "Custom Retail Sale", UnitPrice: grossAmount, Quantity: 1, Subtotal: grossAmount},
		}
	} else {
		return nil, errors.New("Cart is empty. Please add items or enter a transaction amount.")
	}

	// 1. Verify Card
	card, err := s.repo.GetCardForPayment(req.CardIdentifier)
	if err != nil {
		return nil, err
	}
	if card.Status != "active" {
		return nil, fmt.Errorf("Card is %s. Payment declined.", card.Status)
	}

	// 2. Verify Terminal and Merchant
	termMerchant, err := s.repo.GetTerminalMerchant(req.TerminalID, req.MerchantID)
	if err != nil {
		return nil, err
	}

	// 3. Discount logic: 20% discount if eligible user and enabled
	discountAmount := decimal.Zero
	cType := strings.ToLower(card.CardType)
	if req.ApplyDiscount && (cType == "student" || cType == "pwd" || cType == "senior") && card.DiscountVerified {
		discountAmount = grossAmount.Mul(decimal.NewFromFloat(0.20))
	}

	finalAmount := grossAmount.Sub(discountAmount)
	if finalAmount.IsNegative() {
		finalAmount = decimal.Zero
	}

	if card.Balance.LessThan(finalAmount) {
		return nil, fmt.Errorf("Insufficient balance. Total due is ₱%s, available balance is ₱%s.",
			finalAmount.StringFixed(2), card.Balance.StringFixed(2))
	}

	// 4. Cashback points: 0.2%
	pointsEarned := finalAmount.Mul(decimal.NewFromFloat(0.002))

	// 5. Service Fee
	serviceFee := finalAmount.Mul(termMerchant.CommissionRate.Div(decimal.NewFromInt(100)))

	desc := fmt.Sprintf("Retail checkout via %s", termMerchant.DeviceName)
	if req.Notes != "" {
		desc += fmt.Sprintf(" (%s)", req.Notes)
	}

	// 6. Execute Atomic Payment
	receipt, err := s.repo.ExecutePaymentTx(
		ctx, card, termMerchant, finalAmount, grossAmount,
		discountAmount, pointsEarned, serviceFee, desc, req.Items,
	)
	if err != nil {
		return nil, err
	}
	receipt.TransactionType = "Retail POS"

	// 7. Send Email Receipt Asynchronously
	if card.UserEmail != "" && s.mailer != nil {
		go s.dispatchEmailReceipt(card.UserEmail, receipt)
	}

	return receipt, nil
}

// LookupCard retrieves public cardholder information (balance, discount eligibility, status).
func (s *Service) LookupCard(cardIdentifier string) (*CardPaymentProfile, error) {
	return s.repo.GetCardForPayment(cardIdentifier)
}

// GetFareConfig returns merchant's fare configuration.
func (s *Service) GetFareConfig(merchantID string) (*TransportFareConfig, error) {
	return s.repo.GetFareConfig(merchantID)
}

// UpdateFareConfig updates merchant's fare configuration.
func (s *Service) UpdateFareConfig(cfg TransportFareConfig) error {
	if cfg.BaseFare.LessThanOrEqual(decimal.Zero) {
		return errors.New("Base fare must be greater than ₱0.00.")
	}
	if cfg.BaseKm.LessThanOrEqual(decimal.Zero) {
		return errors.New("Base km must be greater than 0.")
	}
	if cfg.PerKmRate.IsNegative() {
		return errors.New("Per km rate cannot be negative.")
	}
	return s.repo.UpsertFareConfig(cfg)
}

// dispatchEmailReceipt formats and sends an email transaction receipt.
func (s *Service) dispatchEmailReceipt(recipientEmail string, r *PaymentReceipt) {
	if recipientEmail == "" || s.mailer == nil {
		return
	}

	var itemsHTML string
	if len(r.Items) > 0 {
		itemsHTML = `<table style="width:100%; border-collapse:collapse; margin-top:15px; font-size:13px;">
			<tr style="border-bottom:1px solid #e2e8f0; color:#64748b; text-align:left;">
				<th style="padding:6px 0;">Item</th>
				<th style="padding:6px 0; text-align:center;">Qty</th>
				<th style="padding:6px 0; text-align:right;">Amount</th>
			</tr>`
		for _, it := range r.Items {
			itemsHTML += fmt.Sprintf(`
				<tr style="border-bottom:1px solid #f1f5f9;">
					<td style="padding:8px 0; color:#1e293b;">%s</td>
					<td style="padding:8px 0; text-align:center; color:#64748b;">%d</td>
					<td style="padding:8px 0; text-align:right; font-weight:600; color:#1e293b;">₱%s</td>
				</tr>`, it.ItemName, it.Quantity, it.Subtotal.StringFixed(2))
		}
		itemsHTML += `</table>`
	}

	discountRow := ""
	if r.DiscountApplied.GreaterThan(decimal.Zero) {
		discountRow = fmt.Sprintf(`
			<div style="display:flex; justify-content:space-between; margin-bottom:8px; color:#16a34a; font-weight:600;">
				<span>Discount Saved (20%%):</span>
				<span>-₱%s</span>
			</div>`, r.DiscountApplied.StringFixed(2))
	}

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
	<html>
	<head><meta charset="UTF-8"><title>UniCard Payment Receipt</title></head>
	<body style="font-family:'Inter', Arial, sans-serif; background-color:#f8fafc; padding:20px; margin:0;">
		<div style="max-width:520px; margin:0 auto; background:#ffffff; border-radius:16px; border:1px solid #e2e8f0; overflow:hidden; box-shadow:0 4px 6px -1px rgba(0,0,0,0.05);">
			<div style="background:#0f172a; padding:24px; text-align:center; color:#ffffff;">
				<h1 style="margin:0; font-size:22px; font-weight:700; letter-spacing:-0.5px;">UniCard Official Receipt</h1>
				<p style="margin:6px 0 0; font-size:12px; color:#94a3b8;">%s</p>
			</div>
			<div style="padding:24px;">
				<div style="text-align:center; padding:16px; background:#f1f5f9; border-radius:12px; margin-bottom:20px;">
					<span style="font-size:12px; font-weight:600; text-transform:uppercase; color:#64748b; letter-spacing:0.5px;">Total Paid</span>
					<div style="font-size:32px; font-weight:800; color:#0f172a; margin-top:4px;">₱%s</div>
					<div style="font-size:12px; color:#10b981; font-weight:600; margin-top:4px;">+₱%s Cashback Points Earned (0.2%%)</div>
				</div>

				<div style="font-size:13px; color:#475569; border-bottom:1px solid #e2e8f0; padding-bottom:16px; margin-bottom:16px;">
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Transaction Ref:</span>
						<span style="font-family:monospace; font-weight:600; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Merchant:</span>
						<span style="font-weight:600; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Terminal:</span>
						<span style="color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Card Number:</span>
						<span style="font-family:monospace; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Remaining Card Balance:</span>
						<span style="font-weight:700; color:#2563eb;">₱%s</span>
					</div>
				</div>

				%s
				%s

				<div style="margin-top:24px; padding-top:16px; border-top:1px dashed #cbd5e1; text-align:center; font-size:11px; color:#94a3b8;">
					Thank you for paying with UniCard contactless system.<br>
					Fast. Secure. Rewarding.
				</div>
			</div>
		</div>
	</body>
	</html>`,
		r.Timestamp.Format("January 02, 2006 at 03:04 PM"),
		r.FinalAmountPaid.StringFixed(2),
		r.PointsEarned.StringFixed(2),
		r.TransactionID,
		r.MerchantName,
		r.TerminalName,
		r.CardNumber,
		r.RemainingBalance.StringFixed(2),
		discountRow,
		itemsHTML,
	)

	// Use user.SMTPMailer
	if s.mailer != nil && s.mailer.Host != "" {
		err := s.sendReceiptMail(recipientEmail, fmt.Sprintf("UniCard Receipt: %s", r.TransactionID), htmlBody)
		if err != nil {
			log.Printf("Failed to send transaction receipt email to %s: %v", recipientEmail, err)
		} else {
			log.Printf("Transaction receipt email sent successfully to %s", recipientEmail)
		}
	}
}

func (s *Service) sendReceiptMail(to, subject, body string) error {
	return s.mailer.SendReceiptEmail(to, subject, body)
}

// GetMerchantsForTerminal retrieves active merchants with their assigned active terminals.
func (s *Service) GetMerchantsForTerminal(filterType string) []MerchantOption {
	return s.repo.GetMerchantsForTerminal(filterType)
}

// ProcessManagerRefund authorizes and completes a financial reversal and optional card freeze.
func (s *Service) ProcessManagerRefund(ctx context.Context, managerUserID string, req ManagerRefundRequest) (*RefundResult, error) {
	req.TransactionID = strings.TrimSpace(req.TransactionID)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.TransactionID == "" {
		return nil, errors.New("Transaction ID is required.")
	}
	if req.Reason == "" {
		return nil, errors.New("Please provide a reason for the refund.")
	}

	result, cardProfile, err := s.repo.ExecuteManagerRefundTx(ctx, managerUserID, req)
	if err != nil {
		return nil, err
	}

	// Dispatch refund email notice to cardholder asynchronously
	if cardProfile != nil && cardProfile.UserEmail != "" && s.mailer != nil {
		go s.dispatchRefundEmail(cardProfile.UserEmail, result)
	}

	return result, nil
}

func (s *Service) dispatchRefundEmail(recipientEmail string, r *RefundResult) {
	securityNotice := ""
	if r.CardStatus == "blocked" {
		securityNotice = `
		<div style="margin:16px 0; padding:12px; background-color:#fef2f2; border:1px solid #fecaca; border-radius:8px; color:#991b1b; font-size:12px;">
			<strong>SECURITY ALERT:</strong> Your UniCard has been frozen/blocked to protect your remaining balance against unauthorized use. Please contact store management or support if you need a card replacement.
		</div>`
	}

	storeDisplay := r.StoreName
	if storeDisplay == "" {
		storeDisplay = "UniCard Store"
	}

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
	<html>
	<head><meta charset="UTF-8"><title>UniCard Refund Confirmation</title></head>
	<body style="font-family:'Inter', Arial, sans-serif; background-color:#f8fafc; padding:20px; margin:0;">
		<div style="max-width:520px; margin:0 auto; background:#ffffff; border-radius:16px; border:1px solid #e2e8f0; overflow:hidden; box-shadow:0 4px 6px -1px rgba(0,0,0,0.05);">
			<div style="background:#0f172a; padding:24px; text-align:center; color:#ffffff;">
				<h1 style="margin:0; font-size:22px; font-weight:700;">UniCard Official Refund Notice</h1>
				<p style="margin:6px 0 0; font-size:12px; color:#94a3b8;">Ref: %s</p>
			</div>
			<div style="padding:24px;">
				<div style="text-align:center; padding:16px; background:#f0fdf4; border:1px solid #bbf7d0; border-radius:12px; margin-bottom:20px;">
					<span style="font-size:11px; font-weight:700; text-transform:uppercase; color:#166534; letter-spacing:0.5px;">Amount Refunded</span>
					<div style="font-size:32px; font-weight:800; color:#15803d; margin-top:4px;">₱%s</div>
					<div style="font-size:12px; color:#64748b; margin-top:4px;">Credited back to your card balance</div>
				</div>

				%s

				<div style="font-size:13px; color:#475569; space-y-2;">
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Store / Merchant:</span>
						<span style="font-weight:700; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Status:</span>
						<span style="font-weight:700; color:#15803d; text-transform:uppercase; font-size:11px; background:#dcfce7; padding:2px 8px; border-radius:9999px;">Refunded</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Reason for Refund:</span>
						<span style="font-weight:600; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Original Transaction:</span>
						<span style="font-family:monospace; font-weight:600; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Card Number:</span>
						<span style="font-family:monospace; color:#0f172a;">%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">New Card Balance:</span>
						<span style="font-weight:700; color:#2563eb;">₱%s</span>
					</div>
					<div style="display:flex; justify-content:space-between; margin-bottom:8px;">
						<span style="color:#64748b;">Reward Points Adjusted:</span>
						<span style="color:#64748b;">-₱%s pts</span>
					</div>
				</div>

				<div style="margin-top:24px; padding-top:16px; border-top:1px dashed #cbd5e1; text-align:center; font-size:11px; color:#94a3b8;">
					Issued by %s.<br>
					UniCard Contactless Payment Ecosystem.
				</div>
			</div>
		</div>
	</body>
	</html>`,
		r.RefundTransactionID,
		r.RefundedAmount.StringFixed(2),
		securityNotice,
		storeDisplay,
		r.Reason,
		r.OriginalTransactionID,
		r.CardNumber,
		r.NewBalance.StringFixed(2),
		r.ClawedBackPoints.StringFixed(2),
		storeDisplay,
	)

	_ = s.sendReceiptMail(recipientEmail, fmt.Sprintf("UniCard Refund Confirmation: %s", r.RefundTransactionID), htmlBody)
}

// GetTransactionDetails retrieves details for an existing transaction to inspect before refund.
func (s *Service) GetTransactionDetails(txnID string) (*TransactionLookupResponse, error) {
	txnID = strings.TrimSpace(txnID)
	if txnID == "" {
		return nil, errors.New("Transaction ID is required.")
	}
	return s.repo.GetTransactionByID(txnID)
}



