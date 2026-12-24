package controller

import (
	"net/http"
	"strings"

	"smartcommunity/internal/service"
	"smartcommunity/pkg/response"

	"github.com/gin-gonic/gin"
)

type UploadHandler struct {
	Service service.StorageService
}

func (h *UploadHandler) UploadFile(c *gin.Context) {
	userID := c.GetInt64("userID")
	file, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, "please select a file")
		return
	}

	var kind string
	switch c.PostForm("purpose") {
	case "":
		kind = service.ImageCommon
	case "avatar":
		kind = service.ImageAvatar
	case "product":
		role := c.GetString("role")
		if role != "admin" && role != "store" {
			response.FailWithCode(c, 403, "无权限上传商品图片")
			return
		}
		kind = service.ImageProduct
	case "face-pay":
		kind = service.ImageCapture
	default:
		response.Fail(c, "unknown image purpose")
		return
	}

	url, key, err := h.Service.UploadMultipartFile(c.Request.Context(), file, kind, userID)
	if err != nil {
		response.Fail(c, "upload failed: "+err.Error())
		return
	}
	response.Success(c, gin.H{"url": url, "key": key})
}

func (h *UploadHandler) PublicImage(c *gin.Context) {
	key := strings.TrimPrefix(c.Param("key"), "/")
	image, size, contentType, err := h.Service.OpenPublicImage(c.Request.Context(), key)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer image.Close()
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-cache")
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Type", contentType)
		c.Status(http.StatusOK)
		return
	}
	c.DataFromReader(http.StatusOK, size, contentType, image, nil)
}
