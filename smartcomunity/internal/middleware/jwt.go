package middleware

import (
	"smartcommunity/internal/service"
	"smartcommunity/pkg/response"
	"smartcommunity/pkg/utils"
	"strings"

	"github.com/gin-gonic/gin"
)

func JWTAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 获取 Header 中的 Authorization
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			response.FailWithCode(c, 401, "请先登录")
			c.Abort()
			return
		}

		// 2. 格式校验 ("Bearer <token>")
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			response.FailWithCode(c, 401, "Token格式错误")
			c.Abort()
			return
		}

		// 3. 解析 Token
		token := parts[1]
		claims, err := utils.ParseToken(token)
		if err != nil {
			response.FailWithCode(c, 401, "Token无效或已过期")
			c.Abort()
			return
		}

		// 4. 校验该 Token 是否在当前账号的有效多端会话集合中
		valid, err := service.ValidateUserSession(c.Request.Context(), claims.UserID, token)
		if err != nil || !valid {
			response.FailWithCode(c, 401, "登录已失效，请重新登录")
			c.Abort()
			return
		}

		// 5. 写入上下文，供后续 Handler（含单端退出登录）使用
		c.Set("userID", claims.UserID)
		c.Set("role", claims.Role)
		c.Set("token", token)
		c.Next()
	}
}
