package main

import (
	"context"
	"log"
	"os"
	"smartcommunity/internal/config"
	"smartcommunity/internal/global"
	"smartcommunity/internal/iot"
	"smartcommunity/internal/middleware"
	"smartcommunity/internal/model"
	"smartcommunity/internal/router"
	"smartcommunity/internal/service"

	"github.com/gin-gonic/gin"
)

func main() {
	env := os.Getenv("APP_ENV")
	if env == "" {
		env = "dev"
	}
	config.Init(env)

	global.InitDB(config.Conf.DB.DSN)
	global.InitRedis(config.Conf.Redis.Addr, config.Conf.Redis.Password)
	global.InitMinio(config.Conf.MinIO)

	if err := global.DB.AutoMigrate(
		&model.ImageDeletion{},
		&model.PaymentEmail{},
		&model.SysUser{},
		&model.SysRole{},
		&model.SysMenu{},
		&model.SysUserRole{},
		&model.SysRoleMenu{},
		&model.Product{},
		&model.ProductCategory{},
		&model.HotProduct{},
		&model.Promotion{},
		&model.Store{},
		&model.StoreProduct{},
		&model.Cart{},
		&model.Order{},
		&model.OrderItem{},
		&model.Notice{},
		&model.NoticeRead{},
		&model.Repair{},
		&model.Visitor{},
		&model.Parking{},
		&model.PropertyFee{},
		&model.Favorite{},
		&model.ProductComment{},
		&model.SysTransaction{},
		&model.GreenPointRecord{},
		&model.AIReport{},
		&model.ChatMessage{},
		&model.CommunityMessage{},
	); err != nil {
		log.Fatalf("database migration failed: %v", err)
	}

	if err := service.BackfillLegacyAccounts(global.DB); err != nil {
		log.Fatalf("account migration failed: %v", err)
	}
	service.StartImageCleanup(context.Background())
	service.StartPaymentEmails(context.Background())

	if os.Getenv("COMMUNITY_LOCAL_ONLY") != "1" {
		service.StartAIReportDailyScheduler()
	}

	r := gin.Default()
	r.Use(middleware.CORS())

	router.InitRouter(r, iot.Start(global.DB, os.Getenv("COMMUNITY_IOT_DEMO_DSN")))

	port := config.Conf.Server.Port
	if port == "" {
		port = "8080"
	}
	if err := r.Run(config.Conf.Server.Host + ":" + port); err != nil {
		log.Fatalf("HTTP service failed: %v", err)
	}
}
