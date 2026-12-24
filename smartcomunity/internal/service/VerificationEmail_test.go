package service

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
)

func TestVerificationEmail(t *testing.T) {
	const code = "042013"
	from := mail.Address{Name: "智享生活", Address: "sender@example.test"}
	to := mail.Address{Address: "resident@example.test"}
	var wire bytes.Buffer
	content, err := verificationEmail(code)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeEmail(&wire, from, to, content); err != nil {
		t.Fatal(err)
	}
	email, err := mail.ReadMessage(&wire)
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(email.Header.Get("Subject"))
	if err != nil || subject != verificationEmailSubject {
		t.Fatalf("unexpected subject %q: %v", subject, err)
	}
	if email.Header.Get("To") != to.String() {
		t.Fatal("wrong recipient header")
	}
	mediaType, params, err := mime.ParseMediaType(email.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("expected email alternatives: %s, %v", mediaType, err)
	}

	parts := multipart.NewReader(email.Body, params["boundary"])
	for _, contentType := range []string{"text/plain", "text/html"} {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if part.Header.Get("Content-Type") != contentType+"; charset=UTF-8" ||
			!strings.Contains(text, code) || !strings.Contains(text, "智享生活") || !strings.Contains(text, "5 分钟") {
			t.Fatalf("%s body is missing brand, code, or validity", contentType)
		}
		if contentType == "text/html" &&
			(!strings.Contains(text, `<td align="center" bgcolor="#edf4ff"`) ||
				!strings.Contains(text, "font-size:36px") || strings.Contains(text, "{{")) {
			t.Fatal("HTML is missing the centered verification card")
		}
	}
	if _, err := parts.NextPart(); err != io.EOF {
		t.Fatalf("unexpected MIME part: %v", err)
	}

	if _, err := verificationEmail("42\r\n"); err == nil {
		t.Fatal("invalid code was encoded for delivery")
	}
}
