package payment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"project-tap/internal/pkg/database"
)

// Repository handles database operations for payment flows.
type Repository struct {
	store database.Store
}

// NewRepository initializes a new payment repository.
func NewRepository(store database.Store) *Repository {
	r := &Repository{store: store}
	r.ensureTables()
	return r
}

// ensureTables creates the supporting tables if they do not exist yet.
func (r *Repository) ensureTables() {
	_, _ = r.store.Exec(`
		CREATE TABLE IF NOT EXISTS transport_fare_configs (
			id INT NOT NULL AUTO_INCREMENT,
			merchant_id VARCHAR(50) NOT NULL,
			base_fare DECIMAL(10,2) NOT NULL DEFAULT '15.00',
			base_km DECIMAL(5,2) NOT NULL DEFAULT '4.00',
			per_km_rate DECIMAL(10,2) NOT NULL DEFAULT '2.00',
			promo_discount_percent DECIMAL(5,2) NOT NULL DEFAULT '0.00',
			promo_name VARCHAR(100) DEFAULT NULL,
			is_promo_active TINYINT(1) NOT NULL DEFAULT '0',
			created_at TIMESTAMP NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			PRIMARY KEY (id),
			UNIQUE KEY idx_merchant_fare (merchant_id),
			CONSTRAINT fk_merchant_fare FOREIGN KEY (merchant_id) REFERENCES merchants (merchant_id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
	`)

	_, _ = r.store.Exec(`
		CREATE TABLE IF NOT EXISTS transaction_items (
			id BIGINT NOT NULL AUTO_INCREMENT,
			transaction_id VARCHAR(50) NOT NULL,
			item_name VARCHAR(150) NOT NULL,
			unit_price DECIMAL(10,2) NOT NULL,
			quantity INT NOT NULL DEFAULT '1',
			subtotal DECIMAL(10,2) NOT NULL,
			PRIMARY KEY (id),
			KEY idx_txn_id (transaction_id),
			CONSTRAINT fk_txn_items FOREIGN KEY (transaction_id) REFERENCES transactions (transaction_id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
	`)
}

// GetFareConfig retrieves the transport fare config for a merchant, or returns default values.
func (r *Repository) GetFareConfig(merchantID string) (*TransportFareConfig, error) {
	row := r.store.QueryRow(`
		SELECT id, merchant_id, base_fare, base_km, per_km_rate, promo_discount_percent, promo_name, is_promo_active, created_at, updated_at
		FROM transport_fare_configs
		WHERE merchant_id = ?
	`, merchantID)

	var cfg TransportFareConfig
	var promoName sql.NullString
	err := row.Scan(
		&cfg.ID, &cfg.MerchantID, &cfg.BaseFare, &cfg.BaseKm, &cfg.PerKmRate,
		&cfg.PromoDiscountPercent, &promoName, &cfg.IsPromoActive, &cfg.CreatedAt, &cfg.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Return sensible defaults if no merchant-specific config has been saved yet
			return &TransportFareConfig{
				MerchantID:           merchantID,
				BaseFare:             decimal.NewFromFloat(15.00),
				BaseKm:               decimal.NewFromFloat(4.00),
				PerKmRate:            decimal.NewFromFloat(2.00),
				PromoDiscountPercent: decimal.Zero,
				IsPromoActive:        false,
			}, nil
		}
		return nil, fmt.Errorf("query fare config: %w", err)
	}
	if promoName.Valid {
		cfg.PromoName = promoName.String
	}
	return &cfg, nil
}

// UpsertFareConfig inserts or updates the merchant's transport fare settings.
func (r *Repository) UpsertFareConfig(cfg TransportFareConfig) error {
	query := `
		INSERT INTO transport_fare_configs 
			(merchant_id, base_fare, base_km, per_km_rate, promo_discount_percent, promo_name, is_promo_active)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			base_fare = VALUES(base_fare),
			base_km = VALUES(base_km),
			per_km_rate = VALUES(per_km_rate),
			promo_discount_percent = VALUES(promo_discount_percent),
			promo_name = VALUES(promo_name),
			is_promo_active = VALUES(is_promo_active),
			updated_at = CURRENT_TIMESTAMP
	`
	_, err := r.store.Exec(query,
		cfg.MerchantID, cfg.BaseFare, cfg.BaseKm, cfg.PerKmRate,
		cfg.PromoDiscountPercent, cfg.PromoName, cfg.IsPromoActive,
	)
	if err != nil {
		return fmt.Errorf("upsert fare config: %w", err)
	}
	return nil
}

