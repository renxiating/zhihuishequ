package iot

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	mysqlcfg "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type Reading struct {
	ID         uint64 `json:"id" gorm:"primaryKey;index:idx_iot_kind,priority:2;index:idx_iot_device,priority:3;index:idx_iot_alarm,priority:2"`
	Message    `gorm:"embedded"`
	ReceivedAt time.Time `json:"received_at"`
	Alarm      string    `json:"alarm" gorm:"size:64"`
	Abnormal   bool      `json:"-" gorm:"index:idx_iot_alarm,priority:1"`
}

func (Reading) TableName() string { return "iot_readings" }

type Receiver struct {
	db        *gorm.DB
	client    mqtt.Client
	prefix    string
	simulated bool
	state     atomic.Value
	rejected  atomic.Uint64
	mu        sync.Mutex
	updates   chan struct{}
}

func Start(db *gorm.DB, demoDSN string) *Receiver {
	r := &Receiver{updates: make(chan struct{}), simulated: demoDSN != ""}
	if r.simulated {
		demoDB, err := openDemoDB(db, demoDSN)
		if err != nil {
			log.Print("物联网演示数据库配置或连接失败")
			r.state.Store("演示数据库连接失败")
			return r
		}
		db = demoDB
	}
	r.db = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	r.state.Store("未配置 MQTT")
	cfg, err := loadConfig(r.simulated)
	if err != nil {
		log.Print(err)
		r.state.Store("MQTT 配置错误")
		return r
	}
	if cfg.Broker == "" {
		return r
	}
	if err := prepare(r.db); err != nil {
		log.Print("MQTT 数据表初始化失败")
		r.state.Store("数据表初始化失败")
		return r
	}
	r.prefix = cfg.Prefix
	r.state.Store("正在连接")
	opts := cfg.Options("rx").SetCleanSession(false).SetAutoAckDisabled(true).
		SetDefaultPublishHandler(r.receive).
		SetConnectionLostHandler(func(mqtt.Client, error) { r.state.Store("连接中断，正在重连"); r.notify() }).
		SetOnConnectHandler(func(c mqtt.Client) {
			r.state.Store("正在订阅")
			t := c.Subscribe(r.prefix+"/+/data", 1, r.receive)
			if !t.WaitTimeout(8*time.Second) || t.Error() != nil {
				r.state.Store("订阅失败")
				return
			}
			if sub, ok := t.(*mqtt.SubscribeToken); ok && sub.Result()[r.prefix+"/+/data"] == 0x80 {
				r.state.Store("没有订阅权限")
				return
			}
			r.state.Store("已订阅")
			r.notify()
		})
	r.client = mqtt.NewClient(opts)
	r.client.Connect()
	return r
}

func openDemoDB(businessDB *gorm.DB, dsn string) (*gorm.DB, error) {
	cfg, err := mysqlcfg.ParseDSN(dsn)
	if err != nil || cfg.DBName == "" {
		return nil, errors.New("演示数据库地址无效")
	}
	if businessDB.Migrator().CurrentDatabase() == cfg.DBName {
		return nil, errors.New("演示模式必须使用独立数据库")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	conn, err := db.DB()
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(4)
	conn.SetMaxIdleConns(2)
	return db, nil
}

func (r *Receiver) receive(c mqtt.Client, msg mqtt.Message) {
	m, err := Parse(r.prefix, msg.Topic(), msg.Payload())
	if err != nil {
		r.rejected.Add(1)
		msg.Ack()
		return
	}
	alarm := m.Alarm()
	reading := Reading{Message: m, ReceivedAt: time.Now(), Alarm: alarm, Abnormal: alarm != ""}
	// Keep QoS 1 deliveries unacknowledged until the transaction commits.
	for c.IsConnectionOpen() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			reading.ID = 0
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&reading)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				// During a rolling upgrade the old receiver may have inserted the
				// sample without updating the new inventory. Trust only the stored row.
				var stored Reading
				if err := tx.Where("message_id = ?", m.MessageID).First(&stored).Error; err != nil {
					return err
				}
				return track(tx, stored)
			}
			return track(tx, reading)
		})
		cancel()
		if err == nil {
			r.notify()
			msg.Ack()
			return
		}
		log.Print("MQTT 写入失败，稍后重试")
		time.Sleep(3 * time.Second)
	}
}

