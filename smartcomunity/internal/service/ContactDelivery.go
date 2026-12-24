package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type verificationSender func(ctx context.Context, target, code, purpose string) error

func contactSender(kind string) (verificationSender, error) {
	if kind == ContactMobile {
		endpoint := strings.TrimSpace(os.Getenv("COMMUNITY_SMS_URL"))
		if endpoint == "" {
			return nil, errors.New("短信服务未配置")
		}
		gateway := contactHTTPGateway{endpoint, strings.TrimSpace(os.Getenv("COMMUNITY_SMS_TOKEN"))}
		return gateway.send, nil
	}
	if endpoint := strings.TrimSpace(os.Getenv("COMMUNITY_EMAIL_URL")); endpoint != "" {
		gateway := contactHTTPGateway{endpoint, strings.TrimSpace(os.Getenv("COMMUNITY_EMAIL_TOKEN"))}
		return gateway.send, nil
	}
	return newSMTPVerificationSender()
}

type contactHTTPGateway struct {
	endpoint string
	token    string
}

func (g contactHTTPGateway) send(ctx context.Context, target, code, purpose string) error {
	endpoint, err := url.Parse(g.endpoint)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		return errors.New("验证码网关地址无效")
	}
	isSpug := strings.EqualFold(endpoint.Hostname(), "push.spug.cc")
	payload := map[string]string{"targets": target, "code": code, "purpose": purpose}
	if isSpug {
		delete(payload, "purpose")
		if strings.HasPrefix(endpoint.Path, "/sms/") {
			delete(payload, "targets")
			payload["to"] = target
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("验证码生成失败")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("验证码网关地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	client := &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("验证码发送失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("验证码网关发送失败")
	}
	if isSpug {
		var result struct {
			Code int `json:"code"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil || result.Code != 200 {
			return errors.New("短信服务商拒绝发送验证码")
		}
	}
	return nil
}

type smtpVerificationSender struct {
	host, port         string
	username, password string
	from, fromName     string
}

func newSMTPVerificationSender() (verificationSender, error) {
	sender := smtpVerificationSender{
		host:     strings.TrimSpace(os.Getenv("COMMUNITY_SMTP_HOST")),
		port:     strings.TrimSpace(os.Getenv("COMMUNITY_SMTP_PORT")),
		username: strings.TrimSpace(os.Getenv("COMMUNITY_SMTP_USERNAME")),
		password: os.Getenv("COMMUNITY_SMTP_PASSWORD"),
		from:     strings.TrimSpace(os.Getenv("COMMUNITY_SMTP_FROM_ADDRESS")),
		fromName: strings.TrimSpace(os.Getenv("COMMUNITY_SMTP_FROM_NAME")),
	}
	port, portErr := strconv.Atoi(sender.port)
	_, fromErr := normalizeContact(ContactEmail, sender.from)
	if sender.host == "" || portErr != nil || port < 1 || port > 65535 ||
		sender.username == "" || sender.password == "" || fromErr != nil {
		return nil, errors.New("邮件服务未配置")
	}
	return sender.send, nil
}

func (s smtpVerificationSender) send(ctx context.Context, target, code, _ string) error {
	if err := s.deliver(ctx, target, code); err != nil {
		return errors.New("邮件验证码发送失败")
	}
	return nil
}

func (s smtpVerificationSender) deliver(ctx context.Context, target, code string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	address := net.JoinHostPort(s.host, s.port)
	tlsConfig := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{}
	var conn net.Conn
	var err error
	if s.port == "465" {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return err
	}
	defer client.Close()
	if s.port != "465" {
		if err := client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if err := client.Auth(smtp.PlainAuth("", s.username, s.password, s.host)); err != nil {
		return err
	}
	if err := client.Mail(s.from); err != nil {
		return err
	}
	if err := client.Rcpt(target); err != nil {
		return err
	}
	message, err := client.Data()
	if err != nil {
		return err
	}
	from := mail.Address{Name: s.fromName, Address: s.from}
	to := mail.Address{Address: target}
	if _, err := fmt.Fprintf(message, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n",
		from.String(), to.String(), mime.QEncoding.Encode("UTF-8", "智享生活邮箱验证码")); err != nil {
		return err
	}
	content := quotedprintable.NewWriter(message)
	if _, err := fmt.Fprintf(content, "您的智享生活验证码为 %s，5 分钟内有效。\r\n", code); err != nil {
		return err
	}
	if err := content.Close(); err != nil {
		return err
	}
	if err := message.Close(); err != nil {
		return err
	}
	// Closing DATA successfully means the server has accepted the message.
	_ = client.Quit()
	return nil
}
