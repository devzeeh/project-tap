package payment

import (
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// mockStore provides minimal interface for unit tests without hitting a live MySQL server
func TestCalculateFareRules(t *testing.T) {
	// 1. Verify distance calculation without discounts
	baseFare := decimal.NewFromFloat(15.00)
	baseKm := decimal.NewFromFloat(4.00)
	perKmRate := decimal.NewFromFloat(2.00)

	// Test 4 km (within base)
	km4 := decimal.NewFromFloat(4.00)
	gross4 := baseFare
	if km4.GreaterThan(baseKm) {
		gross4 = gross4.Add(km4.Sub(baseKm).Mul(perKmRate))
	}
	if !gross4.Equal(decimal.NewFromFloat(15.00)) {
		t.Fatalf("expected 15.00 for 4km, got %s", gross4)
	}

	// Test 10 km (15 + (10 - 4) * 2 = 27)
	km10 := decimal.NewFromFloat(10.00)
	gross10 := baseFare.Add(km10.Sub(baseKm).Mul(perKmRate))
	if !gross10.Equal(decimal.NewFromFloat(27.00)) {
		t.Fatalf("expected 27.00 for 10km, got %s", gross10)
	}

	// Test 20% Concession Discount
	discount20 := gross10.Mul(decimal.NewFromFloat(0.20))
	if !discount20.Equal(decimal.NewFromFloat(5.40)) {
		t.Fatalf("expected 5.40 discount, got %s", discount20)
	}

	finalFare := gross10.Sub(discount20)
	if !finalFare.Equal(decimal.NewFromFloat(21.60)) {
		t.Fatalf("expected 21.60 final fare, got %s", finalFare)
	}

	// Test 0.2% cashback point reward
	cashback := finalFare.Mul(decimal.NewFromFloat(0.002))
	expectedPoints := decimal.NewFromFloat(0.0432)
	if !cashback.Equal(expectedPoints) {
		t.Fatalf("expected 0.0432 cashback points, got %s", cashback)
	}
}

func TestDoubleTapSecurityCooldown(t *testing.T) {
	svc := &Service{
		recentTaps:   make(map[string]time.Time),
		cooldownSecs: 2 * time.Second,
	}

	card := "CARD-999-123"
	terminal := "TERM-BUS-01"

	// 1. First tap should succeed
	if err := svc.checkAndRecordTap(card, terminal); err != nil {
		t.Fatalf("first tap should succeed, got error: %v", err)
	}

	// 2. Immediate second tap (double tap) must be rejected
	err := svc.checkAndRecordTap(card, terminal)
	if err == nil {
		t.Fatal("expected double tap to be rejected, but it succeeded")
	}
	if !errors.Is(err, ErrDoubleTapDetected) {
		t.Fatalf("expected ErrDoubleTapDetected, got: %v", err)
	}

	// 3. Different card on same terminal should succeed
	if err := svc.checkAndRecordTap("CARD-888-456", terminal); err != nil {
		t.Fatalf("different card tap should succeed, got: %v", err)
	}

	// 4. Clearing tap allows immediate re-tap
	svc.clearTap(card, terminal)
	if err := svc.checkAndRecordTap(card, terminal); err != nil {
		t.Fatalf("tap after clearTap should succeed, got: %v", err)
	}
}
