package iot

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
	"os"
	"regexp"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/spf13/viper"
)

type Config struct {
	Broker   string
	Prefix   string
	ClientID string
	Username string
	Password string
	TLS      *tls.Config
}

func Load() (Config, error) {
	return loadConfig(false)
}

func loadConfig(demo bool) (Config, error) {
	v := viper.New()
	v.SetDefault("prefix", "community/sim")
	v.SetDefault("client_id", "smartcommunity")
	if demo {
		v.SetEnvPrefix("COMMUNITY_IOT_DEMO")
		v.SetDefault("prefix", "xiatiao/demo")
		v.SetDefault("client_id", "xiatiao-demo")
	} else {
		v.SetConfigFile("config/mqtt.local.yaml")
		v.SetEnvPrefix("MQTT")
		if err := v.ReadInConfig(); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Config{}, errors.New("无法读取 config/mqtt.local.yaml")
		}
	}
	v.AutomaticEnv()
	cfg := Config{Broker: v.GetString("broker"), Prefix: v.GetString("prefix"), ClientID: v.GetString("client_id"), Username: v.GetString("username"), Password: v.GetString("password")}
	if cfg.Broker == "" {
		return cfg, nil
	}
	u, err := url.Parse(cfg.Broker)
	if err != nil || (u.Scheme != "tcp" && u.Scheme != "ssl") || u.Hostname() == "" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return Config{}, errors.New("MQTT 地址应为 tcp://主机:端口 或 ssl://主机:端口")
	}
	if !regexp.MustCompile("^[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*$").MatchString(cfg.Prefix) || !DeviceID.MatchString(cfg.ClientID) {
		return Config{}, errors.New("MQTT 主题前缀或客户端编号无效")
	}
	if u.Scheme == "ssl" {
		cfg.TLS = &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12}
		if file := v.GetString("ca_file"); file != "" {
			pem, err := os.ReadFile(file)
			roots := x509.NewCertPool()
			if err != nil || !roots.AppendCertsFromPEM(pem) {
				return Config{}, errors.New("MQTT CA 证书无法读取或解析")
			}
			cfg.TLS.RootCAs = roots
		}
	}
	return cfg, nil
}

func (c Config) Options(suffix string) *mqtt.ClientOptions {
	return mqtt.NewClientOptions().AddBroker(c.Broker).SetTLSConfig(c.TLS).SetClientID(c.ClientID + "-" + suffix).
		SetUsername(c.Username).SetPassword(c.Password).SetConnectTimeout(5 * time.Second).
		SetConnectRetry(true).SetConnectRetryInterval(5 * time.Second).SetAutoReconnect(true).
		SetMaxReconnectInterval(30 * time.Second).SetWriteTimeout(5 * time.Second)
}
