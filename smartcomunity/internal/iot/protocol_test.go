package iot

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestProtocol(t *testing.T) {
	for _, c := range Categories {
		v := Values{}
		for _, m := range c.Metrics {
			v[m.Key] = m.Example
		}
		msg := Message{MessageID: "msg_1", Sample: Sample{Device: c.Device, Kind: c.Kind, Values: v}, MeasuredAt: time.Now()}
		b, err := json.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse("site", "site/"+c.Device+"/data", b)
		if err != nil || got.Alarm() != "" || got.Kind != c.Kind {
			t.Fatalf("%s: %v", c.Kind, err)
		}
		if _, err = Parse("site", "site/OTHER/data", b); err == nil {
			t.Error("cross-device publish accepted")
		}
	}
}

func TestRejectInvalid(t *testing.T) {
	const valid = `{"message_id":"abc","device":"E1","kind":"environment","values":{"temperature":21,"humidity":65},"measured_at":"2025-01-02T03:04:05Z"}`
	for _, b := range []string{
		valid + "{}", strings.Repeat(" ", 4097) + valid,
		strings.Replace(valid, ":21", ":null", 1), strings.Replace(valid, ":65", ":101", 1),
		strings.Replace(valid, "humidity", "unknown", 1), strings.Replace(valid, "abc", "", 1),
		strings.Replace(valid, "2025-", "2999-", 1), strings.Replace(valid, "environment", "invalid", 1),
	} {
		if _, err := Parse("c", "c/E1/data", []byte(b)); err == nil {
			t.Error("accepted invalid message")
		}
	}
	for _, s := range []Sample{
		{"A", "parking", Values{"occupied": 1, "capacity": 2, "entries": 1, "exits": 2}},
		{"A", "access", Values{"passed": 2, "denied": 1}},
		{"A/+", "meter", Values{"electricity": 1, "water": 1}},
	} {
		if s.Validate() == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestAlarmBoundaries(t *testing.T) {
	for _, s := range []Sample{
		{"A", "environment", Values{"temperature": 35, "humidity": 50}},
		{"A", "environment", Values{"temperature": 20, "humidity": 85}},
		{"A", "meter", Values{"electricity": 10, "water": 1}},
		{"A", "meter", Values{"electricity": 1, "water": 3}},
	} {
		if s.Validate() != nil || s.Alarm() == "" {
			t.Errorf("missing alarm for %+v", s)
		}
	}
}

func TestIndependentRules(t *testing.T) {
	s := Sample{"ENV-02", "environment", Values{"temperature": 42, "humidity": 85}}
	if len(s.Alarms()) != 2 || s.Alarm() != "温度异常、湿度异常" {
		t.Fatalf("lost concurrent rule: %v", s.Alarms())
	}
	s.Values["temperature"] = 24
	if s.Alarm() != "湿度异常" {
		t.Fatalf("unexpected recovery: %v", s.Alarms())
	}
}

func TestTLS(t *testing.T) {
	t.Setenv("MQTT_BROKER", "ssl://127.0.0.1:8883")
	cfg, err := Load()
	if err != nil || cfg.TLS == nil || cfg.TLS.InsecureSkipVerify || cfg.TLS.ServerName != "127.0.0.1" {
		t.Fatalf("bad TLS settings: %v", err)
	}
	t.Setenv("MQTT_CA_FILE", "missing-test-ca.pem")
	if _, err = Load(); err == nil {
		t.Error("missing CA silently ignored")
	}
}

func TestActiveDevices(t *testing.T) {
	if len(Categories) != 2 || len(Defaults) != 12 {
		t.Fatal("unexpected catalog size")
	}
	var counts [buildingCount + 1]int
	for _, d := range Defaults {
		if _, ok := Find(d.Kind); !ok || !validLocation(d.Building, d.Floor) || d.Building == 0 {
			t.Fatalf("invalid default: %s", d.Device)
		}
		counts[d.Building]++
	}
	if counts != [10]int{0, 1, 1, 1, 1, 2, 1, 2, 1, 2} {
		t.Errorf("unexpected building coverage: %v", counts)
	}
	for _, k := range []string{"access", "parking"} {
		if _, ok := Find(k); ok {
			t.Errorf("retired category %s", k)
		}
	}
}

func TestLocationBounds(t *testing.T) {
	if !validLocation(0, 0) || !validLocation(9, 5) {
		t.Fatal("valid location rejected")
	}
	for _, p := range [][2]int{{-1, 1}, {0, 1}, {1, 0}, {9, 6}, {10, 1}, {34, 3}} {
		if validLocation(p[0], p[1]) {
			t.Errorf("invalid location accepted: %v", p)
		}
	}
}
