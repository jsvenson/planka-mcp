package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the decoders image.DecodeConfig reads sizes with
	_ "image/jpeg" //
	_ "image/png"  //
	"net/http"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// maxInlineImages is the most inline images one result carries; the rest
	// stay as a note in the text.
	maxInlineImages = 8
	// maxInlineImageBytes is the largest inline image returned to be looked at,
	// the same bound read_attachment uses: in base64 it stays under 5 MB.
	maxInlineImageBytes = 3_750_000
	// maxInlineImagesBytes is the most all of one result's inline images add up
	// to: in base64 about 16 MB, under the smallest request limit of the
	// platforms that serve Claude (20 MB, on Bedrock).
	maxInlineImagesBytes = 12_000_000
	// maxInlineImageSide is the most pixels a model takes in width or height.
	maxInlineImageSide = 8000
)

// The parts of inlineImageRE: a base64 image data URI, whose data it captures,
// and the title markdown allows after an image's source.
const (
	dataURIPattern = `data:image/[^;,)\s"'>]*(?:;[^;,)\s"'>]*)*;base64,([^)\s"'>]*)`
	titlePattern   = `(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\((?:\\.|[^()\\])*\))`
)

// inlineImageRE matches an image whose source is a data URI, as pasted into a
// card's description or a comment, in one of three forms:
//
//	![name](data:image/png;base64,... "title")
//	[name]: data:image/png;base64,... "title"
//	<img alt="name" src="data:image/png;base64,...">
//
// Its groups are the first form's name and data, the second's label with its
// brackets, name and data, and the third's data.
var inlineImageRE = regexp.MustCompile(`(?is)` +
	`!\[((?:\\.|\[[^\[\]]*\]|[^\[\]\\])*)\]\(\s*<?` + dataURIPattern + `>?(?:\s+` + titlePattern + `)?\s*\)` +
	`|(?m:^)( {0,3}\[((?:\\.|[^\[\]\\])+)\]:\s*)<?` + dataURIPattern + `>?(?:[ \t]+` + titlePattern + `)?` +
	`|<img\b[^>]*?\ssrc\s*=\s*["']?` + dataURIPattern + `["']?[^>]*>`)

// imgAltRE finds the alt text of an HTML image.
var imgAltRE = regexp.MustCompile(`(?i)\salt\s*=\s*(?:"([^"]*)"|'([^']*)')`)

// unescapeBrackets undoes markdown's escapes in an image's name.
var unescapeBrackets = strings.NewReplacer(`\[`, `[`, `\]`, `]`)

// placeholderRE matches the start of every placeholder extract writes.
var placeholderRE = regexp.MustCompile(`\[inline image (?:\d+: )?"`)

// errPlaceholder refuses a text that would overwrite an image with its
// placeholder.
var errPlaceholder = errors.New("the text has an [inline image ...] placeholder, which stands for an image pasted into the card: " +
	"writing it would delete the image, so nothing was written. In a description, change only the text around it " +
	"with edit_description (find and replace, or append); a comment with an image cannot be edited here without losing it, so add a new comment instead")

// refusePlaceholders returns an error if a text to be written, nil ones aside,
// has the placeholder of an inline image.
func refusePlaceholders(texts ...*string) error {
	for _, text := range texts {
		if text != nil && placeholderRE.MatchString(*text) {
			return errPlaceholder
		}
	}
	return nil
}

// inlineImages collects the images found in text, in order, across calls.
type inlineImages struct {
	content []mcp.Content
	bytes   int // what the images in content add up to
	skipped int
}

// extract replaces each inline image in text with a short placeholder and
// keeps the image itself, to be returned to look at. An image a model cannot
// take, or past the limits of one result, is replaced by a placeholder that
// says so. The base64 of an image is not left in the text: it would only cost
// tokens.
func (c *inlineImages) extract(text string) string {
	var out strings.Builder
	last := 0
	for _, at := range inlineImageRE.FindAllStringSubmatchIndex(text, -1) {
		group := func(n int) string {
			if at[2*n] < 0 {
				return ""
			}
			return text[at[2*n]:at[2*n+1]]
		}
		out.WriteString(text[last:at[0]])
		last = at[1]
		switch label := group(3); {
		case label != "":
			out.WriteString(label + c.add(unescapeBrackets.Replace(group(4)), group(5)))
		case text[at[0]] == '<':
			name := ""
			if alt := imgAltRE.FindStringSubmatch(group(0)); alt != nil {
				name = alt[1] + alt[2]
			}
			out.WriteString(c.add(name, group(6)))
		default:
			out.WriteString(c.add(unescapeBrackets.Replace(group(1)), group(2)))
		}
	}
	out.WriteString(text[last:])
	return out.String()
}

