package router

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"smartcommunity/internal/config"
	"smartcommunity/internal/model"
	"smartcommunity/pkg/utils"

	"github.com/gin-gonic/gin"
)

func TestGarbageRecognitionAwardsOnlyConfirmedPoints(t *testing.T) {
	db, cache := accountTestStores(t)
	if err := db.AutoMigrate(&model.SysUser{}, &model.GreenPointRecord{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Migrator().DropTable(&model.GreenPointRecord{}); err != nil {
			t.Error(err)
		}
	})
	const userID = 61
	if err := db.Create(&model.SysUser{ID: userID, Role: "user", Status: 1, GreenPoints: 7}).Error; err != nil {
		t.Fatal(err)
	}
	token, err := utils.GenerateToken(userID, "user")
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Set(context.Background(), "login:token:61", token, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}

	type providerResponse struct {
		status  int
		content string
	}
	var reply atomic.Pointer[providerResponse]
	var calls atomic.Int32
	vision := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-vision-key" {
			t.Error("unexpected vision request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Content []struct {
					Text     string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "fixture-vision-model" ||
			len(request.Messages) != 1 || len(request.Messages[0].Content) != 2 ||
			!strings.Contains(request.Messages[0].Content[0].Text, "recognized 为 false") ||
			!strings.HasPrefix(request.Messages[0].Content[1].ImageURL.URL, "data:image/png;base64,") {
			t.Error("vision request did not include the image and refusal format")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		result := reply.Load()
		w.WriteHeader(result.status)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{
			{"message": map[string]string{"content": result.content}},
		}})
	}))
	t.Cleanup(vision.Close)
	config.Conf.AI = config.AIConfig{
		APIKey: "fixture-vision-key", BaseURL: vision.URL, GarbageModel: "fixture-vision-model",
	}
	gin.SetMode(gin.TestMode)
	app := gin.New()
	InitRouter(app, nil)

	for _, tc := range []struct {
		name     string
		response providerResponse
		wantCode int
		balance  int
		records  int64
		calls    int32
	}{
		{"provider unavailable", providerResponse{401, ""}, 400, 7, 0, 1},
		{"model declined despite nonzero points", providerResponse{200, `{"recognized":false,"points":20,"reason":"无法识别"}`}, 400, 7, 0, 1},
		{"missing confirmation", providerResponse{200, `{"points":20,"reason":"分类成功"}`}, 400, 7, 0, 2},
		{"missing points", providerResponse{200, `{"recognized":true,"reason":"分类正确"}`}, 400, 7, 0, 2},
		{"truncated output", providerResponse{200, `{"recognized":true,"points":20,"reason":"分类正确"`}, 400, 7, 0, 2},
		{"invalid points", providerResponse{200, `{"recognized":true,"points":0,"reason":"分类正确"}`}, 400, 7, 0, 2},
		{"confirmed recognition", providerResponse{200, `{"recognized":true,"points":16,"reason":"塑料瓶分类正确"}`}, 200, 23, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply.Store(&tc.response)
			calls.Store(0)
			var buf bytes.Buffer
			form := multipart.NewWriter(&buf)
			file, err := form.CreateFormFile("file", "garbage-test.png")
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/green-points/upload-garbage", &buf)
			req.Header.Set("Content-Type", form.FormDataContentType())
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			var result accountResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code != tc.wantCode {
				t.Fatalf("unexpected result %d (%s): %v", result.Code, result.Msg, err)
			}
			var user model.SysUser
			if err := db.First(&user, userID).Error; err != nil || user.GreenPoints != tc.balance {
				t.Fatalf("balance=%d, want %d: %v", user.GreenPoints, tc.balance, err)
			}
			var records int64
			if err := db.Model(&model.GreenPointRecord{}).Where("user_id = ?", userID).Count(&records).Error; err != nil || records != tc.records {
				t.Fatalf("records=%d, want %d: %v", records, tc.records, err)
			}
			if got := calls.Load(); got != tc.calls {
				t.Fatalf("vision requests=%d, want %d", got, tc.calls)
			}
		})
	}
}
