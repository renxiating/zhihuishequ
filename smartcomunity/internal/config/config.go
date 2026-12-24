package config

import (
	"log"
	"os"
	"strings"

	"github.com/spf13/viper"
)

var Conf *Config

type Config struct {
	JWTSecret string `mapstructure:"-"`

	Server   ServerConfig   `mapstructure:"server"`
	DB       DBConfig       `mapstructure:"db"`
	Redis    RedisConfig    `mapstructure:"redis"`
	MinIO    MinIOConfig    `mapstructure:"minio"`
	AI       AIConfig       `mapstructure:"ai"`
	FaceBody FaceBodyConfig `mapstructure:"facebody"`
}

type ServerConfig struct {
	Host string `mapstructure:"host"`
	Port string `mapstructure:"port"`
}

type DBConfig struct {
	DSN string `mapstructure:"dsn"`
}

type RedisConfig struct {
	Password string `mapstructure:"password"`
	Addr     string `mapstructure:"addr"`
}

type MinIOConfig struct {
	SkipBucketCheck bool   `mapstructure:"skip_bucket_check"`
	Endpoint        string `mapstructure:"endpoint"`
	AccessKey       string `mapstructure:"access_key"`
	SecretKey       string `mapstructure:"secret_key"`
	Bucket          string `mapstructure:"bucket"`
	UseSSL          bool   `mapstructure:"use_ssl"`
}

type AIConfig struct {
	APIKey         string `mapstructure:"api_key"`
	BaseURL        string `mapstructure:"base_url"`
	Model          string `mapstructure:"model"`
	ReportModel    string `mapstructure:"report_model"`
	GarbageModel   string `mapstructure:"garbage_model"`
	EnableThinking *bool  `mapstructure:"enable_thinking"`
}

type FaceBodyConfig struct {
	AccessKeyID     string `mapstructure:"access_key_id"`
	AccessKeySecret string `mapstructure:"access_key_secret"`
	Endpoint        string `mapstructure:"endpoint"`
}

func Init(env string) {
	fileName := "dev"
	if env != "" {
		fileName = env
	}

	viper.SetConfigName(fileName)
	viper.SetConfigType("yaml")
	viper.AddConfigPath("./config")
	for key, variable := range map[string]string{
		"redis.addr":              "COMMUNITY_REDIS_ADDR",
		"redis.password":          "COMMUNITY_REDIS_PASSWORD",
		"minio.endpoint":          "COMMUNITY_MINIO_ENDPOINT",
		"minio.bucket":            "COMMUNITY_MINIO_BUCKET",
		"minio.access_key":        "COMMUNITY_MINIO_ACCESS_KEY",
		"minio.secret_key":        "COMMUNITY_MINIO_SECRET_KEY",
		"minio.use_ssl":           "COMMUNITY_MINIO_USE_SSL",
		"ai.api_key":              "COMMUNITY_AI_API_KEY",
		"ai.model":                "COMMUNITY_AI_MODEL",
		"ai.report_model":         "COMMUNITY_AI_REPORT_MODEL",
		"ai.enable_thinking":      "COMMUNITY_AI_ENABLE_THINKING",
		"ai.garbage_model":        "COMMUNITY_AI_VISION_MODEL",
		"ai.base_url":             "COMMUNITY_AI_BASE_URL",
		"db.dsn":                  "COMMUNITY_DB_DSN",
		"server.host":             "COMMUNITY_SERVER_HOST",
		"server.port":             "COMMUNITY_SERVER_PORT",
		"minio.skip_bucket_check": "COMMUNITY_SKIP_BUCKET_CHECK",
	} {
		if err := viper.BindEnv(key, variable); err != nil {
			log.Fatalf("failed to bind %s: %v", key, err)
		}
	}

	if err := viper.ReadInConfig(); err != nil {
		log.Fatalf("failed to read config file: %v", err)
	}
	if err := viper.Unmarshal(&Conf); err != nil {
		log.Fatalf("failed to unmarshal config: %v", err)
	}

	Conf.JWTSecret = strings.TrimSpace(os.Getenv("COMMUNITY_JWT_SECRET"))
	if len(Conf.JWTSecret) < 32 {
		log.Fatal("COMMUNITY_JWT_SECRET must contain at least 32 bytes")
	}
	if strings.TrimSpace(Conf.DB.DSN) == "" {
		log.Fatal("set COMMUNITY_DB_DSN or db.dsn in the local configuration")
	}
	log.Println("config loaded successfully")
}