// add keeps the image that data is the base64 of, if it can be shown, and
// returns its placeholder.
func (c *inlineImages) add(name, data string) string {
	if name = strings.TrimSpace(name); name == "" {
		name = "image"
	}
	leftOut := func(format string, args ...any) string {
		return fmt.Sprintf("[inline image %q: %s, left out]", name, fmt.Sprintf(format, args...))
	}
	// Markdown escapes + and / inside the data as \+ and \/.
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(data, `\`, ""))
	if err != nil {
		return leftOut("not valid base64")
	}
	if len(raw) > maxInlineImageBytes {
		return leftOut("%d bytes, too large to show", len(raw))
	}
	mime, width, height, ok := imageInfo(raw)
	switch {
	case !ok:
		return leftOut("not a readable PNG, JPEG, GIF or WebP image")
	case width > maxInlineImageSide || height > maxInlineImageSide:
		return leftOut("%dx%d, over the limit of %d pixels a side", width, height, maxInlineImageSide)
	case len(c.content) >= maxInlineImages:
		c.skipped++
		return leftOut("over the limit of %d images per result", maxInlineImages)
	case c.bytes+len(raw) > maxInlineImagesBytes:
		c.skipped++
		return leftOut("over the limit of %d bytes of images per result", maxInlineImagesBytes)
	}
	c.content = append(c.content, &mcp.ImageContent{Data: raw, MIMEType: mime})
	c.bytes += len(raw)
	return fmt.Sprintf("[inline image %d: %q, %dx%d, attached to this result]", len(c.content), name, width, height)
}

// extractComments extracts the images of the first comments whose text, with
// placeholders for the images, fits in chars characters, and returns those
// comments. The first one is always kept, however long, so a long comment is
// never skipped over. A comment that is cut leaves no image behind.
func (c *inlineImages) extractComments(comments []commentOut, chars int) []commentOut {
	used := 0
	for i := range comments {
		before := *c
		text := c.extract(comments[i].Text)
		used += len(text)
		if i > 0 && used > chars {
			*c = before
			return comments[:i]
		}
		comments[i].Text = text
	}
	return comments
}

// attach adds the collected images after the result's text.
func (c *inlineImages) attach(res *mcp.CallToolResult) {
	res.Content = append(res.Content, c.content...)
}

// imageInfo reads an image's type and size from its bytes, whatever type it
// was pasted as. It is not ok unless a model can look at that type.
func imageInfo(data []byte) (mime string, width, height int, ok bool) {
	mime = http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		width, height = cfg.Width, cfg.Height
		ok = err == nil
	case "image/webp":
		width, height = webpSize(data)
		ok = true
	}
	return mime, width, height, ok && width > 0 && height > 0
}

// webpSize reads a WebP image's size from its header, which the standard
// library has no decoder for; 0x0 if the header is cut short or unknown.
func webpSize(data []byte) (width, height int) {
	const sizeBits = 1<<14 - 1 // the simple formats have 14 bits a side
	if len(data) < 25 {
		return 0, 0
	}
	switch format := string(data[12:16]); {
	case format == "VP8L":
		bits := binary.LittleEndian.Uint32(data[21:])
		return int(bits&sizeBits) + 1, int(bits>>14&sizeBits) + 1
	case len(data) < 30:
		return 0, 0
	case format == "VP8X":
		uint24 := func(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }
		return uint24(data[24:]) + 1, uint24(data[27:]) + 1
	case format == "VP8 ":
		return int(binary.LittleEndian.Uint16(data[26:]) & sizeBits), int(binary.LittleEndian.Uint16(data[28:]) & sizeBits)
	}
	return 0, 0
}
