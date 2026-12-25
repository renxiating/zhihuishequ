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
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "fixture-vision-model" ||
			len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
			t.Error("vision request did not include system and user messages")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var userContent []struct {
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if err := json.Unmarshal(request.Messages[1].Content, &userContent); err != nil ||
			len(userContent) != 2 ||
			!strings.Contains(userContent[0].Text, "recognized 为 false") ||
			!strings.HasPrefix(userContent[1].ImageURL.URL, "data:image/png;base64,") {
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
		wantMsg  string
		balance  int
		records  int64
		calls    int32
	}{
		{"provider unavailable", providerResponse{401, ""}, 400, "垃圾识别服务暂时异常，请稍后重试", 7, 0, 1},
		{"model declined despite nonzero points", providerResponse{200, `{"recognized":false,"points":20,"reason":"塑料瓶应投入蓝色可回收物桶，请调整后重新拍照"}`}, 400, "塑料瓶应投入蓝色可回收物桶，请调整后重新拍照", 7, 0, 1},
		{"model declined without reason uses fallback", providerResponse{200, `{"recognized":false,"points":0,"reason":""}`}, 400, "无法确认图片中的垃圾分类，请上传清晰的垃圾照片", 7, 0, 1},
		{"grounding box output rejected", providerResponse{200, `[{"box_2d":[0,0,1000,1000],"label":"纯色背景"}]`}, 400, "垃圾识别服务暂时异常，请稍后重试", 7, 0, 2},
		{"missing confirmation", providerResponse{200, `{"points":20,"reason":"分类成功"}`}, 400, "垃圾识别服务暂时异常，请稍后重试", 7, 0, 2},
		{"missing points", providerResponse{200, `{"recognized":true,"reason":"分类正确"}`}, 400, "垃圾识别服务暂时异常，请稍后重试", 7, 0, 2},
		{"truncated output", providerResponse{200, `{"recognized":true,"points":20,"reason":"分类正确"`}, 400, "垃圾识别服务暂时异常，请稍后重试", 7, 0, 2},
		{"invalid points", providerResponse{200, `{"recognized":true,"points":0,"reason":"分类正确"}`}, 400, "垃圾识别服务暂时异常，请稍后重试", 7, 0, 2},
		{"confirmed recognition in array", providerResponse{200, `[{"recognized":true,"points":16,"reason":"袋中塑料瓶为可回收物，奖励 16 积分"}]`}, 200, "", 23, 1, 1},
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
			if tc.wantMsg != "" && result.Msg != tc.wantMsg {
				t.Fatalf("msg=%q, want %q", result.Msg, tc.wantMsg)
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
