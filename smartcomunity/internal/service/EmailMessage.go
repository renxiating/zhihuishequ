package service

import (
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"time"
)

type emailContent struct {
	subject   string
	messageID string
	plain     string
	html      func(io.Writer) error
}

func writeEmail(w io.Writer, from, to mail.Address, content emailContent) error {
	parts := multipart.NewWriter(w)
	contentType := mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": parts.Boundary()})
	if _, err := fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n",
		from.String(), to.String(), mime.QEncoding.Encode("UTF-8", content.subject),
		time.Now().Format(time.RFC1123Z), contentType); err != nil {
		return err
	}
	if content.messageID != "" {
		if _, err := fmt.Fprintf(w, "Message-ID: <%s>\r\n", content.messageID); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(w, "\r\n"); err != nil {
		return err
	}
	if err := writeEmailPart(parts, "text/plain", func(part io.Writer) error {
		_, err := io.WriteString(part, content.plain)
		return err
	}); err != nil {
		return err
	}
	if err := writeEmailPart(parts, "text/html", content.html); err != nil {
		return err
	}
	return parts.Close()
}

func writeEmailPart(parts *multipart.Writer, mediaType string, render func(io.Writer) error) error {
	header := make(textproto.MIMEHeader)
	header.Set("Content-Type", mediaType+"; charset=UTF-8")
	header.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := parts.CreatePart(header)
	if err != nil {
		return err
	}
	content := quotedprintable.NewWriter(part)
	if err := render(content); err != nil {
		return err
	}
	return content.Close()
}
