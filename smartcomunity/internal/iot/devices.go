package iot

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"smartcommunity/internal/model"
	"strings"
	"time"
)

const buildingCount = 9

// Buildings are numbered from the front row to the back. (0, 0) means unassigned.
func validLocation(building, floor int) bool {
	return (building == 0 && floor == 0) ||
		(building >= 1 && building <= buildingCount && floor >= 1 && floor <= 5)
}

type Device struct {
	Kind       string     `gorm:"primaryKey;size:16" json:"kind"`
	Device     string     `gorm:"primaryKey;size:48" json:"device"`
	Name       string     `gorm:"size:64" json:"name"`
	Building   int        `json:"building"`
	Floor      int        `json:"floor"`
	LatestID   uint64     `json:"-"`
	LastSample *time.Time `json:"last_sample"`
}

func (Device) TableName() string { return "iot_devices" }

var Defaults = []Device{
	{Kind: "environment", Device: "ENV-01", Name: "1号楼大厅温湿度", Building: 1, Floor: 1},
	{Kind: "environment", Device: "ENV-02", Name: "2号楼走廊温湿度", Building: 2, Floor: 3},
	{Kind: "environment", Device: "ENV-03", Name: "4号楼电梯厅温湿度", Building: 4, Floor: 2},
	{Kind: "environment", Device: "ENV-04", Name: "5号楼活动室温湿度", Building: 5, Floor: 3},
	{Kind: "environment", Device: "ENV-05", Name: "6号楼配电室温湿度", Building: 6, Floor: 1},
	{Kind: "environment", Device: "ENV-06", Name: "7号楼水泵房温湿度", Building: 7, Floor: 1},
	{Kind: "environment", Device: "ENV-07", Name: "8号楼顶层走廊温湿度", Building: 8, Floor: 5},
	{Kind: "environment", Device: "ENV-08", Name: "9号楼大厅温湿度", Building: 9, Floor: 2},
	{Kind: "meter", Device: "METER-01", Name: "3号楼公共水电表", Building: 3, Floor: 1},
	{Kind: "meter", Device: "METER-02", Name: "5号楼水电总表", Building: 5, Floor: 1},
	{Kind: "meter", Device: "METER-03", Name: "7号楼商业水电表", Building: 7, Floor: 2},
	{Kind: "meter", Device: "METER-04", Name: "9号楼公共水电表", Building: 9, Floor: 1},
}

type Incident struct {
	ID          uint64     `json:"id" gorm:"primaryKey"`
	Kind        string     `json:"kind" gorm:"size:16;index:idx_active,priority:1"`
	Device      string     `json:"device" gorm:"size:48;index:idx_active,priority:2"`
	Rule        string     `json:"rule" gorm:"size:64"`
	StartedAt   time.Time  `json:"started_at"`
	LastAt      time.Time  `json:"last_at"`
	LastReading uint64     `json:"last_reading"`
	Hits        int        `json:"hits"`
	RecoveredAt *time.Time `json:"recovered_at" gorm:"index:idx_active,priority:3"`
	Handler     int64      `json:"handler"`
	RepairID    int64      `json:"repair_id"`
	ClosedAt    *time.Time `json:"closed_at" gorm:"index"`
	Note        string     `json:"note" gorm:"size:250"`
}

func (Incident) TableName() string { return "iot_incidents" }

func track(tx *gorm.DB, row Reading) error {
	if _, ok := Find(row.Kind); !ok {
		return nil
	}
	k, d, t := row.Kind, row.Device, row.MeasuredAt
	node := Device{Kind: k, Device: d, Name: d}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&node).Error; err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("kind=? AND device=?", k, d).First(&node).Error; err != nil {
		return err
	}
	if node.LatestID == row.ID || (node.LastSample != nil && !t.After(*node.LastSample)) {
		return nil
	}
	if err := tx.Model(&node).Updates(map[string]any{"last_sample": t, "latest_id": row.ID}).Error; err != nil {
		return err
	}
	// Retain old samples for charts but never open or clear a live incident with a replay.
	if row.ReceivedAt.Sub(t) > 7*time.Minute || time.Since(t) > 7*time.Minute {
		return nil
	}
	var active []Incident
	if err := tx.Where("kind=? AND device=? AND recovered_at IS NULL", k, d).Find(&active).Error; err != nil {
		return err
	}
	current := map[string]bool{}
	for _, rule := range row.Alarms() {
		current[rule] = true
	}
	for _, event := range active {
		if current[event.Rule] {
			event.Hits++
			event.LastAt = t
			event.LastReading = row.ID
			delete(current, event.Rule)
		} else {
			event.RecoveredAt = &t
		}
		if err := tx.Save(&event).Error; err != nil {
			return err
		}
	}
	for rule := range current {
		event := Incident{Kind: k, Device: d, Rule: rule, StartedAt: t, LastAt: t, LastReading: row.ID, Hits: 1}
		if err := tx.Create(&event).Error; err != nil {
			return err
		}
	}
	return nil
}

