package controller

import (
	"net/http"
	"smartcommunity/internal/iot"
	"smartcommunity/pkg/response"
	"time"

	"github.com/gin-gonic/gin"
)

func IoTDashboard(receiver *iot.Receiver) gin.HandlerFunc {
	return func(c *gin.Context) {
		kind, device := c.DefaultQuery("kind", "environment"), c.Query("device")
		if _, ok := iot.Find(kind); !ok || (device != "" && !iot.DeviceID.MatchString(device)) {
			response.Fail(c, "设备类型或编号无效")
			return
		}
		data, err := receiver.Dashboard(c.Request.Context(), kind, device, c.Query("scope") == "group")
		if err != nil {
			response.FailWithCode(c, 500, "查询设备数据失败")
			return
		}
		response.Success(c, data)
	}
}

// The stream only invalidates cached data. Each refresh goes through JWT and role checks.
func IoTStream(r *iot.Receiver) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-store")
		c.Header("X-Accel-Buffering", "no")
		timeout := time.NewTimer(4 * time.Minute)
		defer timeout.Stop()
		ping := time.NewTicker(15 * time.Second)
		defer ping.Stop()
		send := func(s string) { c.Writer.WriteString(s); c.Writer.Flush() }
		changed := r.Changes()
		send("data: refresh\n\n")
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case <-timeout.C:
				return
			case <-changed:
				changed = r.Changes()
				send("data: refresh\n\n")
			case <-ping.C:
				send(": ping\n\n")
			}
		}
	}
}
func IoTUpdate(r *iot.Receiver) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		var req struct {
			Action string     `json:"action"`
			ID     uint64     `json:"id"`
			Note   string     `json:"note"`
			Node   iot.Device `json:"node"`
		}
		if c.ShouldBindJSON(&req) != nil {
			response.Fail(c, "参数错误")
			return
		}
		var err error
		if req.Action == "locate" {
			err = r.Locate(c.Request.Context(), req.Node)
		} else {
			err = r.Handle(c.Request.Context(), req.ID, req.Action, req.Note, c.GetInt64("userID"))
		}
		if err != nil {
			response.Fail(c, err.Error())
			return
		}
		response.Success(c, true)
	}
}
