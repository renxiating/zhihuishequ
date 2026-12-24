package router

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"smartcommunity/internal/config"
	"smartcommunity/internal/global"
	"smartcommunity/internal/model"
	"smartcommunity/internal/service"
	"smartcommunity/pkg/utils"

	"github.com/gin-gonic/gin"
	mysqlcfg "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type legacyAccountFixture struct {
	ID       int64  `gorm:"primaryKey"`
	Username string `gorm:"type:varchar(64)"`
	RealName string `gorm:"type:varchar(64)"`
	Password string `gorm:"type:varchar(255)"`
	Mobile   string `gorm:"type:varchar(20);uniqueIndex:idx_sys_user_mobile"`
	Email    string `gorm:"type:varchar(128)"`
	Role     string `gorm:"type:varchar(32)"`
	Status   int
	Balance  float64 `gorm:"type:decimal(10,2);not null;default:0.00"`
}

func (legacyAccountFixture) TableName() string { return "sys_user" }

type accountResponse struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type accountSession struct {
	Token   string        `json:"token"`
	User    model.SysUser `json:"user_info"`
	Created bool          `json:"created"`
}

type verificationMessage struct {
	Target  string `json:"targets"`
	Code    string `json:"code"`
	Purpose string `json:"purpose"`
}

func TestAccountRegistrationAndContactVerification(t *testing.T) {
	db, cache := accountTestStores(t)
	ctx := context.Background()
	const (
		legacyMobile = "13800000002"
		freshMobile  = "13900000002"
		email        = "owner@example.test"
		password     = "local-fixture-password"
	)

	if err := db.AutoMigrate(&legacyAccountFixture{}); err != nil {
		t.Fatal(err)
	}
	hash, err := utils.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&legacyAccountFixture{
		ID: 4, Username: "旧用户", RealName: "旧管理员", Mobile: legacyMobile,
		Email: email, Password: hash, Role: "admin", Status: 1, Balance: 239.5,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.SysUser{}); err != nil {
		t.Fatal(err)
	}
	messages := make(chan verificationMessage, 12)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message verificationMessage
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-token" ||
			json.NewDecoder(r.Body).Decode(&message) != nil || len(message.Code) != 6 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		messages <- message
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(gateway.Close)
	t.Setenv("COMMUNITY_SMS_URL", gateway.URL)
	t.Setenv("COMMUNITY_SMS_TOKEN", "fixture-token")
	t.Setenv("COMMUNITY_EMAIL_URL", gateway.URL)
	t.Setenv("COMMUNITY_EMAIL_TOKEN", "fixture-token")

	gin.SetMode(gin.TestMode)
	app := gin.New()
	InitRouter(app, nil)
	call := func(method, path, token string, input map[string]string, wantCode int) accountResponse {
		t.Helper()
		payload, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		var res accountResponse
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s %s: HTTP %d, %v", method, path, w.Code, err)
		}
		if w.Code != http.StatusOK || res.Code != wantCode {
			t.Fatalf("%s %s: got HTTP %d and code %d (%s), want code %d", method, path, w.Code, res.Code, res.Msg, wantCode)
		}
		return res
	}
	decodeSession := func(response accountResponse) accountSession {
		t.Helper()
		var session accountSession
		if err := json.Unmarshal(response.Data, &session); err != nil || session.Token == "" {
			t.Fatalf("invalid login response: %v", err)
		}
		return session
	}
	login := func(account, password string) accountSession {
		t.Helper()
		return decodeSession(call(http.MethodPost, "/login", "", map[string]string{"account": account, "password": password}, 200))
	}
	send := func(path, token, channel, target, purpose string) string {
		t.Helper()
		input := map[string]string{"kind": channel, "target": target}
		if path == "/send_code" {
			input = map[string]string{"mobile": target, "purpose": purpose}
		}
		call(http.MethodPost, path, token, input, 200)
		select {
		case message := <-messages:
			if message.Target != strings.ToLower(target) || message.Purpose != purpose {
				t.Fatal("gateway did not receive the expected target and purpose")
			}
			return message.Code
		default:
			t.Fatal("expected one gateway delivery")
			return ""
		}
	}
	clearCooldown := func() {
		t.Helper()
		// Advance past the minute limit without clearing OTPs or daily limits.
		keys, err := cache.Keys(ctx, "community:otp:rate:*:minute").Result()
		if err != nil {
			t.Fatal(err)
		}
		if len(keys) > 0 {
			if err := cache.Del(ctx, keys...).Err(); err != nil {
				t.Fatal(err)
			}
		}
	}

	for range 2 {
		if err := service.BackfillLegacyAccounts(db); err != nil {
			t.Fatal(err)
		}
	}
	admin := decodeSession(call(http.MethodPost, "/login", "", map[string]string{"mobile": legacyMobile, "password": password}, 200))
	if admin.User.ID != 4 || admin.User.Role != "admin" || admin.User.Balance != 239.5 || !admin.User.HasPassword ||
		admin.User.Account == nil || *admin.User.Account != "legacy_4" || admin.User.VerifiedMobile != nil || admin.User.VerifiedEmail != nil {
		t.Fatal("legacy admin identity, balance, or verification state changed")
	}
	var legacy model.SysUser
	if err := db.First(&legacy, 4).Error; err != nil || legacy.Password != hash || legacy.Mobile != legacyMobile || legacy.Email != email {
		t.Fatalf("legacy data changed: %v", err)
	}
	admin = login("legacy_4", password)
	call(http.MethodGet, "/admin/user/list", admin.Token, nil, 200)

	signup := map[string]string{
		"account": "  First_User ", "real_name": "注册用户", "password": password,
		"mobile": legacyMobile, "email": email, "role": "admin",
	}
	call(http.MethodPost, "/register", "", signup, 200)
	signup["account"] = "FIRST_USER"
	call(http.MethodPost, "/register", "", signup, 400)
	signup["account"] = "legacy_99"
	call(http.MethodPost, "/register", "", signup, 400)
	signup["account"] = "another_user"
	call(http.MethodPost, "/register", "", signup, 200)
	user := login("first_user", password)
	second := login("another_user", password)
	if user.User.Role != "user" || user.User.Balance != 0 || user.User.Mobile != "" || user.User.Email != "" ||
		user.User.VerifiedMobile != nil || user.User.VerifiedEmail != nil {
		t.Fatal("registration accepted client-supplied role or contact details")
	}
	if err := service.BackfillLegacyAccounts(db); err != nil {
		t.Fatal(err)
	}
	if again := login("first_user", password); again.User.ID != user.User.ID {
		t.Fatal("account backfill changed a registered account")
	} else {
		user = again
	}

	const bindPath = "/user/contact/bind"
	const sendBindPath = "/user/contact/send-code"
	call(http.MethodPost, bindPath, "", map[string]string{"kind": "email", "target": email, "code": "123456"}, 401)
	call(http.MethodPost, "/user/update", user.Token, map[string]string{
		"mobile": legacyMobile, "email": email, "verified_mobile": legacyMobile, "verified_email": email,
	}, 200)
	var profile model.SysUser
	if err := db.First(&profile, user.User.ID).Error; err != nil || profile.VerifiedEmail != nil || profile.VerifiedMobile != nil {
		t.Fatalf("profile update bypassed verification: %v", err)
	}

	code := send("/send_code", "", "mobile", legacyMobile, "login")
	call(http.MethodPost, "/send_code", "", map[string]string{"mobile": legacyMobile}, 400)
	call(http.MethodPost, bindPath, user.Token, map[string]string{"kind": "mobile", "target": legacyMobile, "code": code}, 400)
	call(http.MethodPost, "/forget_password", "", map[string]string{"mobile": legacyMobile, "code": code, "new_password": password}, 400)
	loginCode := map[string]string{"mobile": legacyMobile, "code": code}
	smsUser := decodeSession(call(http.MethodPost, "/login_code", "", loginCode, 200))
	if !smsUser.Created || smsUser.User.ID == admin.User.ID || smsUser.User.Role != "user" || smsUser.User.HasPassword ||
		smsUser.User.VerifiedMobile == nil || *smsUser.User.VerifiedMobile != legacyMobile || smsUser.User.Account == nil ||
		!strings.HasPrefix(*smsUser.User.Account, "mobile_") {
		t.Fatal("SMS OTP did not create a separate unprivileged account for the unverified legacy number")
	}
	call(http.MethodPost, "/login_code", "", loginCode, 400)
	call(http.MethodPost, "/user/change_password", smsUser.Token, map[string]string{"new_password": password}, 200)
	call(http.MethodGet, "/user/info", smsUser.Token, nil, 401)
	if loggedIn := login(*smsUser.User.Account, password); loggedIn.User.ID != smsUser.User.ID {
		t.Fatal("SMS account could not log in with its new password")
	}

	clearCooldown()
	code = send(sendBindPath, user.Token, "mobile", legacyMobile, "bind")
	call(http.MethodPost, bindPath, user.Token, map[string]string{"kind": "mobile", "target": legacyMobile, "code": code}, 400)
	code = send(sendBindPath, user.Token, "mobile", freshMobile, "bind")
	binding := map[string]string{"kind": "mobile", "target": freshMobile, "code": code}
	call(http.MethodPost, bindPath, second.Token, binding, 400)
	call(http.MethodPost, bindPath, user.Token, binding, 200)
	clearCooldown()
	code = send("/send_code", "", "mobile", freshMobile, "login")
	bound := decodeSession(call(http.MethodPost, "/login_code", "", map[string]string{"mobile": freshMobile, "code": code}, 200))
	if bound.Created || bound.User.ID != user.User.ID {
		t.Fatal("bound phone did not log in to the existing account")
	}
	user = bound

	code = send(sendBindPath, user.Token, "email", "OWNER@EXAMPLE.TEST", "bind")
	call(http.MethodPost, bindPath, user.Token, map[string]string{"kind": "email", "target": email, "code": code}, 200)
	var refreshed model.SysUser
	info := call(http.MethodGet, "/user/info", user.Token, nil, 200)
	if err := json.Unmarshal(info.Data, &refreshed); err != nil ||
		refreshed.VerifiedEmail == nil || *refreshed.VerifiedEmail != email {
		t.Fatalf("verified email missing from profile: %v", err)
	}
	clearCooldown()
	code = send(sendBindPath, second.Token, "email", email, "bind")
	call(http.MethodPost, bindPath, second.Token, map[string]string{"kind": "email", "target": email, "code": code}, 400)

	code = send("/send_code", "", "mobile", freshMobile, "reset")
	call(http.MethodPost, "/login_code", "", map[string]string{"mobile": freshMobile, "code": code}, 400)
	newPassword := "replaced-fixture-password"
	call(http.MethodPost, "/forget_password", "", map[string]string{"mobile": freshMobile, "code": code, "new_password": newPassword}, 200)
	call(http.MethodGet, "/user/info", user.Token, nil, 401)
	call(http.MethodPost, "/login", "", map[string]string{"account": "first_user", "password": password}, 400)
	login("first_user", newPassword)
	admin = login(legacyMobile, password)
	call(http.MethodGet, "/admin/user/list", admin.Token, nil, 200)
}

