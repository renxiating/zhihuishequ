package service

import (
	"context"
	"errors"
	"smartcommunity/internal/global"
	"smartcommunity/internal/model"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserService struct{}

// Logout 注销该账号的所有在线会话（用于改密/重置密码等安全场景）。
func (s *UserService) Logout(userID int64) error {
	return RevokeAllUserSessions(context.Background(), userID)
}

// LogoutSession 仅注销当前端对应的单个会话 Token，不影响同一账号的其他在线端。
func (s *UserService) LogoutSession(ctx context.Context, userID int64, token string) error {
	return RevokeUserSession(ctx, userID, token)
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
