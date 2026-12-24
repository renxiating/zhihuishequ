package service

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"time"
)

const verificationEmailSubject = "智享生活邮箱验证码"

//go:embed verification_email.html
var verificationEmailHTML string

var verificationEmailTemplate = template.Must(template.New("verification-email").Parse(verificationEmailHTML))

func verificationEmail(code string) (emailContent, error) {
	if !otpPattern.MatchString(code) {
		return emailContent{}, errors.New("invalid email verification code")
	}
	data := struct {
		Code    string
		Minutes int
	}{code, int(codeTTL / time.Minute)}
	return emailContent{
		subject: verificationEmailSubject,
		plain:   fmt.Sprintf("智享生活 · 邮箱绑定\r\n\r\n验证码：%s\r\n\r\n请在 %d 分钟内于个人中心填写验证码。如果您没有申请绑定邮箱，请忽略这封邮件。\r\n", data.Code, data.Minutes),
		html:    func(w io.Writer) error { return verificationEmailTemplate.Execute(w, data) },
	}, nil
}
