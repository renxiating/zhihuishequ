package service

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPaymentReceiptContents(t *testing.T) {
	payment := &MixedPaymentResult{TotalAmount: 120, UsedBalance: 118, UsedPoints: 20}
	details := paymentAmounts(payment, time.Date(2026, 12, 20, 10, 7, 0, 0, time.UTC))
	details.Title = "商城订单支付成功"
	details.Description = "商品明细"
	details.Reference = "订单号 TEST-123"
	details.Items = []paymentEmailItem{{Name: "<鲜花>", Quantity: 2, UnitPrice: "60.00", Subtotal: "120.00"}}
	content := paymentReceipt(details, "payment-test@example.test")

	var html bytes.Buffer
	if err := content.html(&html); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"商城订单支付成功", "TEST-123", "&lt;鲜花&gt;", "¥120.00", "¥118.00", "2026-12-20 18:07", "20 积分"} {
		if !strings.Contains(html.String(), want) {
			t.Fatalf("HTML does not contain %s", want)
		}
	}
	if !strings.Contains(content.plain, "<鲜花> × 2，单价 ¥60.00，小计 ¥120.00") ||
		content.messageID != "payment-test@example.test" {
		t.Fatal("missing text receipt details or retry message ID")
	}

	fee := paymentAmounts(&MixedPaymentResult{TotalAmount: 53.2, UsedBalance: 53.2}, time.Now())
	fee.Title, fee.Description, fee.Reference = "物业费缴费成功", "物业费账单", "2026-12 月度账单"
	html.Reset()
	if err := paymentReceipt(fee, "").html(&html); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html.String(), "2026-12 月度账单") ||
		!strings.Contains(html.String(), "¥53.20") || strings.Contains(html.String(), "商品明细") {
		t.Fatal("property fee uses the wrong content")
	}
}
