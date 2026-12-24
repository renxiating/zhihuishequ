package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"smartcommunity/internal/global"
	"smartcommunity/internal/model"
	"smartcommunity/pkg/utils"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

const defaultAccountAvatar = "https://cube.elemecdn.com/3/7c/3ea6beec64369c2642b92c6726f1epng.png"

var (
	accountPattern      = regexp.MustCompile(`^[a-z][a-z0-9_]{2,31}$`)
	mobilePattern       = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	errWrongCredentials = errors.New("账号或密码错误")
)

// BackfillLegacyAccounts assigns a stable login name without changing legacy credentials or profile data.
func BackfillLegacyAccounts(db *gorm.DB) error {
	return db.Exec("UPDATE sys_user SET account = CONCAT('legacy_', id) WHERE account IS NULL OR account = ''").Error
}

func normalizedAccount(name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !accountPattern.MatchString(name) || strings.HasPrefix(name, "legacy_") || strings.HasPrefix(name, "mobile_") {
		return "", errors.New("账号须为 3–32 位字母、数字或下划线，以字母开头，且不能以 legacy_ 或 mobile_ 开头")
	}
	return name, nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < 6 || len(password) > 72 || strings.TrimSpace(password) == "" {
		return errors.New("密码至少 6 个字符，且不能超过 72 字节")
	}
	return nil
}

func isDuplicateKey(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

func (s *UserService) Register(account, realName, password string) (*model.SysUser, error) {
	account, err := normalizedAccount(account)
	if err != nil {
		return nil, err
	}
	realName = strings.TrimSpace(realName)
	if n := utf8.RuneCountInString(realName); n < 1 || n > 64 {
		return nil, errors.New("请填写 1–64 个字符的姓名")
	}
	if err := validatePassword(password); err != nil {
		return nil, err
	}
	hash, err := utils.HashPassword(password)
	if err != nil {
		return nil, errors.New("无法保存密码")
	}
	user := model.SysUser{
		Account: &account, Username: account, RealName: realName, Password: hash,
		Role: "user", Status: 1, Avatar: defaultAccountAvatar,
	}
	// Legacy mobile remains nullable, so new accounts do not fill its historical unique index.
	if err := global.DB.Omit("Mobile", "Email").Create(&user).Error; err != nil {
		if isDuplicateKey(err) {
			return nil, errors.New("该账号已被使用")
		}
		return nil, errors.New("注册失败，请稍后重试")
	}
	return &user, nil
}

func (s *UserService) Login(account, password string) (string, *model.SysUser, error) {
	account = strings.ToLower(strings.TrimSpace(account))
	var user model.SysUser
	query := global.DB
	if mobilePattern.MatchString(account) {
		// Only password login has this legacy alias. OTP flows never consult the old mobile column.
		query = query.Where("mobile = ?", account)
	} else {
		query = query.Where("account = ?", account)
	}
	if err := query.First(&user).Error; err != nil || user.Password == "" || !utils.CheckPasswordHash(password, user.Password) {
		return "", nil, errWrongCredentials
	}
	return startAccountSession(&user)
}

func startAccountSession(user *model.SysUser) (string, *model.SysUser, error) {
	if user.Status != 1 {
		return "", nil, errors.New("账号已冻结")
	}
	token, err := utils.GenerateToken(user.ID, user.Role)
	if err != nil {
		return "", nil, errors.New("Token生成失败")
	}
	if err := global.RDB.Set(context.Background(), fmt.Sprintf("login:token:%d", user.ID), token, 24*time.Hour).Err(); err != nil {
		return "", nil, errors.New("登录服务异常")
	}
	user.HasPassword = user.Password != ""
	return token, user, nil
}

func (s *UserService) LoginByCode(ctx context.Context, mobile, code string) (string, *model.SysUser, bool, error) {
	mobile, err := normalizeContact(ContactMobile, mobile)
	if err != nil {
		return "", nil, false, err
	}
	if err := consumeContactCode(ctx, "login", ContactMobile, mobile, 0, code); err != nil {
		return "", nil, false, err
	}
	user, created, err := findOrCreateMobileAccount(global.DB.WithContext(ctx), mobile)
	if err != nil {
		return "", nil, false, err
	}
	token, loggedIn, err := startAccountSession(user)
	return token, loggedIn, created, err
}

func findOrCreateMobileAccount(db *gorm.DB, mobile string) (*model.SysUser, bool, error) {
	var user model.SysUser
	if err := db.Where("verified_mobile = ?", mobile).First(&user).Error; err == nil {
		return &user, false, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, errors.New("查询用户失败")
	}
	// The separate index ensures an OTP login and profile binding cannot claim the same number.
	for range 3 {
		account := "mobile_" + strings.ToLower(rand.Text()[:20])
		user = model.SysUser{Account: &account, Username: account, VerifiedMobile: &mobile, Role: "user", Status: 1, Avatar: defaultAccountAvatar}
		err := db.Omit("Mobile", "Email").Create(&user).Error
		if err == nil {
			return &user, true, nil
		}
		if !isDuplicateKey(err) {
			break
		}
		user = model.SysUser{}
		if err := db.Where("verified_mobile = ?", mobile).First(&user).Error; err == nil {
			return &user, false, nil
		}
	}
	return nil, false, errors.New("自动注册失败，请重试")
}

func (s *UserService) ChangePassword(userID int64, oldPassword, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	var user model.SysUser
	if err := global.DB.Select("id", "password").First(&user, userID).Error; err != nil {
		return errors.New("用户不存在")
	}
	if user.Password != "" && !utils.CheckPasswordHash(oldPassword, user.Password) {
		return errors.New("旧密码错误")
	}
	return s.savePassword(user, newPassword, "")
}

func (s *UserService) ResetPassword(ctx context.Context, mobile, code, password string) error {
	mobile, err := normalizeContact(ContactMobile, mobile)
	if err != nil {
		return err
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	if err := consumeContactCode(ctx, "reset", ContactMobile, mobile, 0, code); err != nil {
		return err
	}
	var user model.SysUser
	if err := global.DB.Where("verified_mobile = ? AND status = 1", mobile).First(&user).Error; err != nil {
		return errors.New("该手机号未绑定有效账号")
	}
	return s.savePassword(user, password, mobile)
}

func (s *UserService) savePassword(user model.SysUser, password, verifiedMobile string) error {
	hash, err := utils.HashPassword(password)
	if err != nil {
		return errors.New("无法保存密码")
	}
	return global.DB.Transaction(func(tx *gorm.DB) error {
		account := tx.Model(&model.SysUser{}).
			Where("id = ? AND status = 1 AND COALESCE(password, '') = ?", user.ID, user.Password)
		if verifiedMobile != "" {
			account = account.Where("verified_mobile = ?", verifiedMobile)
		}
		res := account.Update("password", hash)
		if res.Error != nil || res.RowsAffected != 1 {
			return errors.New("密码未更新，请重试")
		}
		if err := s.Logout(user.ID); err != nil {
			return errors.New("登录服务异常，请稍后重试")
		}
		return nil
	})
}
