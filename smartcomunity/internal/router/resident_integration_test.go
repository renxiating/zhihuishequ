package router

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"smartcommunity/internal/model"
	"smartcommunity/pkg/utils"

	"github.com/gin-gonic/gin"
)

func TestResidentAssignmentAndPropertyBilling(t *testing.T) {
	db, _ := accountTestStores(t)
	if err := db.AutoMigrate(&model.SysUser{}, &model.Parking{}, &model.PropertyFee{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Migrator().DropTable(&model.Parking{}, &model.PropertyFee{}); err != nil {
			t.Error(err)
		}
	})
	const (
		fixturePassword = "resident-fixture-password"
		verifiedMobile  = "13900000010"
		legacyMobile    = "13900000011"
		verifiedEmail   = "resident@example.test"
	)
	hash, err := utils.HashPassword(fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	users := []model.SysUser{
		{ID: 1, Account: residentTestString("property_admin"), Password: hash, Role: "property", Status: 1},
		{ID: 2, Account: residentTestString("primary_resident"), Password: hash, Role: "user", Status: 1, RealName: "测试住户", Mobile: legacyMobile, VerifiedMobile: residentTestString(verifiedMobile), VerifiedEmail: residentTestString(verifiedEmail)},
		{ID: 3, Account: residentTestString("frozen_resident"), Password: hash, Role: "user", Status: 0},
		{ID: 4, Account: residentTestString("system_admin"), Password: hash, Role: "admin", Status: 1},
	}
	// Leave historical mobile null for fixture accounts without a legacy number.
	for _, user := range users {
		insert := db
		if user.Mobile == "" {
			insert = insert.Omit("Mobile")
		}
		if err := insert.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.Parking{ID: 1, ParkingNo: "DEMO-01"}).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	app := gin.New()
	InitRouter(app, nil)

	request := func(method, path, token string, input any) accountResponse {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Error(err)
			return accountResponse{}
		}
		req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var result accountResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &result); rec.Code != http.StatusOK || err != nil {
			t.Errorf("%s %s: HTTP %d, %v", method, path, rec.Code, err)
		}
		return result
	}
	expect := func(method, path, token string, input any, want int) json.RawMessage {
		t.Helper()
		result := request(method, path, token, input)
		if result.Code != want {
			t.Fatalf("%s %s: got %d (%s), want %d", method, path, result.Code, result.Msg, want)
		}
		return result.Data
	}
	login := func(account string) string {
		t.Helper()
		var session accountSession
		data := expect(http.MethodPost, "/login", "", map[string]string{"account": account, "password": fixturePassword}, 200)
		if err := json.Unmarshal(data, &session); err != nil || session.Token == "" {
			t.Fatalf("could not log into fixture account: %v", err)
		}
		return session.Token
	}

	propertyToken, residentToken, adminToken := login("property_admin"), login("primary_resident"), login("system_admin")
	const lookup = "/admin/residents/lookup"
	for _, identifier := range []string{"  PRIMARY_RESIDENT ", verifiedMobile} {
		data := expect(http.MethodPost, lookup, propertyToken, map[string]string{"identifier": identifier}, 200)
		var resident struct {
			ID      int64  `json:"id"`
			Account string `json:"account"`
		}
		if err := json.Unmarshal(data, &resident); err != nil || resident.ID != 2 || resident.Account != "primary_resident" {
			t.Fatalf("wrong resident for valid identifier: %s", data)
		}
	}
	for _, identifier := range []string{legacyMobile, "frozen_resident", "2", verifiedEmail} {
		expect(http.MethodPost, lookup, propertyToken, map[string]string{"identifier": identifier}, 400)
	}
	expect(http.MethodPost, lookup, residentToken, map[string]string{"identifier": verifiedMobile}, 403)
	var usersResult struct {
		Total int `json:"total"`
	}
	data := expect(http.MethodGet, "/admin/user/list?keyword="+verifiedEmail, adminToken, nil, 200)
	if err := json.Unmarshal(data, &usersResult); err != nil || usersResult.Total != 1 {
		t.Fatalf("admin email search returned wrong result: %s", data)
	}

	const assign = "/parking/admin/assign"
	expect(http.MethodPost, assign, propertyToken, map[string]any{"id": 1, "user_id": 999}, 400)
	expect(http.MethodPost, assign, propertyToken, map[string]any{"id": 1, "user_id": 3}, 400)
	expect(http.MethodPost, assign, propertyToken, map[string]any{"id": 1, "user_id": 2, "car_plate": " TEST-A01 "}, 200)
	expect(http.MethodPost, assign, propertyToken, map[string]any{"id": 1}, 400)
	data = expect(http.MethodGet, "/parking/admin/list", propertyToken, nil, 200)
	var spaces struct {
		List []struct {
			model.Parking
			Resident struct {
				Account string `json:"account"`
			} `json:"resident"`
		} `json:"list"`
	}
	if err := json.Unmarshal(data, &spaces); err != nil || len(spaces.List) != 1 ||
		spaces.List[0].UserID != 2 || spaces.List[0].CarPlate != "TEST-A01" || spaces.List[0].Resident.Account != "primary_resident" {
		t.Fatalf("wrong resident or plate for assigned space: %s", data)
	}
	expect(http.MethodPost, assign, propertyToken, map[string]any{"id": 1, "user_id": 0}, 200)
	var space model.Parking
	if err := db.First(&space, 1).Error; err != nil || space.UserID != 0 || space.Status != 0 || space.CarPlate != "" {
		t.Fatal("explicit unbind did not release the space")
	}

	const bill = "/property/admin/create"
	expect(http.MethodPost, bill, propertyToken, map[string]any{"user_id": 3, "month": "2026-12", "amount": 100}, 400)
	expect(http.MethodPost, bill, propertyToken, map[string]any{"user_id": 2, "month": "2026-13", "amount": 100}, 400)
	expect(http.MethodPost, bill, propertyToken, map[string]any{"user_id": 2, "month": "2026-12", "amount": 12.341}, 400)
	input := map[string]any{"user_id": 2, "month": "2026-12", "amount": 12.34, "status": 1, "used_balance": 12.34}
	var sends sync.WaitGroup
	codes := make(chan int, 2)
	for range 2 {
		sends.Add(1)
		go func() {
			defer sends.Done()
			codes <- request(http.MethodPost, bill, propertyToken, input).Code
		}()
	}
	sends.Wait()
	if a, b := <-codes, <-codes; (a != 200 || b != 400) && (a != 400 || b != 200) {
		t.Fatalf("concurrent requests created duplicate or missing bill: %d, %d", a, b)
	}
	data = expect(http.MethodGet, "/property/admin/list", propertyToken, nil, 200)
	var bills struct {
		List []struct {
			model.PropertyFee
			Resident struct {
				Account string `json:"account"`
			} `json:"resident"`
		} `json:"list"`
	}
	if err := json.Unmarshal(data, &bills); err != nil || len(bills.List) != 1 ||
		bills.List[0].UserID != 2 || bills.List[0].Amount != 12.34 || bills.List[0].UsedBalance != 0 ||
		bills.List[0].Status != 0 || bills.List[0].Resident.Account != "primary_resident" {
		t.Fatalf("bill lost resident identity or accepted client payment state: %s", data)
	}
}

func residentTestString(value string) *string { return &value }
