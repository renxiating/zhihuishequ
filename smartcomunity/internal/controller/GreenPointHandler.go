package controller

import (
	"errors"
	"strconv"

	"smartcommunity/internal/service"
	"smartcommunity/pkg/response"

	"github.com/gin-gonic/gin"
)

type GreenPointHandler struct {
	Service service.GreenPointService
}

func (h *GreenPointHandler) UploadGarbage(c *gin.Context) {
	userID, _ := c.Get("userID")
	file, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, "请先上传垃圾分类照片")
		return
	}

	result, err := h.Service.UploadGarbage(userID.(int64), file)
	if err != nil {
		if errors.Is(err, service.ErrGarbageRecognitionUnavailable) {
			response.Fail(c, service.ErrGarbageRecognitionUnavailable.Error())
			return
		}
		response.Fail(c, err.Error())
		return
	}

	response.Success(c, result)
}

func (h *GreenPointHandler) Leaderboard(c *gin.Context) {
	limit, _ := strconv.ParseInt(c.DefaultQuery("limit", "10"), 10, 64)
	list, err := h.Service.GetLeaderboard(limit)
	if err != nil {
		response.Fail(c, "failed to fetch leaderboard")
		return
	}

	response.Success(c, gin.H{"list": list})
}