// GetCardForPayment looks up card status, balance, and owner info by card number or RFID UID.
func (r *Repository) GetCardForPayment(cardIdentifier string) (*CardPaymentProfile, error) {
	query := `
		SELECT 
			c.card_number, c.card_uid, c.user_id, COALESCE(u.name, 'Valued Cardholder'), COALESCE(u.email, ''),
			c.card_type, c.discount_verified, c.balance, c.loyalty_points, c.status
		FROM cards c
		LEFT JOIN users u ON c.user_id = u.user_id
		WHERE c.card_number = ? OR c.card_uid = ?
		LIMIT 1
	`
	row := r.store.QueryRow(query, cardIdentifier, cardIdentifier)

	var p CardPaymentProfile
	var userID sql.NullString
	var discountVerified int
	err := row.Scan(
		&p.CardNumber, &p.CardUID, &userID, &p.UserName, &p.UserEmail,
		&p.CardType, &discountVerified, &p.Balance, &p.LoyaltyPoints, &p.Status,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("Card not found. Please verify card number or tap UID.")
		}
		return nil, fmt.Errorf("query card: %w", err)
	}
	if userID.Valid {
		p.UserID = userID.String
	}
	p.DiscountVerified = discountVerified == 1
	return &p, nil
}

// GetTerminalMerchant validates and returns details of the terminal and its assigned merchant.
func (r *Repository) GetTerminalMerchant(terminalID, merchantID string) (*TerminalMerchantProfile, error) {
	query := `
		SELECT 
			m.merchant_id, m.business_name, m.business_type, m.commission_rate, m.user_id,
			t.terminal_id, t.terminal_sn, t.device_name, t.status
		FROM merchants m
		JOIN terminals t ON (t.merchant_id = m.merchant_id)
		WHERE m.merchant_id = ? AND (t.terminal_id = ? OR t.terminal_sn = ?)
		LIMIT 1
	`
	row := r.store.QueryRow(query, merchantID, terminalID, terminalID)

	var p TerminalMerchantProfile
	err := row.Scan(
		&p.MerchantID, &p.BusinessName, &p.BusinessType, &p.CommissionRate, &p.OwnerUserID,
		&p.TerminalID, &p.TerminalSN, &p.DeviceName, &p.TerminalStatus,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("Active terminal assigned to this merchant could not be found.")
		}
		return nil, fmt.Errorf("query terminal/merchant: %w", err)
	}
	if p.TerminalStatus != "active" {
		return nil, fmt.Errorf("Terminal '%s' is %s and cannot process taps.", p.DeviceName, p.TerminalStatus)
	}
	return &p, nil
}

