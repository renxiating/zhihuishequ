package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"smartcommunity/internal/iot"
)

func TestRandom(t *testing.T) {
	for _, c := range iot.Categories {
		for range 100 {
			if err := randomSample(c).Validate(); err != nil {
				t.Fatal(c.Kind, err)
			}
		}
	}
}

func TestControl(t *testing.T) {
	s := &simulator{next: time.Now().Add(period)}
	for _, origin := range []string{"http://example.com", "http://" + address} {
		req := httptest.NewRequest(http.MethodPost, "http://"+address+"/control", strings.NewReader(`{"action":"stop"}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Simulator", "local")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if origin == "http://"+address {
			if w.Code != 200 || !s.next.IsZero() {
				t.Fatal("stop did not cancel schedule")
			}
		} else if w.Code != 403 || s.next.IsZero() {
			t.Fatal("cross-origin request accepted")
		}
	}
}
