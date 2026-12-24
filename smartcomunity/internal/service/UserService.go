package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"smartcommunity/internal/global"
	"smartcommunity/internal/model"
	"smartcommunity/pkg/utils"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserService struct{}

// Register 用户注册逻辑
func (s *UserService) Register(user *model.SysUser) error {
	// 1. 检查手机号是否已存在
	var count int64
	global.DB.Model(&model.SysUser{}).Where("mobile = ?", user.Mobile).Count(&count)
	if count > 0 {
		return errors.New("该手机号已注册")
	}

	// 2. 密码加密
	hash, err := utils.HashPassword(user.Password)
	if err != nil {
		return err
	}
	user.Password = hash

	// 3. 设置默认值
	if user.Role == "" {
		user.Role = "user"
	}
	user.Balance = 100.00
	user.Status = 1
	// 确保 email 唯一性检查可以加在这里，暂时略过

	// 4. 写入数据库
	return global.DB.Create(user).Error
}

// Login 用户登录逻辑
func (s *UserService) Login(mobile, password, ip, userAgent string) (string, *model.SysUser, error) {
	var user model.SysUser
	// 1. 根据手机号查询用户
	if err := global.DB.Where("mobile = ?", mobile).First(&user).Error; err != nil {
		return "", nil, errors.New("账号不存在")
	}

	// 2. 验证密码
	if !utils.CheckPasswordHash(password, user.Password) {
		return "", nil, errors.New("密码错误")
	}

	if user.Status == 0 {
		return "", nil, errors.New("账号已冻结")
	}

	// 生成 Token
	token, err := utils.GenerateToken(user.ID, user.Role)
	if err != nil {
		return "", nil, errors.New("Token生成失败")
	}

	// --- [新增 Redis 逻辑] ---
	// Key 格式: "login:token:{userId}"
	// Value: token 字符串
	// 过期时间: 与 JWT 过期时间保持一致 (24小时)
	redisKey := fmt.Sprintf("login:token:%d", user.ID)
	ctx := context.Background()

	// Set 第三个参数是过期时间，这里设为 24 小时
	err = global.RDB.Set(ctx, redisKey, token, 24*time.Hour).Err()
	if err != nil {
		// 如果 Redis 存入失败，建议报错，保证安全性
		return "", nil, errors.New("登录服务异常")
	}
	// -----------------------

	return token, &user, nil
}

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

// ChangePassword 修改密码
func (s *UserService) ChangePassword(userID int64, oldPwd, newPwd string) error {
	var user model.SysUser
	if err := global.DB.First(&user, userID).Error; err != nil {
		return errors.New("用户不存在")
	}
	if !utils.CheckPasswordHash(oldPwd, user.Password) {
		return errors.New("旧密码错误")
	}
	hash, err := utils.HashPassword(newPwd)
	if err != nil {
		return err
	}
	return global.DB.Model(&user).Update("password", hash).Error
}

// ResetPassword 重置密码 (忘记密码)
func (s *UserService) ResetPassword(mobile, code, newPwd string) error {
	if err := consumeSMSCode(mobile, code); err != nil {
		return err
	}
	var user model.SysUser
	if err := global.DB.Where("mobile = ?", mobile).First(&user).Error; err != nil {
		return errors.New("该手机号未注册")
	}
	hash, err := utils.HashPassword(newPwd)
	if err != nil {
		return err
	}
	return global.DB.Model(&user).Update("password", hash).Error
}

// GetInfo 获取最新用户信息 (刷新页面用)
func (s *UserService) GetInfo(userID int64) (*model.SysUser, error) {
	var user model.SysUser
	err := global.DB.First(&user, userID).Error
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

// Consume a valid code only once, even when two requests arrive together.
var consumeCode = redis.NewScript("if redis.call('GET',KEYS[1]) == ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0")

func consumeSMSCode(mobile, code string) error {
	if strings.TrimSpace(os.Getenv("COMMUNITY_SMS_URL")) == "" {
		return errors.New("短信服务未配置")
	}
	ok, err := consumeCode.Run(context.Background(), global.RDB, []string{"sms:code:" + mobile}, strings.TrimSpace(code)).Int()
	if err != nil || ok != 1 {
		return errors.New("验证码错误或已失效")
	}
	return nil
}

func (s *UserService) SendSMSCode(mobile string) error {
	url := strings.TrimSpace(os.Getenv("COMMUNITY_SMS_URL"))
	if url == "" {
		return errors.New("短信服务未配置")
	}
	value, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return errors.New("验证码生成失败")
	}
	code := fmt.Sprintf("%06d", value)
	payload := map[string]interface{}{
		"code":    code,
		"targets": mobile,
	}
	jsonBody, _ := json.Marshal(payload)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		return errors.New("短信发送失败")
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return errors.New("短信服务异常")
	}
	if err := global.RDB.Set(context.Background(), "sms:code:"+mobile, code, 5*time.Minute).Err(); err != nil {
		return errors.New("验证码保存失败")
	}
	return nil
}

// LoginByCode 验证码登录
func (s *UserService) LoginByCode(mobile, code, ip, userAgent string) (string, *model.SysUser, error) {
	if err := consumeSMSCode(mobile, code); err != nil {
		return "", nil, err
	}
	ctx := context.Background()

	// 2. 查询用户，如果不存在则自动注册
	var user model.SysUser
	if err := global.DB.Where("mobile = ?", mobile).First(&user).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil, errors.New("查询用户失败")
		}
		// 自动注册逻辑
		user = model.SysUser{
			Mobile:   mobile,
			Username: mobile, // 默认用户名 = 手机号
			Role:     "user",
			Status:   1,
			Balance:  0.0,
			Avatar:   "https://cube.elemecdn.com/3/7c/3ea6beec64369c2642b92c6726f1epng.png",
		}
		// 短信首次注册不设置通用密码。可通过短信重置设置个人密码。
		user.Password = ""

		if err := global.DB.Create(&user).Error; err != nil {
			return "", nil, errors.New("自动注册失败: " + err.Error())
		}
	} else {
		// 如果用户存在，检查状态
		if user.Status == 0 {
			return "", nil, errors.New("账号已冻结")
		}
	}

	// 3. 生成 Token
	token, err := utils.GenerateToken(user.ID, user.Role)
	if err != nil {
		return "", nil, errors.New("Token生成失败")
	}

	// 4. 存入 Redis (同普通登录)
	tokenKey := fmt.Sprintf("login:token:%d", user.ID)
	err = global.RDB.Set(ctx, tokenKey, token, 24*time.Hour).Err()
	if err != nil {
		return "", nil, errors.New("登录服务异常")
	}

	return token, &user, nil
}
