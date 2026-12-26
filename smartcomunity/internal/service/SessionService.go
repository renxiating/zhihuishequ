package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"smartcommunity/internal/global"

	"github.com/redis/go-redis/v9"
)

const (
	// MaxUserSessions limits concurrent active login tokens per account (e.g. Web, MiniProgram, App).
	MaxUserSessions = 3
	// UserSessionTTL is the lifetime of a newly issued login session in Redis.
	UserSessionTTL = 24 * time.Hour
)

// storeUserSessionScript atomically migrates any legacy single-token key, prunes expired entries,
// records the new token with a strictly increasing score for FIFO ordering, trims to maxSessions,
// and refreshes the key TTL.
var storeUserSessionScript = redis.NewScript(`
local sessionsKey = KEYS[1]
local legacyKey = KEYS[2]
local nowMs = tonumber(ARGV[1])
local expireAtMs = tonumber(ARGV[2])
local token = ARGV[3]
local maxSessions = tonumber(ARGV[4])
local ttlSeconds = tonumber(ARGV[5])

local legacyToken = redis.call('GET', legacyKey)
if legacyToken then
	local pttl = redis.call('PTTL', legacyKey)
	if pttl and pttl > 0 then
		redis.call('ZADD', sessionsKey, nowMs + pttl, legacyToken)
	end
	redis.call('DEL', legacyKey)
end

redis.call('ZREMRANGEBYSCORE', sessionsKey, '-inf', nowMs)

local last = redis.call('ZREVRANGE', sessionsKey, 0, 0, 'WITHSCORES')
local score = expireAtMs
if #last == 2 then
	local maxScore = tonumber(last[2])
	if score <= maxScore then
		score = maxScore + 1
	end
end

redis.call('ZADD', sessionsKey, score, token)

local count = redis.call('ZCARD', sessionsKey)
if count > maxSessions then
	redis.call('ZREMRANGEBYRANK', sessionsKey, 0, count - maxSessions - 1)
end

redis.call('EXPIRE', sessionsKey, ttlSeconds)
return redis.call('ZCARD', sessionsKey)
`)

// revokeUserSessionScript removes only the specified token from the active session set
// and cleans up the legacy single-token key if it matches the same token.
var revokeUserSessionScript = redis.NewScript(`
redis.call('ZREM', KEYS[1], ARGV[1])
if redis.call('GET', KEYS[2]) == ARGV[1] then
	redis.call('DEL', KEYS[2])
end
return 1
`)

func userSessionsKey(userID int64) string {
	return fmt.Sprintf("login:tokens:%d", userID)
}

func legacyUserSessionKey(userID int64) string {
	return fmt.Sprintf("login:token:%d", userID)
}

// StoreUserSession registers a login token for userID and enforces the MaxUserSessions FIFO cap.
func StoreUserSession(ctx context.Context, userID int64, token string, ttl time.Duration) error {
	if userID <= 0 || token == "" || ttl <= 0 {
		return errors.New("invalid session parameters")
	}
	now := time.Now()
	nowMs := now.UnixMilli()
	expireAtMs := now.Add(ttl).UnixMilli()
	ttlSeconds := int64(math.Ceil(ttl.Seconds()))
	if ttlSeconds < 1 {
		ttlSeconds = 1
	}

	return storeUserSessionScript.Run(
		ctx,
		global.RDB,
		[]string{userSessionsKey(userID), legacyUserSessionKey(userID)},
		nowMs,
		expireAtMs,
		token,
		MaxUserSessions,
		ttlSeconds,
	).Err()
}

// ValidateUserSession reports whether token is an active, unexpired session for userID.
func ValidateUserSession(ctx context.Context, userID int64, token string) (bool, error) {
	if userID <= 0 || token == "" {
		return false, nil
	}

	sessionsKey := userSessionsKey(userID)
	score, err := global.RDB.ZScore(ctx, sessionsKey, token).Result()
	if err == nil {
		if int64(score) > time.Now().UnixMilli() {
			return true, nil
		}
		// Best-effort cleanup of an expired member.
		_ = global.RDB.ZRem(ctx, sessionsKey, token).Err()
		return false, nil
	}
	if !errors.Is(err, redis.Nil) {
		return false, err
	}

	// Backward compatibility for sessions stored before multi-device support or written directly in legacy format.
	cached, err := global.RDB.Get(ctx, legacyUserSessionKey(userID)).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return cached == token, nil
}

// RevokeUserSession logs out only the specified token for userID without affecting other devices.
func RevokeUserSession(ctx context.Context, userID int64, token string) error {
	if userID <= 0 {
		return nil
	}
	if token == "" {
		return RevokeAllUserSessions(ctx, userID)
	}
	return revokeUserSessionScript.Run(
		ctx,
		global.RDB,
		[]string{userSessionsKey(userID), legacyUserSessionKey(userID)},
		token,
	).Err()
}

// RevokeAllUserSessions invalidates every active session for userID (e.g. after password change/reset).
func RevokeAllUserSessions(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return nil
	}
	return global.RDB.Del(ctx, userSessionsKey(userID), legacyUserSessionKey(userID)).Err()
}
