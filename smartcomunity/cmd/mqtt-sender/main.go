// mqtt-sender is a loopback-only simulator. It never accesses the platform DB.
package main

import (
	cryptorand "crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"smartcommunity/internal/iot"
)

//go:embed index.html
var page []byte

const address = "127.0.0.1:9086"
const period = 5 * time.Minute

type event struct {
	iot.Message
	Mode   string `json:"mode"`
	Result string `json:"result"`
}

type simulator struct {
	client mqtt.Client
	prefix string
	mu     sync.Mutex
	next   time.Time
	events []event
	busy   bool
}

func randomSample(c iot.Category) iot.Sample {
	var v iot.Values
	switch c.Kind {
	case "environment":
		v = iot.Values{"temperature": float64(180+rand.IntN(190)) / 10, "humidity": float64(35 + rand.IntN(53))}
	case "meter":
		v = iot.Values{"water": float64(rand.IntN(180)) / 100, "electricity": float64(rand.IntN(1100)) / 100}

	}
	return iot.Sample{Kind: c.Kind, Device: c.Device, Values: v}
}

func (s *simulator) publish(sample iot.Sample, mode string) error {
	id := make([]byte, 16)
	cryptorand.Read(id)
	e := event{Message: iot.Message{MessageID: hex.EncodeToString(id), Sample: sample, MeasuredAt: time.Now().UTC()}, Mode: mode}
	data, err := json.Marshal(e.Message)
	if err != nil {
		return err
	}
	e.Result = "代理已确认"
	if !s.client.IsConnectionOpen() {
		e.Result = "未连接，未发送"
	} else {
		token := s.client.Publish(s.prefix+"/"+sample.Device+"/data", 1, false, data)
		if !token.WaitTimeout(6 * time.Second) {
			e.Result = "确认超时，结果未知"
		} else if token.Error() != nil {
			e.Result = "发布失败"
		}
	}
	s.mu.Lock()
	s.events = append([]event{e}, s.events...)
	if len(s.events) > 30 {
		s.events = s.events[:30]
	}
	s.mu.Unlock()
	if e.Result != "代理已确认" {
		return errors.New(e.Result)
	}
	return nil
}

// The timer lives in Go, so closing the browser doesn't stop automatic sends.
func (s *simulator) tick(now time.Time) {
	s.mu.Lock()
	if s.next.IsZero() || now.Before(s.next) || s.busy || !s.client.IsConnectionOpen() {
		s.mu.Unlock()
		return
	}
	s.next = now.Add(period)
	s.busy = true
	s.mu.Unlock()
	defer s.finish()
	for _, node := range iot.Defaults {
		c, _ := iot.Find(node.Kind)
		c.Device = node.Device
		s.mu.Lock()
		stopped := s.next.IsZero()
		s.mu.Unlock()
		if stopped {
			return
		}
		if err := s.publish(randomSample(c), "定时"); err != nil {
			log.Printf("定时发布 %s: %v", c.Kind, err)
		}
	}
}
func (s *simulator) finish() { s.mu.Lock(); s.busy = false; s.mu.Unlock() }

func (s *simulator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	if r.Host != address && r.Host != "localhost:9086" {
		http.Error(w, "仅允许本机访问", 403)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/status" {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"categories": iot.Categories, "nodes": iot.Defaults, "prefix": s.prefix, "connected": s.client.IsConnectionOpen(), "busy": s.busy, "next": s.next.UnixMilli(), "events": s.events})
		return
	}
	if r.Method != "POST" || r.URL.Path != "/control" {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("X-Simulator") != "local" || r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(w, "仅允许本机页面操作", 403)
		return
	}
	var req struct {
		Action string `json:"action"`
		iot.Sample
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || iot.Decode(body, &req) != nil {
		http.Error(w, "请检查输入格式", 400)
		return
	}
	s.mu.Lock()
	if req.Action == "stop" {
		s.next = time.Time{}
		s.mu.Unlock()
		return
	}
	if s.busy || !s.client.IsConnectionOpen() {
		s.mu.Unlock()
		http.Error(w, "正在发送或等待 MQTT 连接", 409)
		return
	}
	if req.Action == "start" {
		if s.next.IsZero() {
			s.next = time.Now()
		}
		s.mu.Unlock()
		return
	}
	s.busy = true
	s.mu.Unlock()
	defer s.finish()
	switch req.Action {
	case "random":
		cat, ok := iot.Find(req.Kind)
		if !ok {
			http.Error(w, "设备类型无效", 400)
			return
		}
		req.Values = randomSample(cat).Values
	case "manual":
	default:
		http.Error(w, "未知操作", 400)
		return
	}
	if err := req.Validate(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	mode := "手动"
	if req.Action == "random" {
		mode = "随机"
	}
	if err := s.publish(req.Sample, mode); err != nil {
		http.Error(w, err.Error(), 502)
	}
}

func main() {
	cfg, err := iot.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Broker == "" {
		log.Fatal("请设置 MQTT_BROKER 或 config/mqtt.local.yaml")
	}
	s := &simulator{client: mqtt.NewClient(cfg.Options("tx")), prefix: cfg.Prefix}
	s.client.Connect()
	if os.Getenv("IOT_SIMULATOR_AUTOSTART") == "1" {
		s.next = time.Now()
		log.Print("模拟器每 5 分钟上报一轮读数")
		runSchedule(s)
		return
	}
	go runSchedule(s)
	log.Print("模拟器控制台 http://" + address)
	server := &http.Server{Addr: address, Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func runSchedule(s *simulator) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		s.tick(now)
	}
}