func accountTestStores(t *testing.T) (*gorm.DB, *redis.Client) {
	t.Helper()
	dsn, redisAddr := os.Getenv("COMMUNITY_TEST_MYSQL_DSN"), os.Getenv("COMMUNITY_TEST_REDIS_ADDR")
	if dsn == "" && redisAddr == "" {
		t.Skip("set COMMUNITY_TEST_MYSQL_DSN and COMMUNITY_TEST_REDIS_ADDR for integration")
	}
	cfg, err := mysqlcfg.ParseDSN(dsn)
	if err != nil || cfg.DBName != "community_auth_test" || redisAddr == "" {
		t.Fatal("account integration requires a disposable community_auth_test MySQL schema and a test Redis instance")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connect to MySQL fixture: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if db.Migrator().HasTable(&model.SysUser{}) {
		t.Fatal("account integration requires an empty test schema")
	}
	t.Cleanup(func() {
		if err := db.Migrator().DropTable(&model.SysUser{}); err != nil {
			t.Error(err)
		}
	})

	ctx := context.Background()
	cache := redis.NewClient(&redis.Options{Addr: redisAddr, DB: 15})
	t.Cleanup(func() { _ = cache.Close() })
	if count, err := cache.DBSize(ctx).Result(); err != nil || count != 0 {
		t.Fatalf("account integration requires an empty test Redis DB 15: %v", err)
	}
	t.Cleanup(func() {
		if err := cache.FlushDB(ctx).Err(); err != nil {
			t.Error(err)
		}
	})
	oldDB, oldCache, oldConfig := global.DB, global.RDB, config.Conf
	global.DB, global.RDB = db, cache
	config.Conf = &config.Config{JWTSecret: "integration-fixture-signing-key-only"}
	t.Cleanup(func() {
		global.DB, global.RDB, config.Conf = oldDB, oldCache, oldConfig
	})
	return db, cache
}
