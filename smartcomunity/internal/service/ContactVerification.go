package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"smartcommunity/internal/config"
	"smartcommunity/internal/global"
	"smartcommunity/internal/model"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	ContactMobile = "mobile"
	ContactEmail  = "email"
	codeTTL       = 5 * time.Minute
)

var otpPattern = regexp.MustCompile(`^[0-9]{6}$`)

func normalizeContact(kind, value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	switch kind {
	case ContactMobile:
		if mobilePattern.MatchString(value) {
			return value, nil
		}
		return "", errors.New("请输入有效的 11 位手机号")
	case ContactEmail:
		address, err := mail.ParseAddress(value)
		if err == nil && address.Address == value && address.Name == "" && len(value) <= 128 &&
			strings.IndexFunc(value, func(r rune) bool { return r < 33 || r > 126 }) == -1 {
			return value, nil
		}
		return "", errors.New("请输入有效的邮箱地址")
	default:
		return "", errors.New("未知联系方式")
	}
}

func (s *UserService) SendMobileCode(ctx context.Context, mobile, purpose, ip string) error {
	mobile, err := normalizeContact(ContactMobile, mobile)
	if err != nil {
		return err
	}
	switch purpose {
	case "", "login":
		purpose = "login"
	case "reset":
		if _, err := contactSender(ContactMobile); err != nil {
			return err
		}
		var user model.SysUser
		err := global.DB.WithContext(ctx).Select("id").Where("verified_mobile = ? AND status = 1", mobile).First(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return errors.New("暂时无法发送验证码")
		}
	default:
		return errors.New("无效的验证码用途")
	}
	return sendContactCode(ctx, purpose, ContactMobile, mobile, ip, 0)
}

func (s *UserService) SendBindingCode(ctx context.Context, userID int64, kind, target, ip string) error {
	target, err := normalizeContact(kind, target)
	if err != nil {
		return err
	}
	return sendContactCode(ctx, "bind", kind, target, ip, userID)
}

func (s *UserService) BindContact(ctx context.Context, userID int64, kind, target, code string) error {
	target, err := normalizeContact(kind, target)
	if err != nil {
		return err
	}
	if err := consumeContactCode(ctx, "bind", kind, target, userID, code); err != nil {
		return err
	}
	return saveVerifiedContact(global.DB.WithContext(ctx), userID, kind, target)
}

func saveVerifiedContact(db *gorm.DB, userID int64, kind, target string) error {
	column := "verified_mobile"
	if kind == ContactEmail {
		column = "verified_email"
	}
	result := db.Model(&model.SysUser{}).Where("id = ? AND status = 1", userID).Update(column, target)
	if isDuplicateKey(result.Error) {
		return errors.New("该联系方式已被其他账号绑定")
	}
	if result.Error != nil {
		return errors.New("绑定失败，请重试")
	}
	if result.RowsAffected == 0 {
		var current model.SysUser
		if err := db.Select("id", column).Where("id = ? AND status = 1 AND "+column+" = ?", userID, target).First(&current).Error; err != nil {
			return errors.New("账号不可用")
		}
	}
	return nil
}

func otpKey(purpose, kind, target string, userID int64) string {
	return fmt.Sprintf("community:otp:%s:%s:%d:%s", purpose, kind, userID, contactHash(target))
}

func contactHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func otpDigest(key, code string) string {
	mac := hmac.New(sha256.New, []byte(config.Conf.JWTSecret))
	_, _ = mac.Write([]byte(key + ":" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

var reserveContactCode = redis.NewScript(`
if redis.call('EXISTS',KEYS[1]) ~= 0 then return 0 end
local targetCount = tonumber(redis.call('GET',KEYS[2]) or '0')
local ipCount = tonumber(redis.call('GET',KEYS[3]) or '0')
if targetCount >= 12 or ipCount >= 12 then return 0 end
redis.call('SET',KEYS[1],'1','EX',60)
if redis.call('INCR',KEYS[2]) == 1 then redis.call('EXPIRE',KEYS[2],86400) end
if redis.call('INCR',KEYS[3]) == 1 then redis.call('EXPIRE',KEYS[3],600) end
return 1
`)

func sendContactCode(ctx context.Context, purpose, kind, target, ip string, userID int64) error {
	send, err := contactSender(kind)
	if err != nil {
		return err
	}
	targetKey := "community:otp:rate:" + kind + ":" + contactHash(target)
	ok, err := reserveContactCode.Run(ctx, global.RDB, []string{targetKey + ":minute", targetKey + ":day", "community:otp:ip:" + contactHash(ip)}).Int()
	if err != nil {
		return errors.New("验证码服务暂不可用")
	}
	if ok != 1 {
		return errors.New("验证码发送过于频繁，请稍后再试")
	}

	number, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return errors.New("验证码生成失败")
	}
	code := fmt.Sprintf("%06d", number)
	if err := send(ctx, target, code, purpose); err != nil {
		return err
	}

	key := otpKey(purpose, kind, target, userID)
	_, err = global.RDB.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key, "digest", otpDigest(key, code), "attempts", 0)
		p.Expire(ctx, key, codeTTL)
		return nil
	})
	if err != nil {
		return errors.New("验证码保存失败，请稍后重试")
	}
	return nil
}

var verifyContactCode = redis.NewScript(`
local expected = redis.call('HGET', KEYS[1], 'digest')
if not expected then return 0 end
if expected == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
if redis.call('HINCRBY', KEYS[1], 'attempts', 1) >= 5 then
  redis.call('DEL', KEYS[1])
end
return 0
`)

func consumeContactCode(ctx context.Context, purpose, kind, target string, userID int64, code string) error {
	code = strings.TrimSpace(code)
	if !otpPattern.MatchString(code) {
		return errors.New("请输入 6 位验证码")
	}
	key := otpKey(purpose, kind, target, userID)
	ok, err := verifyContactCode.Run(ctx, global.RDB, []string{key}, otpDigest(key, code)).Int()
	if err != nil {
		return errors.New("验证码服务暂不可用")
	}
	if ok != 1 {
		return errors.New("验证码错误或已失效")
	}
	return nil
}
