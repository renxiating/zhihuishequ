package service

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"mime/multipart"
	"strings"
	"testing"
)

const samplePNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/R1sAAAAASUVORK5CYII="

func testUpload(t *testing.T, raw []byte) *multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "preview.dat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	fields, err := multipart.NewReader(&body, form.Boundary()).ReadForm(maxUploadBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fields.RemoveAll() })
	return fields.File["file"][0]
}

func TestManagedImageScopes(t *testing.T) {
	capture := fmt.Sprintf("%s%s/42/%s.jpg", mediaPath, ImageCapture, rand.Text())
	enrollment := fmt.Sprintf("%s%s/42/%s.jpg", mediaPath, ImageEnrollment, rand.Text())
	for _, c := range []struct {
		ref   string
		owner int64
		want  bool
	}{
		{capture, 42, true},
		{capture, 43, false},
		{enrollment, 42, false},
		{capture + "?external=true", 42, false},
		{"https://example.invalid" + capture, 42, false},
		{strings.Replace(capture, "/42/", "/42/../43/", 1), 42, false},
	} {
		if got := ownsImage(c.ref, ImageCapture, c.owner); got != c.want {
			t.Errorf("capture ownership check for %q = %v, want %v", c.ref, got, c.want)
		}
	}
	if !ownsImage(enrollment, ImageEnrollment, 42) {
		t.Fatal("valid private enrollment reference was rejected")
	}
	for _, ref := range []string{capture, enrollment} {
		if key, err := queueReplacedImage(nil, ref, "", ImageAvatar); key != "" || err != nil {
			t.Fatal("avatar replacement should not queue capture or enrollment keys")
		}
		if key, err := queueReplacedImage(nil, ref, "", ImageProduct); key != "" || err != nil {
			t.Fatal("product replacement should not queue capture or enrollment keys")
		}
	}
}

func TestGarbageImageStaysInMemory(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString(samplePNG)
	if err != nil {
		t.Fatal(err)
	}
	got, err := buildDataURLFromFile(testUpload(t, raw))
	if err != nil || got != "data:image/png;base64,"+samplePNG {
		t.Fatalf("unexpected image content or MIME type: %v", err)
	}

	if _, err := buildDataURLFromFile(testUpload(t, []byte("<svg></svg>"))); err == nil {
		t.Fatal("non-raster upload passed validation")
	}
	if _, err := buildDataURLFromFile(testUpload(t, make([]byte, maxUploadBytes+1))); err == nil {
		t.Fatal("oversized image passed validation")
	}
}
