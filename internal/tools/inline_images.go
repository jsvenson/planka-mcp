package tools

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"  // register the decoders image.DecodeConfig reads sizes with
	_ "image/jpeg" //
	_ "image/png"  //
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
)

// inlineImageRE matches a markdown image whose source is a data URI, as pasted
// into a card's description or a comment: ![name](data:image/png;base64,...).
var inlineImageRE = regexp.MustCompile(`!\[([^\]]*)\]\(\s*data:(image/(?:png|jpeg|gif|webp));base64,([^)\s]*)\s*\)`)

// inlineImages collects the images found in text, in order, across calls.
type inlineImages struct {
	content []mcp.Content
	skipped int
}

// extract replaces each inline image in text with a short placeholder and
// keeps the image itself, to be returned to look at. An image that is too
// large, undecodable or past the limit is replaced by a placeholder that says
// so. Base64 is never left in the text: it would only cost tokens.
func (c *inlineImages) extract(text string) string {
	if !strings.Contains(text, "data:image/") {
		return text
	}
	return inlineImageRE.ReplaceAllStringFunc(text, func(m string) string {
		parts := inlineImageRE.FindStringSubmatch(m)
		name, mime := strings.TrimSpace(parts[1]), parts[2]
		if name == "" {
			name = "image"
		}
		// Markdown escapes + and / inside the data as \+ and \/.
		raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(parts[3], `\`, ""))
		switch {
		case err != nil:
			return fmt.Sprintf("[inline image %q: not valid base64, left out]", name)
		case len(raw) > maxInlineImageBytes:
			return fmt.Sprintf("[inline image %q: %d bytes, too large to show]", name, len(raw))
		case len(c.content) >= maxInlineImages:
			c.skipped++
			return fmt.Sprintf("[inline image %q: over the limit of %d images per result, left out]", name, maxInlineImages)
		}
		c.content = append(c.content, &mcp.ImageContent{Data: raw, MIMEType: mime})
		size := ""
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil {
			size = fmt.Sprintf(", %dx%d", cfg.Width, cfg.Height)
		}
		return fmt.Sprintf("[inline image %d: %q%s, attached to this result]", len(c.content), name, size)
	})
}

// attach adds the collected images after the result's text.
func (c *inlineImages) attach(res *mcp.CallToolResult) {
	res.Content = append(res.Content, c.content...)
}