// ExecutePaymentTx performs atomic balance deduction, point award, and financial transaction recording.
func (r *Repository) ExecutePaymentTx(
	ctx context.Context,
	card *CardPaymentProfile,
	merchant *TerminalMerchantProfile,
	finalAmount decimal.Decimal,
	grossAmount decimal.Decimal,
	discountAmount decimal.Decimal,
	pointsEarned decimal.Decimal,
	serviceFee decimal.Decimal,
	description string,
	items []RetailCartItem,
) (*PaymentReceipt, error) {
	tx, err := r.store.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// 1. Lock card row and re-verify balance
	var currentBalance, currentPoints decimal.Decimal
	var cardStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT balance, loyalty_points, status 
		FROM cards 
		WHERE card_number = ? 
		FOR UPDATE
	`, card.CardNumber).Scan(&currentBalance, &currentPoints, &cardStatus)
	if err != nil {
		return nil, fmt.Errorf("lock card: %w", err)
	}

	if cardStatus != "active" {
		return nil, fmt.Errorf("Card is %s. Payment declined.", cardStatus)
	}

	if currentBalance.LessThan(finalAmount) {
		return nil, fmt.Errorf("Insufficient balance. Required: ₱%s, Available: ₱%s",
			finalAmount.StringFixed(2), currentBalance.StringFixed(2))
	}

	// 2. Deduct balance and credit 0.2% loyalty points
	newBalance := currentBalance.Sub(finalAmount)
	newPoints := currentPoints.Add(pointsEarned)

	_, err = tx.ExecContext(ctx, `
		UPDATE cards 
		SET balance = ?, loyalty_points = ?, updated_at = CURRENT_TIMESTAMP 
		WHERE card_number = ?
	`, newBalance, newPoints, card.CardNumber)
	if err != nil {
		return nil, fmt.Errorf("update card balance: %w", err)
	}

	// 3. Create unique transaction record
	transactionID := fmt.Sprintf("TXN-%d", time.Now().UnixNano())
	now := time.Now()

	processedBy := strings.TrimSpace(merchant.BusinessName)
	if processedBy == "" {
		processedBy = strings.TrimSpace(merchant.DeviceName)
	}
	if processedBy == "" {
		processedBy = merchant.MerchantID
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO transactions 
			(transaction_id, card_number, user_id, merchant_id, terminal_id, transaction_type, amount, service_fee, processed_by, points_earned, status, description, created_at)
		VALUES (?, ?, ?, ?, ?, 'payment', ?, ?, ?, ?, 'completed', ?, ?)
	`,
		transactionID, card.CardNumber, card.UserID, merchant.MerchantID,
		merchant.TerminalID, finalAmount, serviceFee,
		processedBy, pointsEarned, description, now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert transaction: %w", err)
	}

	// 4. Insert itemized retail lines if applicable
	for _, item := range items {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO transaction_items (transaction_id, item_name, unit_price, quantity, subtotal)
			VALUES (?, ?, ?, ?, ?)
		`, transactionID, item.ItemName, item.UnitPrice, item.Quantity, item.Subtotal)
		if err != nil {
			return nil, fmt.Errorf("insert transaction item '%s': %w", item.ItemName, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit payment transaction: %w", err)
	}

	receipt := &PaymentReceipt{
		TransactionID:    transactionID,
		TransactionType:  "Payment",
		Timestamp:        now,
		CardNumber:       card.CardNumber,
		CardHolderName:   card.UserName,
		CardType:         card.CardType,
		DiscountApplied:  discountAmount,
		GrossAmount:      grossAmount,
		FinalAmountPaid:  finalAmount,
		RemainingBalance: newBalance,
		PointsEarned:     pointsEarned,
		NewTotalPoints:   newPoints,
		ServiceFee:       serviceFee,
		MerchantName:     merchant.BusinessName,
		TerminalName:     merchant.DeviceName,
		Description:      description,
		Items:            items,
		EmailSent:        false,
	}

	return receipt, nil
}

// GetMerchantsForTerminal retrieves active merchants and their active terminals, optionally filtering by business type.
func (r *Repository) GetMerchantsForTerminal(filterType string) []MerchantOption {
	query := `
		SELECT 
			m.merchant_id, m.business_name, m.business_type,
			t.terminal_id, t.terminal_sn, t.device_name, COALESCE(t.location_details, '')
		FROM merchants m
		JOIN terminals t ON (t.merchant_id = m.merchant_id)
		WHERE (m.status = 'active' OR m.status = 'approved') 
		  AND t.status = 'active'
	`
	args := []any{}
	if filterType != "" {
		query += " AND m.business_type = ?"
		args = append(args, filterType)
	}
	query += " ORDER BY m.business_name ASC, t.device_name ASC"

	rows, err := r.store.Query(query, args...)
	if err != nil {
		return []MerchantOption{}
	}
	defer rows.Close()

	merchantMap := make(map[string]*MerchantOption)
	merchantOrder := []string{}

	for rows.Next() {
		var mID, mName, mType, tID, tSN, tDev, tLoc string
		if err := rows.Scan(&mID, &mName, &mType, &tID, &tSN, &tDev, &tLoc); err != nil {
			continue
		}

		if _, exists := merchantMap[mID]; !exists {
			merchantMap[mID] = &MerchantOption{
				ID:           mID,
				Name:         mName,
				BusinessType: mType,
				Terminals:    []TerminalInfo{},
			}
			merchantOrder = append(merchantOrder, mID)
		}

		merchantMap[mID].Terminals = append(merchantMap[mID].Terminals, TerminalInfo{
			TerminalID:      tID,
			TerminalSN:      tSN,
			DeviceName:      tDev,
			LocationDetails: tLoc,
		})
	}

	results := make([]MerchantOption, 0, len(merchantOrder))
	for _, id := range merchantOrder {
		results = append(results, *merchantMap[id])
	}
	return results
}

// ExecuteManagerRefundTx executes an atomic refund transaction, restores card balance,
// claws back transaction points, optionally freezes a suspicious card, and updates the ledger.
func (r *Repository) ExecuteManagerRefundTx(
	ctx context.Context,
	managerUserID string,
	req ManagerRefundRequest,
) (*RefundResult, *CardPaymentProfile, error) {
	tx, err := r.store.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback()

	// 1. Lock original transaction row
	var origID, cardNum, origUserID, merchantID, termID, txnType, txnStatus, origDesc, storeName string
	var txnAmount, serviceFee, pointsEarned decimal.Decimal
	err = tx.QueryRowContext(ctx, `
		SELECT t.transaction_id, t.card_number, COALESCE(t.user_id, ''), COALESCE(t.merchant_id, ''),
		       COALESCE(t.terminal_id, ''), t.transaction_type, t.amount, t.service_fee, t.points_earned, t.status, COALESCE(t.description, ''),
		       COALESCE(m.business_name, 'UniCard Store')
		FROM transactions t
		LEFT JOIN merchants m ON t.merchant_id = m.merchant_id
		WHERE t.transaction_id = ? 
		FOR UPDATE
	`, req.TransactionID).Scan(&origID, &cardNum, &origUserID, &merchantID, &termID, &txnType, &txnAmount, &serviceFee, &pointsEarned, &txnStatus, &origDesc, &storeName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, errors.New("Transaction record not found.")
		}
		return nil, nil, fmt.Errorf("lock transaction: %w", err)
	}

	var alreadyRefunded bool
	err = tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM transactions 
			WHERE transaction_type IN ('refund', 'reversal') 
			  AND status = 'completed'
			  AND description LIKE CONCAT('%', ?, '%')
		)
	`, req.TransactionID).Scan(&alreadyRefunded)
	if err != nil {
		return nil, nil, fmt.Errorf("check existing refund: %w", err)
	}

	if alreadyRefunded || txnStatus == "refunded" {
		return nil, nil, errors.New("Transaction has already been refunded.")
	}
	if txnStatus != "completed" {
		return nil, nil, fmt.Errorf("Cannot refund transaction with status '%s'.", txnStatus)
	}
	if txnType != "payment" {
		return nil, nil, fmt.Errorf("Cannot refund transaction of type '%s'.", txnType)
	}

	// 2. Lock card row
	var currentBalance, currentPoints decimal.Decimal
	var cardStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT balance, loyalty_points, status 
		FROM cards 
		WHERE card_number = ? 
		FOR UPDATE
	`, cardNum).Scan(&currentBalance, &currentPoints, &cardStatus)
	if err != nil {
		return nil, nil, fmt.Errorf("lock card: %w", err)
	}

	// 3. Restore balance & claw back rewards points
	newBalance := currentBalance.Add(txnAmount)
	clawedBackPoints := pointsEarned
	newPoints := currentPoints.Sub(clawedBackPoints)
	if newPoints.IsNegative() {
		newPoints = decimal.Zero
	}

	// 4. Update card status (freeze card if suspected fraud/loss was flagged)
	newCardStatus := cardStatus
	if req.FreezeCard {
		newCardStatus = "blocked"
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE cards 
		SET balance = ?, loyalty_points = ?, status = ?, updated_at = CURRENT_TIMESTAMP 
		WHERE card_number = ?
	`, newBalance, newPoints, newCardStatus, cardNum)
	if err != nil {
		return nil, nil, fmt.Errorf("restore card balance: %w", err)
	}

	// 5. Record refund ledger entry
	refundTxnID := fmt.Sprintf("TXN-RFD-%d", time.Now().UnixNano())
	now := time.Now()
	refundDesc := fmt.Sprintf("Refund for %s (%s)", req.TransactionID, req.Reason)
	if req.Notes != "" {
		refundDesc += fmt.Sprintf(" - %s", req.Notes)
	}

	// Resolve approver name (username/name of authorizing manager or store name)
	var approverName string
	if managerUserID != "" {
		_ = tx.QueryRowContext(ctx, `
			SELECT COALESCE(NULLIF(username, ''), NULLIF(name, ''), '') 
			FROM users 
			WHERE user_id = ?
		`, managerUserID).Scan(&approverName)
	}
	if approverName == "" {
		if storeName != "" && storeName != "UniCard Store" {
			approverName = storeName
		} else {
			approverName = "Store Manager"
		}
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO transactions 
			(transaction_id, card_number, user_id, merchant_id, terminal_id, transaction_type, amount, service_fee, processed_by, points_earned, status, description, created_at)
		VALUES (?, ?, ?, ?, ?, 'refund', ?, ?, ?, ?, 'completed', ?, ?)
	`,
		refundTxnID, cardNum, origUserID, merchantID, termID,
		txnAmount, serviceFee, approverName, decimal.Zero, refundDesc, now,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("insert refund transaction: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("commit refund: %w", err)
	}

	// 7. Fetch cardholder profile for receipt email
	cardProfile, _ := r.GetCardForPayment(cardNum)

	result := &RefundResult{
		RefundTransactionID:   refundTxnID,
		OriginalTransactionID: req.TransactionID,
		CardNumber:            cardNum,
		CardHolderName:        "Valued Cardholder",
		StoreName:             storeName,
		ApprovedBy:            approverName,
		RefundedAmount:        txnAmount,
		NewBalance:            newBalance,
		ClawedBackPoints:      clawedBackPoints,
		CardStatus:            newCardStatus,
		Reason:                req.Reason,
		RefundedAt:            now,
	}
	if cardProfile != nil {
		result.CardHolderName = cardProfile.UserName
	}

	return result, cardProfile, nil
}

// GetTransactionByID retrieves details of a specific transaction for refund inspection.
func (r *Repository) GetTransactionByID(txnID string) (*TransactionLookupResponse, error) {
	query := `
		SELECT 
			t.transaction_id, COALESCE(t.card_number, ''), COALESCE(u.name, 'Cardholder'),
			COALESCE(c.status, 'unknown'), COALESCE(m.business_name, 'UniCard Merchant'),
			COALESCE(term.device_name, 'Terminal'), COALESCE(t.amount, 0),
			COALESCE(t.points_earned, 0), t.status, COALESCE(t.description, ''), t.created_at, t.transaction_type
		FROM transactions t
		LEFT JOIN users u ON t.user_id = u.user_id
		LEFT JOIN cards c ON t.card_number = c.card_number
		LEFT JOIN merchants m ON t.merchant_id = m.merchant_id
		LEFT JOIN terminals term ON t.terminal_id = term.terminal_id
		WHERE t.transaction_id = ?
		LIMIT 1
	`
	row := r.store.QueryRow(query, txnID)

	var res TransactionLookupResponse
	var txnType string
	err := row.Scan(
		&res.TransactionID, &res.CardNumber, &res.CardHolderName,
		&res.CardStatus, &res.MerchantName, &res.TerminalName,
		&res.Amount, &res.PointsEarned, &res.Status,
		&res.Description, &res.CreatedAt, &txnType,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("Transaction reference ID not found.")
		}
		return nil, fmt.Errorf("lookup transaction: %w", err)
	}

	var alreadyRefunded bool
	_ = r.store.QueryRow(`
		SELECT EXISTS (
			SELECT 1 FROM transactions 
			WHERE transaction_type IN ('refund', 'reversal') 
			  AND status = 'completed'
			  AND description LIKE CONCAT('%', ?, '%')
		)
	`, txnID).Scan(&alreadyRefunded)

	res.IsRefundable = (txnType == "payment" && res.Status == "completed" && !alreadyRefunded)
	return &res, nil
}



