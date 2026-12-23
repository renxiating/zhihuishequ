package iot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"time"
)

type Metric struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Unit    string  `json:"unit"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Integer bool    `json:"integer"`
	Example float64 `json:"example"`
}

type Category struct {
	Kind    string   `json:"kind"`
	Label   string   `json:"label"`
	Device  string   `json:"device"`
	Metrics []Metric `json:"metrics"`
}

// Water and electricity readings refer to the preceding sampling period.
var Categories = []Category{
	{"environment", "环境监测", "ENV-01", []Metric{
		{"temperature", "温度", "°C", -60, 100, false, 24.5},
		{"humidity", "相对湿度", "%", 0, 100, false, 58},
	}},
	{"meter", "水电用量", "METER-01", []Metric{
		{"water", "用水量", "m³", 0, 100000, false, 0.35},
		{"electricity", "用电量", "kWh", 0, 100000, false, 1.8},
	}},
}

func supportedKinds() []string {
	kinds := make([]string, len(Categories))
	for i, c := range Categories {
		kinds[i] = c.Kind
	}
	return kinds
}

func Find(kind string) (Category, bool) {
	for _, c := range Categories {
		if c.Kind == kind {
			return c, true
		}
	}
	return Category{}, false
}

type Values map[string]float64

func (v *Values) UnmarshalJSON(b []byte) error {
	var raw map[string]*float64
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*v = make(Values, len(raw))
	for k, n := range raw {
		if n == nil {
			return errors.New("读数不能为空")
		}
		(*v)[k] = *n
	}
	return nil
}

type Sample struct {
	Device string `json:"device" gorm:"size:48;index:idx_iot_device,priority:2"`
	Kind   string `json:"kind" gorm:"size:16;index:idx_iot_kind,priority:1;index:idx_iot_device,priority:1"`
	Values Values `json:"values" gorm:"serializer:json;type:json"`
}

type Message struct {
	MessageID  string `json:"message_id" gorm:"size:64;uniqueIndex"`
	Sample     `gorm:"embedded"`
	MeasuredAt time.Time `json:"measured_at"`
}

var DeviceID = regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$")
var messageID = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func (s Sample) Validate() error {
	c, ok := Find(s.Kind)
	if !ok || !DeviceID.MatchString(s.Device) {
		return errors.New("设备类型或编号无效")
	}
	if len(c.Metrics) != len(s.Values) {
		return errors.New("读数字段不完整或包含未知字段")
	}
	for _, m := range c.Metrics {
		v, ok := s.Values[m.Key]
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) || v < m.Min || v > m.Max || (m.Integer && v != math.Trunc(v)) {
			return fmt.Errorf("%s超出范围或格式错误", m.Label)
		}
	}
	return nil
}

// Decode numeric fields strictly. JSON null must not silently become a zero reading.
func Decode(b []byte, dst any) error {
	if len(b) > 4096 {
		return errors.New("报文过大")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("报文格式错误")
	}
	return nil
}

func Parse(prefix, topic string, b []byte) (Message, error) {
	var m Message
	if err := Decode(b, &m); err != nil {
		return m, err
	}
	if !messageID.MatchString(m.MessageID) || topic != prefix+"/"+m.Device+"/data" ||
		m.MeasuredAt.Year() < 2000 || m.MeasuredAt.After(time.Now().Add(5*time.Minute)) {
		return m, errors.New("消息编号、主题或采集时间无效")
	}
	return m, m.Validate()
}

func (s Sample) Alarm() string { return strings.Join(s.Alarms(), "、") }

func (s Sample) Alarms() []string {
	var list []string
	v := s.Values
	switch s.Kind {
	case "environment":
		if v["temperature"] >= 35 || v["temperature"] <= 0 {
			list = append(list, "温度异常")
		}
		if v["humidity"] >= 85 || v["humidity"] <= 20 {
			list = append(list, "湿度异常")
		}
	case "meter":
		if v["water"] >= 3 {
			list = append(list, "用水量偏高")
		}
		if v["electricity"] >= 10 {
			list = append(list, "用电量偏高")
		}

	}
	return list
}
