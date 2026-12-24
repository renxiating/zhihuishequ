package service

import (
	"context"
	"errors"
	"strings"

	"smartcommunity/internal/global"
	"smartcommunity/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ResidentSummary struct {
	ID       int64   `json:"id"`
	Account  *string `json:"account"`
	RealName string  `json:"real_name"`
	Username string  `json:"username"`
}

func residentSummaries(db *gorm.DB) *gorm.DB {
	return db.Model(&model.SysUser{}).Select("id", "account", "real_name", "username")
}

func (s *AdminService) LookupResident(ctx context.Context, identifier string) (ResidentSummary, error) {
	identifier = strings.ToLower(strings.TrimSpace(identifier))
	var resident ResidentSummary
	query := residentSummaries(global.DB.WithContext(ctx)).Where("status = 1")
	switch {
	case mobilePattern.MatchString(identifier):
		query = query.Where("verified_mobile = ?", identifier)
	case accountPattern.MatchString(identifier):
		query = query.Where("account = ?", identifier)
	default:
		return resident, errors.New("请输入登录账号或已验证的 11 位手机号")
	}
	err := query.Take(&resident).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return resident, errors.New("未找到可用住户，请核对登录账号或已绑定手机号")
	}
	if err != nil {
		return resident, errors.New("暂时无法查找住户")
	}
	return resident, nil
}

// Lock the confirmed resident until the assignment or bill transaction is complete.
func lockActiveResident(tx *gorm.DB, id int64) error {
	var owner model.SysUser
	err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND status = 1", id).Take(&owner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New("住户不存在或账号已冻结")
	}
	return err
}

func residentsByID(db *gorm.DB, ids []int64) (map[int64]*ResidentSummary, error) {
	residents := make(map[int64]*ResidentSummary)
	if len(ids) == 0 {
		return residents, nil
	}
	var rows []ResidentSummary
	if err := residentSummaries(db).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		residents[rows[i].ID] = &rows[i]
	}
	return residents, nil
}
