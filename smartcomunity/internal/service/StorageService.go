package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"smartcommunity/internal/config"
	"smartcommunity/internal/global"

	"github.com/minio/minio-go/v7"
)

const (
	ImageAvatar     = "avatars"
	ImageProduct    = "products"
	ImageEnrollment = "face-enrollment"
	ImageCapture    = "temp/face-pay"
	ImageCommon     = "common"
	mediaPath       = "/api/v1/media/"
	maxUploadBytes  = 8 << 20
)

var imageKeyPattern = regexp.MustCompile(`^(?:avatars|products|face-enrollment|temp/face-pay|common)/[1-9][0-9]{0,18}/[A-Z2-7]{26}\.(?:jpg|png|gif|webp)$`)

var imageExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

type StorageService struct{}

func storageConfigured() bool {
	return global.MinioClient != nil && config.Conf.MinIO.AccessKey != "" && config.Conf.MinIO.SecretKey != ""
}

func managedImageKey(reference string) string {
	key, ok := strings.CutPrefix(reference, mediaPath)
	if !ok || !imageKeyPattern.MatchString(key) {
		return ""
	}
	return key
}

func ownsImage(reference, kind string, userID int64) bool {
	return strings.HasPrefix(managedImageKey(reference), fmt.Sprintf("%s/%d/", kind, userID))
}

// ReadImageUpload accepts bounded, browser-safe raster images regardless of the submitted filename.
func ReadImageUpload(header *multipart.FileHeader) ([]byte, string, error) {
	if header.Size <= 0 || header.Size > maxUploadBytes {
		return nil, "", errors.New("图片大小须在 1 字节到 8 MB 之间")
	}
	file, err := header.Open()
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) == 0 || len(raw) > maxUploadBytes {
		return nil, "", errors.New("图片大小须在 1 字节到 8 MB 之间")
	}
	contentType := http.DetectContentType(raw)
	if imageExtensions[contentType] == "" {
		return nil, "", errors.New("请选择 JPEG、PNG、GIF 或 WebP 图片")
	}
	return raw, contentType, nil
}

func (StorageService) UploadMultipartFile(ctx context.Context, header *multipart.FileHeader, kind string, userID int64) (string, string, error) {
	if !storageConfigured() {
		return "", "", errors.New("对象存储未配置")
	}
	raw, contentType, err := ReadImageUpload(header)
	if err != nil {
		return "", "", err
	}

	key := fmt.Sprintf("%s/%d/%s%s", kind, userID, rand.Text(), imageExtensions[contentType])
	if !imageKeyPattern.MatchString(key) {
		return "", "", errors.New("invalid image location")
	}
	if _, err := global.MinioClient.PutObject(ctx, config.Conf.MinIO.Bucket, key, bytes.NewReader(raw), int64(len(raw)), minio.PutObjectOptions{ContentType: contentType}); err != nil {
		return "", "", err
	}
	return mediaPath + key, key, nil
}

func (StorageService) OpenPublicImage(ctx context.Context, key string) (*minio.Object, int64, string, error) {
	if !storageConfigured() || !imageKeyPattern.MatchString(key) ||
		!(strings.HasPrefix(key, ImageAvatar+"/") || strings.HasPrefix(key, ImageProduct+"/") || strings.HasPrefix(key, ImageCommon+"/")) {
		return nil, 0, "", errors.New("image not found")
	}
	object, err := global.MinioClient.GetObject(ctx, config.Conf.MinIO.Bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, 0, "", err
	}
	info, err := object.Stat()
	if err != nil {
		object.Close()
		return nil, 0, "", err
	}
	return object, info.Size, mime.TypeByExtension(path.Ext(key)), nil
}

func readStoredImage(ctx context.Context, key string) ([]byte, error) {
	if !storageConfigured() || !imageKeyPattern.MatchString(key) {
		return nil, errors.New("image not found")
	}
	object, err := global.MinioClient.GetObject(ctx, config.Conf.MinIO.Bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer object.Close()
	raw, err := io.ReadAll(io.LimitReader(object, maxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > maxUploadBytes {
		return nil, errors.New("invalid image size")
	}
	return raw, nil
}

func removeStoredImage(ctx context.Context, key string) error {
	if !storageConfigured() || !imageKeyPattern.MatchString(key) {
		return errors.New("invalid storage image")
	}
	return global.MinioClient.RemoveObject(ctx, config.Conf.MinIO.Bucket, key, minio.RemoveObjectOptions{})
}

func (StorageService) DiscardPaymentCapture(userID int64, reference string) {
	if ownsImage(reference, ImageCapture, userID) {
		discardNewImage(managedImageKey(reference))
	}
}

func (StorageService) DiscardFailedEnrollment(userID int64, reference string) {
	if ownsImage(reference, ImageEnrollment, userID) {
		key := managedImageKey(reference)
		scheduleImageRetry(key)
		processImageDeletion(key)
	}
}

func discardNewImage(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := removeStoredImage(ctx, key); err != nil {
		log.Printf("image cleanup deferred: %v", err)
		scheduleImageRetry(key)
	}
}
