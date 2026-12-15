package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/sierikov/planka-mcp/internal/service"
)

func dataURI(mime string, data []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func pngOf(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height))))
	return buf.Bytes()
}

// webpOf is the header of an extended WebP file of that size.
func webpOf(width, height uint16) []byte {
	b := append([]byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"), make([]byte, 10)...)
	binary.LittleEndian.PutUint16(b[24:], width-1) // each side has 3 bytes, the third stays 0
	binary.LittleEndian.PutUint16(b[27:], height-1)
	return b
}

// TestWritesRefuseInlineImagePlaceholder: text read with get_card or
// list_comments has placeholders where the images were, so writing it back
// would delete the images.
func TestWritesRefuseInlineImagePlaceholder(t *testing.T) {
	var read inlineImages
	shown := read.extract("![shot](" + dataURI("image/png", testPNG(t)) + ")")
	var lost inlineImages
	leftOut := lost.extract("![shot](data:image/png;base64,!!!)")

	for _, text := range []string{"fixed " + shown, "fixed " + leftOut} {
		edit := func(e map[string]any) map[string]any {
			return map[string]any{"card": "1", "edits": []map[string]any{e}}
		}
		for _, tc := range []struct {
			name, tool string
			args       map[string]any
		}{
			{"description", "update_card", map[string]any{"card": "1", "description": text}},
			{"comment", "update_comment", map[string]any{"comment_id": "9", "text": text}},
			{"section body", "edit_description", edit(map[string]any{"section": "1", "body": text})},
			{"append", "edit_description", edit(map[string]any{"append": text})},
			{"replace", "edit_description", edit(map[string]any{"find": "a", "replace": text})},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// Nothing may reach Planka. The calls are allowed and then checked
				// for, as a call a mock does not expect would hang the session.
				cards, comments := NewMockCardService(t), NewMockCommentService(t)
				cards.EXPECT().Update(mock.Anything, mock.Anything).Return(&service.WriteResult{}, nil).Maybe()
				cards.EXPECT().EditDescription(mock.Anything, mock.Anything).Return(&service.EditedDescription{}, nil).Maybe()
				comments.EXPECT().Update(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
				res := call(t, connect(t, Deps{Cards: cards, Comments: comments}), tc.tool, tc.args)
				assert.Empty(t, cards.Calls)
				assert.Empty(t, comments.Calls)
				require.True(t, res.IsError)
				assert.Contains(t, res.Content[0].(*mcp.TextContent).Text, "placeholder")
			})
		}
	}
}

// TestEditDescriptionCanFindPlaceholder: a placeholder already saved as text
// can still be removed.
func TestEditDescriptionCanFindPlaceholder(t *testing.T) {
	cards := NewMockCardService(t)
	cards.EXPECT().EditDescription(mock.Anything, mock.Anything).Return(&service.EditedDescription{}, nil)
	res := call(t, connect(t, Deps{Cards: cards}), "edit_description", map[string]any{
		"card": "1", "edits": []map[string]any{{"find": `[inline image 1: "a", 4x3, attached to this result]`, "replace": ""}},
	})
	assert.False(t, res.IsError)
}

func TestInlineImagesSendTheSniffedType(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 3)), nil))
	var imgs inlineImages
	imgs.extract("![a](" + dataURI("image/png", buf.Bytes()) + ")")
	require.Len(t, imgs.content, 1)
	assert.Equal(t, "image/jpeg", imgs.content[0].(*mcp.ImageContent).MIMEType)
}

func TestInlineImagesLeaveOutUnusable(t *testing.T) {
	vp8l := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8L\x00\x00\x00\x00\x2f"), make([]byte, 4)...)
	binary.LittleEndian.PutUint32(vp8l[21:], 9000-1)
	vp8 := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8 \x00\x00\x00\x00\x00\x00\x00\x9d\x01\x2a"), 0x28, 0x23, 1, 0) // 9000x1
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"empty":         {nil, "not a readable"},
		"garbage":       {[]byte("not an image"), "not a readable"},
		"cut header":    {testPNG(t)[:12], "not a readable"},
		"cut webp":      {webpOf(4, 3)[:22], "not a readable"},
		"too tall":      {pngOf(t, 10, maxInlineImageSide+1), "10x8001"},
		"too wide":      {pngOf(t, maxInlineImageSide+1, 10), "8001x10"},
		"tall webp":     {webpOf(10, 9000), "10x9000"},
		"lossless webp": {vp8l, "9000x1"},
		"lossy webp":    {vp8, "9000x1"},
	} {
		t.Run(name, func(t *testing.T) {
			var imgs inlineImages
			got := imgs.extract("![a](" + dataURI("image/png", tc.data) + ")")
			assert.Empty(t, imgs.content)
			assert.Contains(t, got, tc.want)
			assert.Contains(t, got, "left out")
		})
	}
}

