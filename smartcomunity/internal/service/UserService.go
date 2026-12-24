package service

import (
	"context"
	"errors"
	"fmt"
	"smartcommunity/internal/global"
	"smartcommunity/internal/model"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserService struct{}

// Logout 用户退出登录
func (s *UserService) Logout(userID int64) error {
	ctx := context.Background()
	redisKey := fmt.Sprintf("login:token:%d", userID)
	return global.RDB.Del(ctx, redisKey).Err()
}

// UpdateInfo updates the profile and records the old avatar for removal on commit.
func (s *UserService) UpdateInfo(userID int64, updates map[string]interface{}) error {
	var oldKey string
	err := global.DB.Transaction(func(tx *gorm.DB) error {
		newAvatar, changed := updates["avatar"].(string)
		if changed {
			key := managedImageKey(newAvatar)
			if key != "" && !strings.HasPrefix(key, ImageCommon+"/") && !ownsImage(newAvatar, ImageAvatar, userID) {
				return errors.New("无效的头像图片")
			}
			var user model.SysUser
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "avatar").First(&user, userID).Error; err != nil {
				return err
			}
			if newAvatar != user.Avatar {
				if err := checkImageAssignment(tx, newAvatar, ImageAvatar); err != nil {
					return err
				}
			}
			key, err := queueReplacedImage(tx, user.Avatar, newAvatar, ImageAvatar)
			if err != nil {
				return err
			}
			oldKey = key
		}
		return tx.Model(&model.SysUser{}).Where("id = ?", userID).Updates(updates).Error
	})
	if err == nil {
		processImageDeletion(oldKey)
	}
	return err
}

// GetInfo 获取最新用户信息 (刷新页面用)
func (s *UserService) GetInfo(userID int64) (*model.SysUser, error) {
	var user model.SysUser
	err := global.DB.First(&user, userID).Error
	user.HasPassword = user.Password != ""
	return &user, err
}

func (s *UserService) RegisterFace(userID int64, faceImageURL string) error {
	faceImageURL = strings.TrimSpace(faceImageURL)
	if faceImageURL == "" {
		return errors.New("face image url is required")
	}

	var user model.SysUser
	if err := global.DB.First(&user, userID).Error; err != nil {
		return errors.New("user not found")
	}

	return global.DB.Model(&user).Updates(map[string]interface{}{
		"face_registered": true,
		"face_image_url":  faceImageURL,
	}).Error
}
