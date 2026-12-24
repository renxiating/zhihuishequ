package router

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"smartcommunity/internal/model"
	"smartcommunity/pkg/utils"

	"github.com/gin-gonic/gin"
)

func TestPaymentEmailsUseVerifiedContact(t *testing.T) {
	db, _ := accountTestStores(t)
	tables := []any{&model.Product{}, &model.Store{}, &model.Order{}, &model.OrderItem{},
		&model.PropertyFee{}, &model.GreenPointRecord{}, &model.SysTransaction{}, &model.PaymentEmail{}}
	t.Cleanup(func() {
		if err := db.Migrator().DropTable(tables...); err != nil {
			t.Error(err)
		}
	})
	if err := db.AutoMigrate(append([]any{&model.SysUser{}}, tables...)...); err != nil {
		t.Fatal(err)
	}

	const password = "receipt-fixture-password"
	hash, err := utils.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	email := "verified@example.test"
	users := []model.SysUser{
		{ID: 21, Account: residentTestString("paid_resident"), Password: hash, VerifiedEmail: &email, Balance: 300, GreenPoints: 20, Role: "user", Status: 1},
		{ID: 22, Account: residentTestString("legacy_resident"), Password: hash, Email: "unverified@example.test", Balance: 300, Role: "user", Status: 1},
	}
	if err := db.Omit("Mobile").Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	store := model.Store{}
	if err := db.Create(&store).Error; err != nil {
		t.Fatal(err)
	}
	product := model.Product{Name: "上新后改名"}
	if err := db.Create(&product).Error; err != nil {
		t.Fatal(err)
	}
	order := model.Order{OrderNo: "ORD-RECEIPT", UserID: 21, StoreID: store.ID, TotalAmount: 24, Items: []model.OrderItem{
		{ProductID: product.ID, ProductName: "购买当时的商品名", Price: 12, Quantity: 2},
	}}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	fees := []model.PropertyFee{
		{UserID: 21, Month: "2026-12", Amount: 153.25},
		{UserID: 22, Month: "2026-12", Amount: 30},
		{UserID: 21, Month: "2027-01", Amount: 500},
	}
	if err := db.Create(&fees).Error; err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	app := gin.New()
	InitRouter(app, nil)
	post := func(path, token string, input any, want int) accountResponse {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var result accountResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &result); rec.Code != http.StatusOK || err != nil || result.Code != want {
			t.Fatalf("%s: HTTP %d, app %d %s, %v", path, rec.Code, result.Code, result.Msg, err)
		}
		return result
	}
	login := func(user string) string {
		t.Helper()
		result := post("/login", "", map[string]string{"account": user, "password": password}, 200)
		var session accountSession
		if err := json.Unmarshal(result.Data, &session); err != nil || session.Token == "" {
			t.Fatalf("could not log into fixture account: %v", err)
		}
		return session.Token
	}
	pay := func(token string, businessType int, businessID int64, want int) {
		t.Helper()
		post("/finance/pay", token, map[string]any{
			"business_type": businessType, "business_id": businessID, "pay_type": "password", "password": password,
		}, want)
	}

	boundToken := login("paid_resident")
	pay(boundToken, 1, order.ID, 200)
	pay(boundToken, 1, order.ID, 400)
	pay(boundToken, 2, fees[0].ID, 200)
	pay(boundToken, 2, fees[2].ID, 400)
	pay(login("legacy_resident"), 2, fees[1].ID, 200)

	var jobs []model.PaymentEmail
	if err := db.Order("pay_type").Find(&jobs).Error; err != nil || len(jobs) != 2 {
		t.Fatalf("expected one receipt per successful verified payment: jobs=%d, error=%v", len(jobs), err)
	}
	for _, job := range jobs {
		if job.UserID != users[0].ID || job.Recipient != email {
			t.Fatal("payment queued to an unexpected recipient")
		}
	}
	orderDetails := string(jobs[0].Payload)
	for _, want := range []string{"ORD-RECEIPT", "购买当时的商品名", `"Total"`, "24.00", "22.00", "2.00"} {
		if !strings.Contains(orderDetails, want) {
			t.Fatalf("order receipt missing %q", want)
		}
	}
	if strings.Contains(orderDetails, product.Name) || jobs[0].BusinessID != order.ID {
		t.Fatal("order receipt used the current catalog name or the wrong order")
	}
	feeDetails := string(jobs[1].Payload)
	if jobs[1].BusinessID != fees[0].ID || !strings.Contains(feeDetails, "2026-12") || !strings.Contains(feeDetails, "153.25") {
		t.Fatal("property receipt missing the month and amount")
	}
}