func TestInlineImagesKeepWebPAndLargestSide(t *testing.T) {
	var imgs inlineImages
	got := imgs.extract("![a](" + dataURI("image/webp", webpOf(40, 30)) + ") ![b](" + dataURI("image/png", pngOf(t, 1, maxInlineImageSide)) + ")")
	assert.Len(t, imgs.content, 2)
	assert.Contains(t, got, "40x30, attached")
}

// TestInlineImagesTotalBytes: images that fit one by one must not add up to a
// result too large to send; a small one after them still fits.
func TestInlineImagesTotalBytes(t *testing.T) {
	big := append(testPNG(t), make([]byte, maxInlineImageBytes-1000)...)
	one := "![big](" + dataURI("image/png", big) + ")"
	var imgs inlineImages
	var last string
	for range 4 {
		last = imgs.extract(one)
	}
	assert.Contains(t, last, "left out")
	imgs.extract("![small](" + dataURI("image/png", testPNG(t)) + ")")

	total := 0
	for _, c := range imgs.content {
		total += len(c.(*mcp.ImageContent).Data)
	}
	assert.LessOrEqual(t, total, maxInlineImagesBytes)
	assert.Len(t, imgs.content, 4, "three big ones and the small one")
}

// TestOnlyShownCommentsAttachImages: a comment cut from the result must not
// leave its image behind.
func TestOnlyShownCommentsAttachImages(t *testing.T) {
	withImage := service.Comment{ID: "1", Text: "older ![c](" + dataURI("image/png", testPNG(t)) + ")"}
	newest := func(chars int) []service.Comment {
		return []service.Comment{{ID: "2", Text: strings.Repeat("x", chars)}, withImage}
	}
	for _, tc := range []struct {
		name          string
		chars, images int
	}{{"cut", commentsPageChars, 0}, {"shown", 10, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			card := &service.Card{Comments: newest(tc.chars)}
			card.ID, card.CommentsTotal = "1", 2
			cards := NewMockCardService(t)
			cards.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(card, nil)
			cards.EXPECT().Comments(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(newest(tc.chars), false, nil)
			session := connect(t, Deps{Cards: cards})
			for _, tool := range []string{"get_card", "list_comments"} {
				res := call(t, session, tool, map[string]any{"card": "1"})
				require.False(t, res.IsError)
				assert.Len(t, res.Content, 1+tc.images, tool)
			}
		})
	}
}

func TestInlineImagesForms(t *testing.T) {
	uri := dataURI("image/png", testPNG(t))
	b64 := strings.TrimPrefix(uri, "data:image/png;base64,")
	const placed = `, 4x3, attached to this result]`
	for name, tc := range map[string]struct{ in, want string }{
		"title":           {`![s](` + uri + ` "a (shot)")`, `[inline image 1: "s"` + placed},
		"single quoted":   {`![s](` + uri + ` 'shot')`, `[inline image 1: "s"` + placed},
		"angle brackets":  {`![s](<` + uri + `>)`, `[inline image 1: "s"` + placed},
		"escaped bracket": {`![a\]b](` + uri + `)`, `[inline image 1: "a]b"` + placed},
		"nested brackets": {`![a[1]](` + uri + `)`, `[inline image 1: "a[1]"` + placed},
		"image/jpg":       {`![s](data:image/jpg;base64,` + b64 + `)`, `[inline image 1: "s"` + placed},
		"uppercase":       {`![s](DATA:image/PNG;BASE64,` + b64 + `)`, `[inline image 1: "s"` + placed},
		"parameter":       {`![s](data:image/png;name=a.png;base64,` + b64 + `)`, `[inline image 1: "s"` + placed},
		"reference":       {"![s][1]\n\n[1]: <" + uri + "> \"t\"\nend", "![s][1]\n\n[1]: [inline image 1: \"1\"" + placed + "\nend"},
		"html":            {`a <img width="5" alt="s" src="` + uri + `" /> b`, `a [inline image 1: "s"` + placed + ` b`},
		"html no alt":     {`<img src='` + uri + `'>`, `[inline image 1: "image"` + placed},
		"linked":          {`[![s](` + uri + `)](https://example.com)`, `[[inline image 1: "s"` + placed + `](https://example.com)`},
	} {
		t.Run(name, func(t *testing.T) {
			var imgs inlineImages
			assert.Equal(t, tc.want, imgs.extract(tc.in))
			assert.Len(t, imgs.content, 1)
		})
	}
}

func TestInlineImagesLeaveOutSVG(t *testing.T) {
	var imgs inlineImages
	got := imgs.extract("![s](" + dataURI("image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)) + ")")
	assert.Contains(t, got, "left out")
	assert.NotContains(t, got, "base64,")
	assert.Empty(t, imgs.content)
}
