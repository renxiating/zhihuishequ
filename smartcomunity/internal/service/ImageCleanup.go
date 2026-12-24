package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"smartcommunity/internal/config"
	"smartcommunity/internal/global"
	"smartcommunity/internal/model"

	"github.com/minio/minio-go/v7"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func queueReplacedImage(tx *gorm.DB, oldReference, newReference, kind string) (string, error) {
	key := managedImageKey(oldReference)
	if oldReference == newReference || !strings.HasPrefix(key, kind+"/") {
		return "", nil
	}
	job := model.ImageDeletion{ObjectKey: key, RetryAt: time.Now()}
	return key, tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&job).Error
}

// checkImageAssignment prevents saving a managed image that is being removed or is already gone.
func checkImageAssignment(tx *gorm.DB, reference, kind string) error {
	key := managedImageKey(reference)
	if key == "" {
		return nil
	}
	if !(strings.HasPrefix(key, kind+"/") || strings.HasPrefix(key, ImageCommon+"/")) || !storageConfigured() {
		return errors.New("无效的图片")
	}
	var pending model.ImageDeletion
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("object_key = ?", key).Find(&pending).Error; err != nil {
		return err
	}
	if pending.ObjectKey != "" {
		return errors.New("该图片已被替换")
	}
	ctx, cancel := context.WithTimeout(tx.Statement.Context, 4*time.Second)
	defer cancel()
	if _, err := global.MinioClient.StatObject(ctx, config.Conf.MinIO.Bucket, key, minio.StatObjectOptions{}); err != nil {
		return errors.New("图片不可用，请重新上传")
	}
	return nil
}

func scheduleImageRetry(key string) {
	job := model.ImageDeletion{ObjectKey: key, RetryAt: time.Now().Add(time.Minute)}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := global.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&job).Error; err != nil {
		log.Printf("could not record an image cleanup retry: %v", err)
	}
}

func processImageDeletion(key string) {
	if key == "" || !storageConfigured() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var row model.ImageDeletion
	err := global.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("object_key = ?", key).Find(&row).Error; err != nil || row.ObjectKey == "" {
			return err
		}

		// A shared avatar or product image must remain available to other records.
		var references int64
		switch {
		case strings.HasPrefix(key, ImageAvatar+"/"):
			if err := tx.Model(&model.SysUser{}).Where("avatar = ?", mediaPath+key).Count(&references).Error; err != nil {
				return err
			}
		case strings.HasPrefix(key, ImageEnrollment+"/"):
			if err := tx.Model(&model.SysUser{}).Where("face_image_url = ?", mediaPath+key).Count(&references).Error; err != nil {
				return err
			}
		case strings.HasPrefix(key, ImageProduct+"/"):
			if err := tx.Model(&model.Product{}).Where("image_url = ?", mediaPath+key).Count(&references).Error; err != nil {
				return err
			}
		}
		if references == 0 {
			if err := removeStoredImage(ctx, key); err != nil {
				return err
			}
		}
		return tx.Delete(&row).Error
	})
	if err != nil {
		retryCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if dbErr := global.DB.WithContext(retryCtx).Model(&model.ImageDeletion{}).
			Where("object_key = ?", key).Update("retry_at", time.Now().Add(time.Minute)).Error; dbErr != nil {
			log.Printf("could not update image cleanup retry: %v", dbErr)
		}
		log.Printf("image cleanup will retry: %v", err)
	}
}

func StartImageCleanup(ctx context.Context) {
	if !storageConfigured() {
		return
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			var jobs []model.ImageDeletion
			err := global.DB.WithContext(ctx).Where("retry_at <= ?", time.Now()).
				Order("retry_at").Limit(30).Find(&jobs).Error
			if err != nil && ctx.Err() == nil {
				log.Printf("could not read image cleanup queue: %v", err)
			}
			for _, job := range jobs {
				if ctx.Err() != nil {
					return
				}
				processImageDeletion(job.ObjectKey)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
