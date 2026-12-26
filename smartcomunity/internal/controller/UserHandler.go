package controller

import (
	"log"
	"strings"

	"smartcommunity/internal/service"
	"smartcommunity/pkg/response"

	"github.com/gin-gonic/gin"
)

type UserHandler struct {
	Service service.UserService
}

// Register creates a password account without reserving contact details.
func (h *UserHandler) Register(c *gin.Context) {
	var req struct {
		Account  string `json:"account"`
		Username string `json:"username"`
		Password string `json:"password"`
		RealName string `json:"real_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if strings.TrimSpace(req.Account) == "" {
		req.Account = req.Username
	}
	user, err := h.Service.Register(req.Account, req.RealName, req.Password)
	if err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, gin.H{"uid": user.ID, "account": user.Account})
}

// SendCode 发送验证码
func (h *UserHandler) SendCode(c *gin.Context) {
	var req struct {
		Mobile  string `json:"mobile"`
		Purpose string `json:"purpose"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if err := h.Service.SendMobileCode(c.Request.Context(), req.Mobile, req.Purpose, c.ClientIP()); err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, nil)
}

// LoginCode verifies the phone code and creates an account for a new binding.
func (h *UserHandler) LoginCode(c *gin.Context) {
	var req struct {
		Mobile string `json:"mobile"`
		Code   string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	token, user, created, err := h.Service.LoginByCode(c.Request.Context(), req.Mobile, req.Code)
	if err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, gin.H{"token": token, "user_info": user, "created": created})
}

// Login handles password login and the legacy phone alias.
func (h *UserHandler) Login(c *gin.Context) {
	var req struct {
		Account  string `json:"account"`
		Mobile   string `json:"mobile"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if strings.TrimSpace(req.Account) == "" {
		req.Account = req.Mobile
	}
	token, user, err := h.Service.Login(req.Account, req.Password)
	if err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, gin.H{"token": token, "user_info": user})
}

// Logout 处理退出登录请求（仅注销当前端 Token，不影响其他已登录端）
func (h *UserHandler) Logout(c *gin.Context) {
	userID, exists := c.Get("userID")
	if !exists {
		response.Success(c, nil)
		return
	}

	token, _ := c.Get("token")
	tokenStr, _ := token.(string)
	if err := h.Service.LogoutSession(c.Request.Context(), userID.(int64), tokenStr); err != nil {
		// 即使 Redis 删除失败，也返回成功以确保前端能清除本地状态。
		log.Printf("logout session failed for user %d: %v", userID.(int64), err)
	}

	response.Success(c, nil)
}

// Update 修改资料
func (h *UserHandler) Update(c *gin.Context) {
	userID, _ := c.Get("userID")
	// 使用 map 接收，支持部分更新
	var req map[string]interface{}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}

	// 过滤允许更新的字段，防止恶意更新余额等
	allowed := []string{"avatar", "real_name", "gender", "age", "username"}
	updates := make(map[string]interface{})
	for _, field := range allowed {
		if val, ok := req[field]; ok {
			updates[field] = val
		}
	}

	if err := h.Service.UpdateInfo(userID.(int64), updates); err != nil {
		response.Fail(c, "修改失败: "+err.Error())
		return
	}
	response.Success(c, nil)
}

// ChangePassword 修改密码
func (h *UserHandler) ChangePassword(c *gin.Context) {
	userID, _ := c.Get("userID")
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if err := h.Service.ChangePassword(userID.(int64), req.OldPassword, req.NewPassword); err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, nil)
}

// ForgetPassword 忘记密码
func (h *UserHandler) ForgetPassword(c *gin.Context) {
	var req struct {
		Mobile      string `json:"mobile"`
		Code        string `json:"code"` // 验证码
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if err := h.Service.ResetPassword(c.Request.Context(), req.Mobile, req.Code, req.NewPassword); err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, nil)
}

type contactBindingRequest struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Code   string `json:"code"`
}

func (h *UserHandler) SendBindingCode(c *gin.Context) {
	var req contactBindingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if err := h.Service.SendBindingCode(c.Request.Context(), c.GetInt64("userID"), req.Kind, req.Target, c.ClientIP()); err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, nil)
}

func (h *UserHandler) BindContact(c *gin.Context) {
	var req contactBindingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Fail(c, "参数错误")
		return
	}
	if err := h.Service.BindContact(c.Request.Context(), c.GetInt64("userID"), req.Kind, req.Target, req.Code); err != nil {
		response.Fail(c, err.Error())
		return
	}
	response.Success(c, nil)
}

// Info 获取个人信息
func (h *UserHandler) Info(c *gin.Context) {
	userID, _ := c.Get("userID")
	user, err := h.Service.GetInfo(userID.(int64))
	if err != nil {
		response.Fail(c, "获取失败")
		return
	}
	response.Success(c, user)
}

// RegisterFace stores an enrollment photo privately for future comparisons.
func (h *UserHandler) RegisterFace(c *gin.Context) {
	uid := c.GetInt64("userID")
	file, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, "face image file is required")
		return
	}

	storage := service.StorageService{}
	faceImageURL, _, err := storage.UploadMultipartFile(c.Request.Context(), file, service.ImageEnrollment, uid)
	if err != nil {
		response.Fail(c, "face image upload failed: "+err.Error())
		return
	}
	if err := h.Service.RegisterFace(uid, faceImageURL); err != nil {
		storage.DiscardFailedEnrollment(uid, faceImageURL)
		response.Fail(c, "face register failed: "+err.Error())
		return
	}

	response.Success(c, gin.H{
		"face_registered": true,
		"face_image_url":  faceImageURL,
	})
}