func (r *Receiver) notify() {
	r.mu.Lock()
	defer r.mu.Unlock()
	close(r.updates)
	r.updates = make(chan struct{})
}

func (r *Receiver) Changes() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.updates
}

type Dashboard struct {
	Simulated  bool       `json:"simulated"`
	State      string     `json:"state"`
	Rejected   uint64     `json:"rejected"`
	Categories []Category `json:"categories"`
	Devices    []Device   `json:"devices"`
	Latest     []Reading  `json:"latest"`
	History    []Reading  `json:"history"`
	Alarms     []Reading  `json:"alarms"`
	Events     []Incident `json:"events"`
	Recent     []Reading  `json:"recent"`
	Now        time.Time  `json:"now"`
}

func (r *Receiver) Dashboard(ctx context.Context, kind, device string, group bool) (Dashboard, error) {
	result := Dashboard{Simulated: r.simulated, State: r.state.Load().(string), Rejected: r.rejected.Load(), Categories: Categories, Now: time.Now()}
	if r.client == nil {
		return result, nil
	}
	if !r.client.IsConnectionOpen() {
		result.State = "等待 MQTT 连接"
	}
	db := r.db.WithContext(ctx)
	kinds := supportedKinds()
	if err := db.Where("kind IN ?", kinds).Order("kind, device").Find(&result.Devices).Error; err != nil {
		return result, err
	}
	for i := range result.Devices {
		if !validLocation(result.Devices[i].Building, result.Devices[i].Floor) {
			result.Devices[i].Building, result.Devices[i].Floor = 0, 0
		}
	}
	if err := db.Where("iot_readings.kind IN ?", kinds).Joins("JOIN iot_devices AS d ON d.latest_id=iot_readings.id").Order("measured_at DESC").Find(&result.Latest).Error; err != nil {
		return result, err
	}
	if group {
		// Bound the result per device so a fast sender cannot displace other devices.
		err := db.Raw(`SELECT r.* FROM iot_readings r JOIN (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY device ORDER BY measured_at DESC, id DESC) AS rn
    FROM iot_readings WHERE kind = ? AND measured_at >= ?
  ) ranked ON ranked.id = r.id WHERE ranked.rn <= 288
  ORDER BY r.measured_at DESC, r.id DESC`, kind, result.Now.Add(-24*time.Hour)).Scan(&result.History).Error
		if err != nil {
			return result, err
		}
	} else {
		if device == "" {
			for _, row := range result.Latest {
				if row.Kind == kind {
					device = row.Device
					break
				}
			}
		}
		if err := db.Where("kind = ? AND device = ?", kind, device).Order("measured_at DESC,id DESC").Limit(288).Find(&result.History).Error; err != nil {
			return result, err
		}
	}
	if err := db.Where("kind IN ? AND abnormal = ?", kinds, true).Order("measured_at DESC").Limit(20).Find(&result.Alarms).Error; err != nil {
		return result, err
	}
	if err := db.Where("kind IN ?", kinds).Order("id DESC").Limit(16).Find(&result.Recent).Error; err != nil {
		return result, err
	}
	if err := db.Where("kind IN ? AND closed_at IS NULL", kinds).Order("recovered_at IS NULL DESC,last_at DESC").Find(&result.Events).Error; err != nil {
		return result, err
	}
	var closed []Incident
	err := db.Where("kind IN ? AND closed_at IS NOT NULL", kinds).Order("closed_at DESC").Limit(30).Find(&closed).Error
	result.Events = append(result.Events, closed...)
	return result, err
}