func prepare(db *gorm.DB) error {
	if err := db.AutoMigrate(&Reading{}, &Device{}, &Incident{}); err != nil {
		return err
	}
	for _, d := range Defaults {
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&d).Error; err != nil {
			return err
		}
	}
	var rows []Reading
	// Migrate the most recent measured sample for devices not yet in the inventory.
	if err := db.Raw(`SELECT r.* FROM iot_readings r LEFT JOIN iot_devices d ON r.kind=d.kind AND r.device=d.device
 WHERE r.kind IN ? AND (d.last_sample IS NULL OR d.last_sample < r.measured_at)
 AND r.id=(SELECT z.id FROM iot_readings z WHERE z.kind=r.kind AND z.device=r.device ORDER BY z.measured_at DESC,z.id DESC LIMIT 1)
 ORDER BY r.measured_at DESC,r.id DESC`, supportedKinds()).Scan(&rows).Error; err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, row := range rows {
		key := row.Kind + "/" + row.Device
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := db.Transaction(func(tx *gorm.DB) error { return track(tx, row) }); err != nil {
			return err
		}
	}
	return nil
}

func (r *Receiver) Locate(ctx context.Context, d Device) error {
	d.Name = strings.TrimSpace(d.Name)
	_, ok := Find(d.Kind)
	if !ok || !DeviceID.MatchString(d.Device) || len([]rune(d.Name)) > 64 || d.Name == "" || !validLocation(d.Building, d.Floor) {
		return errors.New("设备名称或位置无效")
	}
	if r.client == nil {
		return errors.New("接收器未配置")
	}
	var node Device
	db := r.db.WithContext(ctx)
	if err := db.Where("kind=? AND device=?", d.Kind, d.Device).First(&node).Error; err != nil {
		return errors.New("设备尚未登记")
	}
	if err := db.Model(&node).Updates(map[string]any{"name": d.Name, "building": d.Building, "floor": d.Floor}).Error; err != nil {
		return errors.New("设备更新失败")
	}
	r.notify()
	return nil
}
func (r *Receiver) Handle(ctx context.Context, id uint64, action, note string, uid int64) error {
	if r.simulated && action == "repair" {
		return errors.New("模拟告警不能生成正式报修工单")
	}
	if r.client == nil || uid <= 0 || id == 0 {
		return errors.New("事件不可用")
	}
	note = strings.TrimSpace(note)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var event Incident
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("kind IN ?", supportedKinds()).First(&event, id).Error; err != nil {
			return errors.New("未找到事件")
		}
		if event.ClosedAt != nil {
			return errors.New("告警已经关闭")
		}
		if event.Handler != 0 && event.Handler != uid {
			return errors.New("此告警已由其他人员认领")
		}
		switch action {
		case "claim":
			event.Handler = uid
		case "repair":
			if event.RepairID > 0 {
				return nil
			}
			if event.RecoveredAt != nil {
				return errors.New("设备已恢复，请复核")
			}
			var device Device
			if tx.Where("kind=? AND device=?", event.Kind, event.Device).First(&device).Error != nil {
				return errors.New("未找到设备")
			}
			repair := model.Repair{Type: 1, UserID: uid, Category: "设备巡检", Content: "[物联网模拟] " + device.Name + " (" + device.Device + ") " + event.Rule + " · " + event.StartedAt.Format("2006-01-02 15:04")}
			if err := tx.Create(&repair).Error; err != nil {
				return errors.New("工单创建失败")
			}
			event.RepairID = repair.ID
			event.Handler = uid
		case "close":
			if event.RecoveredAt == nil {
				return errors.New("设备仍有异常，暂不能关闭")
			}
			if len([]rune(note)) > 250 || note == "" {
				return errors.New("请填写复核结果（最多 250 字）")
			}
			now := time.Now()
			event.ClosedAt = &now
			event.Note = note
			event.Handler = uid
		default:
			return errors.New("操作无效")
		}
		if err := tx.Save(&event).Error; err != nil {
			return errors.New("告警保存失败")
		}
		return nil
	})
	if err == nil {
		r.notify()
	}
	return err
}
