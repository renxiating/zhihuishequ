package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"smartcommunity/internal/model"
	"smartcommunity/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func TestMultiDeviceSessionsLimitAndLogout(t *testing.T) {
	db, cache := accountTestStores(t)
	ctx := context.Background()

	if err := db.AutoMigrate(&model.SysUser{}); err != nil {
		t.Fatal(err)
	}
	const (
		account     = "multi_device_user"
		password    = "multi-device-pass-1"
		newPassword = "multi-device-pass-2"
	)
	hash, err := utils.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	accountCopy := account
	user := model.SysUser{
		Account:  &accountCopy,
		Username: account,
		RealName: "多端用户",
		Password: hash,
		Role:     "user",
		Status:   1,
	}
	if err := db.Omit("Mobile", "Email").Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	app := gin.New()
	InitRouter(app, nil)

	call := func(method, path, token string, input map[string]string, wantCode int) accountResponse {
		t.Helper()
		var body []byte
		if input != nil {
			var err error
			body, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var res accountResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s %s: HTTP %d, %v", method, path, rec.Code, err)
		}
		if rec.Code != http.StatusOK || res.Code != wantCode {
			t.Fatalf("%s %s: got HTTP %d code %d (%s), want code %d", method, path, rec.Code, res.Code, res.Msg, wantCode)
		}
		return res
	}
	login := func(pass string) string {
		t.Helper()
		res := call(http.MethodPost, "/login", "", map[string]string{"account": account, "password": pass}, 200)
		var session accountSession
		if err := json.Unmarshal(res.Data, &session); err != nil || session.Token == "" {
			t.Fatalf("invalid login response: %v", err)
		}
		return session.Token
	}

	// 1. Three concurrent logins (Web, MiniProgram, App) all stay valid simultaneously.
	t1 := login(password)
	t2 := login(password)
	t3 := login(password)
	if t1 == t2 || t2 == t3 || t1 == t3 {
		t.Fatal("expected distinct tokens for each login")
	}
	for i, tok := range []string{t1, t2, t3} {
		call(http.MethodGet, "/user/info", tok, nil, 200)
		if tok == "" {
			t.Fatalf("token %d unexpectedly empty", i+1)
		}
	}

	// 2. A fourth login evicts only the oldest token (t1), keeping t2, t3, t4 active.
	t4 := login(password)
	call(http.MethodGet, "/user/info", t1, nil, 401)
	call(http.MethodGet, "/user/info", t2, nil, 200)
	call(http.MethodGet, "/user/info", t3, nil, 200)
	call(http.MethodGet, "/user/info", t4, nil, 200)

	// 3. Logging out one device revokes only its token without kicking other devices.
	call(http.MethodPost, "/logout", t2, nil, 200)
	call(http.MethodGet, "/user/info", t2, nil, 401)
	call(http.MethodGet, "/user/info", t3, nil, 200)
	call(http.MethodGet, "/user/info", t4, nil, 200)

	// 4. A new login fills the freed slot without evicting t3 or t4.
	t5 := login(password)
	call(http.MethodGet, "/user/info", t3, nil, 200)
	call(http.MethodGet, "/user/info", t4, nil, 200)
	call(http.MethodGet, "/user/info", t5, nil, 200)

	// 5. Changing password revokes all active tokens across every device.
	call(http.MethodPost, "/user/change_password", t5, map[string]string{
		"old_password": password,
		"new_password": newPassword,
	}, 200)
	call(http.MethodGet, "/user/info", t3, nil, 401)
	call(http.MethodGet, "/user/info", t4, nil, 401)
	call(http.MethodGet, "/user/info", t5, nil, 401)

	// 6. Legacy single-token key migrates cleanly on login and still obeys the 3-token cap.
	legacyToken, err := utils.GenerateToken(user.ID, user.Role)
	if err != nil {
		t.Fatal(err)
	}
	legacyKey := fmt.Sprintf("login:token:%d", user.ID)
	if err := cache.Set(ctx, legacyKey, legacyToken, time.Hour).Err(); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, "/user/info", legacyToken, nil, 200)

	n1 := login(newPassword)
	if exists, err := cache.Exists(ctx, legacyKey).Result(); err != nil || exists != 0 {
		t.Fatalf("legacy key was not migrated and removed: exists=%d err=%v", exists, err)
	}
	call(http.MethodGet, "/user/info", legacyToken, nil, 200)
	call(http.MethodGet, "/user/info", n1, nil, 200)

	n2 := login(newPassword)
	call(http.MethodGet, "/user/info", legacyToken, nil, 200)
	call(http.MethodGet, "/user/info", n1, nil, 200)
	call(http.MethodGet, "/user/info", n2, nil, 200)

	// Fourth total session evicts the migrated legacy token.
	n3 := login(newPassword)
	call(http.MethodGet, "/user/info", legacyToken, nil, 401)
	call(http.MethodGet, "/user/info", n1, nil, 200)
	call(http.MethodGet, "/user/info", n2, nil, 200)
	call(http.MethodGet, "/user/info", n3, nil, 200)

	// 7. An expired entry in the ZSET is rejected and does not consume a session slot.
	expiredToken, err := utils.GenerateToken(user.ID, user.Role)
	if err != nil {
		t.Fatal(err)
	}
	sessionsKey := fmt.Sprintf("login:tokens:%d", user.ID)
	if err := cache.ZAdd(ctx, sessionsKey, redis.Z{
		Score:  float64(time.Now().Add(-time.Second).UnixMilli()),
		Member: expiredToken,
	}).Err(); err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, "/user/info", expiredToken, nil, 401)
	call(http.MethodGet, "/user/info", n1, nil, 200)
	call(http.MethodGet, "/user/info", n2, nil, 200)
	call(http.MethodGet, "/user/info", n3, nil, 200)
}
