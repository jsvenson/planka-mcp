package tools

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInlineImagesExtract(t *testing.T) {
	data := testPNG(t)
	b64 := base64.StdEncoding.EncodeToString(data)
	// Markdown editors escape + and / inside the data.
	escaped := strings.NewReplacer("+", `\+`, "/", `\/`).Replace(b64)

	var imgs inlineImages
	got := imgs.extract("before ![shot.png](data:image/png;base64," + escaped + ") after")

	if strings.Contains(got, "base64") || strings.Contains(got, escaped) {
		t.Fatalf("base64 left in the text: %q", got)
	}
	if want := `before [inline image 1: "shot.png", 4x3, attached to this result] after`; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if len(imgs.content) != 1 {
		t.Fatalf("got %d images, want 1", len(imgs.content))
	}
	img, ok := imgs.content[0].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, data) {
		t.Fatalf("image not carried through intact: %#v", imgs.content[0])
	}
}

func TestInlineImagesLeaveOtherTextAlone(t *testing.T) {
	var imgs inlineImages
	in := "plain ![x](https://example.com/a.png) and `data:image/png;base64,` text"
	if got := imgs.extract(in); got != in || len(imgs.content) != 0 {
		t.Fatalf("changed %q to %q (%d images)", in, got, len(imgs.content))
	}
}

func TestInlineImagesBadAndOverLimit(t *testing.T) {
	var imgs inlineImages
	if got := imgs.extract("![a](data:image/png;base64,!!!)"); !strings.Contains(got, "not valid base64") {
		t.Fatalf("bad base64 not reported: %q", got)
	}
	b64 := base64.StdEncoding.EncodeToString(testPNG(t))
	for range maxInlineImages + 1 {
		imgs.extract("![a](data:image/png;base64," + b64 + ")")
	}
	if len(imgs.content) != maxInlineImages || imgs.skipped != 1 {
		t.Fatalf("images = %d, skipped = %d", len(imgs.content), imgs.skipped)
	}
}
