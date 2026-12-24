package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"strings"
	"time"

	"smartcommunity/internal/global"
	"smartcommunity/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

//go:embed payment_email.html
var paymentEmailHTML string

var paymentEmailTemplate = template.Must(template.New("payment-email").Parse(paymentEmailHTML))
var paymentDisplayZone = time.FixedZone("UTC+08:00", 8*60*60)

type paymentEmailItem struct {
	Name      string
	Quantity  int
	UnitPrice string
	Subtotal  string
}

type paymentEmailDetails struct {
	Title       string
	Description string
	Reference   string
	PaidAt      string
	Total       string
	Balance     string
	Points      int
	Deduction   string
	Items       []paymentEmailItem
}

func paymentAmounts(payment *MixedPaymentResult, paidAt time.Time) paymentEmailDetails {
	return paymentEmailDetails{
		PaidAt:    paidAt.In(paymentDisplayZone).Format("2006-01-02 15:04") + "（北京时间）",
		Total:     fmt.Sprintf("%.2f", payment.TotalAmount),
		Balance:   fmt.Sprintf("%.2f", payment.UsedBalance),
		Points:    payment.UsedPoints,
		Deduction: fmt.Sprintf("%.2f", centsToAmount(payment.UsedPoints*CentsPerGreenPoint)),
	}
}

func queueOrderEmail(tx *gorm.DB, user *model.SysUser, order model.Order, payment *MixedPaymentResult, paidAt time.Time) error {
	if user.VerifiedEmail == nil || *user.VerifiedEmail == "" {
		return nil
	}
	var items []model.OrderItem
	if err := tx.Where("order_id = ?", order.ID).Order("id").
		Preload("Product", func(db *gorm.DB) *gorm.DB { return db.Select("id", "name") }).
		Find(&items).Error; err != nil {
		return err
	}
	details := paymentAmounts(payment, paidAt)
	details.Title = "商城订单支付成功"
	details.Description = "商品明细"
	details.Reference = "订单号 " + order.OrderNo
	for _, item := range items {
		name := item.ProductName
		if name == "" {
			name = item.Product.Name
		}
		if name == "" {
			name = fmt.Sprintf("商品 #%d", item.ProductID)
		}
		details.Items = append(details.Items, paymentEmailItem{
			Name: name, Quantity: item.Quantity, UnitPrice: fmt.Sprintf("%.2f", item.Price),
			Subtotal: fmt.Sprintf("%.2f", centsToAmount(amountToCents(item.Price)*item.Quantity)),
		})
	}
	return queuePaymentEmail(tx, user, payment, details, paidAt)
}

func queuePropertyFeeEmail(tx *gorm.DB, user *model.SysUser, fee model.PropertyFee, payment *MixedPaymentResult, paidAt time.Time) error {
	if user.VerifiedEmail == nil || *user.VerifiedEmail == "" {
		return nil
	}
	details := paymentAmounts(payment, paidAt)
	details.Title = "物业费缴费成功"
	details.Description = "物业费账单"
	details.Reference = fee.Month + " 月度账单"
	return queuePaymentEmail(tx, user, payment, details, paidAt)
}

func queuePaymentEmail(tx *gorm.DB, user *model.SysUser, payment *MixedPaymentResult, details paymentEmailDetails, now time.Time) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.PaymentEmail{
		PayType: payment.PayType, BusinessID: payment.BusinessID, UserID: user.ID,
		Recipient: *user.VerifiedEmail, Payload: payload, NextAttempt: now,
	}).Error
}

func paymentReceipt(details paymentEmailDetails, messageID string) emailContent {
	var plain strings.Builder
	fmt.Fprintf(&plain, "智享生活 · %s\r\n%s\r\n支付时间：%s\r\n缴清金额：¥%s\r\n余额支付：¥%s\r\n",
		details.Title, details.Reference, details.PaidAt, details.Total, details.Balance)
	if details.Points > 0 {
		fmt.Fprintf(&plain, "积分抵扣：%d 积分（¥%s）\r\n", details.Points, details.Deduction)
	}
	for _, item := range details.Items {
		fmt.Fprintf(&plain, "%s × %d，单价 ¥%s，小计 ¥%s\r\n", item.Name, item.Quantity, item.UnitPrice, item.Subtotal)
	}
	return emailContent{
		subject: "智享生活 · " + details.Title, messageID: messageID, plain: plain.String(),
		html: func(w io.Writer) error { return paymentEmailTemplate.Execute(w, details) },
	}
}

func StartPaymentEmails(ctx context.Context) {
	sender, err := configuredSMTPSender()
	if err != nil {
		return
	}
	_, domain, _ := strings.Cut(sender.from, "@")
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			for i := 0; i < 16 && ctx.Err() == nil; i++ {
				processed, err := processPaymentEmail(ctx, global.DB, domain, sender.deliver)
				if err != nil {
					if ctx.Err() == nil {
						log.Print("could not process payment email queue")
					}
					break
				}
				if !processed {
					break
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func processPaymentEmail(ctx context.Context, db *gorm.DB, domain string, send func(context.Context, string, emailContent) error) (bool, error) {
	var job model.PaymentEmail
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("next_attempt <= ?", time.Now()).Order("next_attempt, id").Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}

		var stillBound int64
		if err := tx.Model(&model.SysUser{}).
			Where("id = ? AND verified_email = ?", job.UserID, job.Recipient).Count(&stillBound).Error; err != nil {
			return err
		}
		if stillBound == 0 {
			return tx.Delete(&job).Error
		}
		var details paymentEmailDetails
		if err := json.Unmarshal(job.Payload, &details); err != nil {
			log.Printf("invalid payment email payload, job=%d", job.ID)
			return tx.Delete(&job).Error
		}
		messageID := fmt.Sprintf("xiatiao-payment-%d-%d@%s", job.PayType, job.BusinessID, domain)
		if err := send(ctx, job.Recipient, paymentReceipt(details, messageID)); err != nil {
			job.Attempts++
			if job.Attempts >= 5 {
				log.Printf("payment email delivery attempts exhausted, job=%d", job.ID)
				return tx.Delete(&job).Error
			}
			return tx.Model(&job).Updates(map[string]any{
				"attempts": job.Attempts, "next_attempt": time.Now().Add(time.Minute << (job.Attempts - 1)),
			}).Error
		}
		return tx.Delete(&job).Error
	})
	return job.ID != 0, err
}
