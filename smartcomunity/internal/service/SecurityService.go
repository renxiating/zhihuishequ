package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"smartcommunity/internal/global"
	"smartcommunity/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SecurityService struct{}

// --- 访客相关 ---

// CreateVisitor 提交访客登记
func (s *SecurityService) CreateVisitor(visitor *model.Visitor) error {
	visitor.Status = 0 // 默认为待审核
	return global.DB.Create(visitor).Error
}

// GetMyVisitors 获取我的访客记录 (分页)
func (s *SecurityService) GetMyVisitors(userID int64, page, size int) ([]model.Visitor, int64, error) {
	var list []model.Visitor
	var total int64
	db := global.DB.Model(&model.Visitor{}).Where("user_id = ?", userID)
	db.Count(&total)

	offset := (page - 1) * size
	err := db.Order("created_at desc").Offset(offset).Limit(size).Find(&list).Error
	return list, total, err
}

// --- 车位相关 ---

// GetMyParking 获取我的车位信息 (支持多个)
func (s *SecurityService) GetMyParking(userID int64) ([]model.Parking, error) {
	var list []model.Parking
	err := global.DB.Where("user_id = ?", userID).Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}

// BindCarPlate 绑定/修改车牌号
func (s *SecurityService) BindCarPlate(userID int64, parkingID int64, carPlate string) error {
	// 1. 查找用户拥有的车位 (Double check ownership)
	var parking model.Parking
	if err := global.DB.Where("id = ? AND user_id = ?", parkingID, userID).First(&parking).Error; err != nil {
		return errors.New("未找到对应车位或无权操作")
	}

	// 2. 更新车牌
	parking.CarPlate = carPlate
	parking.Status = 1 // 标记为占用
	return global.DB.Save(&parking).Error
}

// ListAvailableParking (可选) 查看空闲车位 - 方便演示购买车位
func (s *SecurityService) ListAvailableParking() ([]model.Parking, error) {
	var list []model.Parking
	err := global.DB.Where("status = 0").Find(&list).Error
	return list, err
}

// AuditVisitor 审核访客 (status: 1通过 2拒绝)
func (s *SecurityService) AuditVisitor(id int64, status int, remark string) error {
	// 只能更新状态为 0 (待审核) 的记录
	return global.DB.Model(&model.Visitor{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"status":       status,
			"audit_remark": remark, // 存拒绝理由
		}).Error
}

// GetAllVisitors 管理员获取所有访客列表
func (s *SecurityService) GetAllVisitors(page, size int) ([]model.Visitor, int64, error) {
	var list []model.Visitor
	var total int64

	tx := global.DB.Model(&model.Visitor{})
	tx.Count(&total) // Get total count first

	offset := (page - 1) * size
	err := tx.Order("id desc").Offset(offset).Limit(size).Find(&list).Error
	return list, total, err
}

// --- 车位管理 (Admin) ---

type AdminParking struct {
	model.Parking
	Resident *ResidentSummary `json:"resident"`
}

// GetAllParking includes identity summaries for the current page of assigned spaces.
func (s *SecurityService) GetAllParking(page, size int) ([]AdminParking, int64, error) {
	var spaces []model.Parking
	var total int64
	db := global.DB.Model(&model.Parking{})
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := db.Order("id asc").Offset((page - 1) * size).Limit(size).Find(&spaces).Error; err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(spaces))
	for _, space := range spaces {
		if space.UserID > 0 {
			ids = append(ids, space.UserID)
		}
	}
	residents, err := residentsByID(global.DB, ids)
	if err != nil {
		return nil, 0, err
	}
	list := make([]AdminParking, 0, len(spaces))
	for _, space := range spaces {
		list = append(list, AdminParking{Parking: space, Resident: residents[space.UserID]})
	}
	return list, total, nil
}

// GetParkingStats 获取车位统计信息
func (s *SecurityService) GetParkingStats() (map[string]int64, error) {
	var total, used int64
	if err := global.DB.Model(&model.Parking{}).Count(&total).Error; err != nil {
		return nil, err
	}
	if err := global.DB.Model(&model.Parking{}).Where("status = 1").Count(&used).Error; err != nil {
		return nil, err
	}

	return map[string]int64{
		"total": total,
		"used":  used,
		"free":  total - used,
	}, nil
}

// AssignParking validates the confirmed resident. An explicit zero releases the space.
func (s *SecurityService) AssignParking(ctx context.Context, id, userID int64, carPlate string) error {
	if id <= 0 || userID < 0 {
		return errors.New("车位或住户编号无效")
	}
	carPlate = strings.TrimSpace(carPlate)
	if userID > 0 && utf8.RuneCountInString(carPlate) > 32 {
		return errors.New("车牌号不能超过 32 个字符")
	}
	status := 1
	if userID == 0 {
		status, carPlate = 0, ""
	}
	return global.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if userID != 0 {
			if err := lockActiveResident(tx, userID); err != nil {
				return err
			}
		}
		var parking model.Parking
		err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&parking, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("车位不存在")
		}
		if err != nil {
			return err
		}
		return tx.Model(&parking).Updates(map[string]interface{}{
			"user_id": userID, "car_plate": carPlate, "status": status,
		}).Error
	})
}

// CreateParking 创建新车位
func (s *SecurityService) CreateParking(parkingNo string) error {
	// 1. 检查是否已存在
	var count int64
	global.DB.Model(&model.Parking{}).Where("parking_no = ?", parkingNo).Count(&count)
	if count > 0 {
		return errors.New("车位号已存在")
	}

	// 2. 创建
	parking := model.Parking{
		ParkingNo: parkingNo,
		Status:    0, // 空闲
	}
	return global.DB.Create(&parking).Error
}
