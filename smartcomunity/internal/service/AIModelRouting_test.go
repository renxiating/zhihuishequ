package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"smartcommunity/internal/config"
)

func TestModelsAreRoutedByFeature(t *testing.T) {
	type request struct {
		Model          string            `json:"model"`
		Tools          []json.RawMessage `json:"tools"`
		ResponseFormat map[string]any    `json:"response_format"`
		EnableThinking *bool             `json:"enable_thinking"`
	}
	requests := make(chan request, 4)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture-shared-key" {
			t.Error("expected the same configured key for all features")
		}
		requests <- body
		content := "fixture"
		if body.ResponseFormat["type"] == "json_schema" {
			content = `{"recognized":true,"points":11,"reason":"分类正确"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{
			{"message": map[string]string{"role": "assistant", "content": content}},
		}})
	}))
	t.Cleanup(gateway.Close)
	oldConfig := config.Conf
	t.Cleanup(func() { config.Conf = oldConfig })
	thinking := false
	config.Conf = &config.Config{AI: config.AIConfig{
		APIKey: "fixture-shared-key", BaseURL: gateway.URL, Model: "assistant-model",
		ReportModel: "  report-model ", GarbageModel: "vision-model", EnableThinking: &thinking,
	}}
	svc := &AIService{}
	receive := func(model string, wantTools, wantJSON bool, thinkingConfigured bool) {
		t.Helper()
		select {
		case got := <-requests:
			if got.Model != model || (len(got.Tools) > 0) != wantTools || (got.ResponseFormat["type"] == "json_schema") != wantJSON {
				t.Fatalf("wrong routing to %s: %+v", model, got)
			}
			if thinkingConfigured {
				if got.EnableThinking == nil || *got.EnableThinking {
					t.Fatal("explicit false must be forwarded to the provider")
				}
			} else if got.EnableThinking != nil {
				t.Fatal("an omitted setting must preserve provider defaults")
			}
		default:
			t.Fatalf("expected a request for %s", model)
		}
	}
	if _, err := svc.runAgentWithTools(1, chatExecutionContext{}, []dashScopeMessage{{Role: "user", Content: "你好"}}); err != nil {
		t.Fatal(err)
	}
	receive("assistant-model", true, false, true)
	if _, err := svc.GenerateCommunityReport("测试报表"); err != nil {
		t.Fatal(err)
	}
	receive("report-model", false, false, false)
	if _, err := svc.RecognizeGarbage("data:image/png;base64,dGVzdA=="); err != nil {
		t.Fatal(err)
	}
	receive("vision-model", false, true, true)
	config.Conf.AI.ReportModel, config.Conf.AI.EnableThinking = "", nil
	if _, err := svc.GenerateCommunityReport("兼容旧配置"); err != nil {
		t.Fatal(err)
	}
	receive("assistant-model", false, false, false)
}
