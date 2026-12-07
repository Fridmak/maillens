package imap

import (
	"bytes"
	"encoding/base64"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	// gmailSearchBase opens Gmail with a search query.
	gmailSearchBase = "https://mail.google.com/mail/u/0/#search/"
	// gmailMessageBase opens one Gmail message by its hexadecimal
	// X-GM-MSGID. The Android Gmail app ignores the search fragment, so the
	// direct form is the only one that reliably opens the message there.
	gmailMessageBase = "https://mail.google.com/mail/u/0/#all/"
)

// wordDecoder decodes RFC 2047 header words with the same charset support as
// message bodies. Unknown charsets fall back to UTF-8 replacement instead of
// failing the whole fetch.
var wordDecoder = &mime.WordDecoder{
	CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
		data, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		return strings.NewReader(decodeCharset(data, charset)), nil
	},
}

// decodeHeader decodes RFC 2047 encoded words and guarantees valid UTF-8.
// Broken encodings are returned unchanged instead of dropping the header.
func decodeHeader(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := wordDecoder.DecodeHeader(value)
	if err != nil {
		decoded = value
	}
	return strings.ToValidUTF8(decoded, "\uFFFD")
}

// gmailDirectLink builds a URL that opens one Gmail message by its
// X-GM-MSGID. Gmail expects the identifier in lower-case hexadecimal.
func gmailDirectLink(id uint64) string {
	return gmailMessageBase + strconv.FormatUint(id, 16)
}

// gmailLink builds a Gmail search URL for a message. Message-ID is the stable
// key; a message without one falls back to its subject.
//
// The search URL is only a fallback for servers without the Gmail
// X-GM-MSGID extension, because the Android Gmail app does not open the
// matching message from a search fragment.
func gmailLink(messageID, subject string) string {
	query := subject
	if messageID != "" {
		query = "rfc822msgid:" + messageID
	}
	return gmailSearchBase + strings.ReplaceAll(url.QueryEscape(query), "+", "%20")
}

// splitEntity separates a header block from a body. A message without the
// blank separator is treated as headers only, which is what a truncated fetch
// produces.
func splitEntity(raw []byte) (textproto.MIMEHeader, []byte) {
	index, separatorLength := headerEnd(raw)
	if index < 0 {
		return parseHeaders(raw), nil
	}
	return parseHeaders(raw[:index]), raw[index+separatorLength:]
}

// headerEnd finds the earliest blank line accepted as a header separator and
// returns its offset and length. A message that starts with a blank line has
// an empty header block.
func headerEnd(raw []byte) (int, int) {
	if bytes.HasPrefix(raw, []byte("\r\n")) {
		return 0, 2
	}
	if bytes.HasPrefix(raw, []byte("\n")) {
		return 0, 1
	}
	best, bestLength := -1, 0
	for _, separator := range []string{"\r\n\r\n", "\n\n", "\r\r"} {
		if index := bytes.Index(raw, []byte(separator)); index >= 0 && (best < 0 || index < best) {
			best, bestLength = index, len(separator)
		}
	}
	return best, bestLength
}

// parseHeaders parses an RFC 822 header block, unfolding continuation lines
// and keeping repeated fields as separate values. Malformed lines are skipped
// so one bad header never blocks the fetch.
func parseHeaders(raw []byte) textproto.MIMEHeader {
	headers := make(textproto.MIMEHeader)
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	current := ""
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if current != "" && len(headers[current]) > 0 {
				headers[current][len(headers[current])-1] += " " + strings.TrimSpace(line)
			}
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			current = ""
			continue
		}
		key := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(line[:colon]))
		if key == "" {
			current = ""
			continue
		}
		headers[key] = append(headers[key], strings.TrimSpace(line[colon+1:]))
		current = key
	}
	return headers
}

// bodyAccumulator collects the first plain text and the first HTML part of a
// message tree.
type bodyAccumulator struct {
	plain string
	html  string
}

// extractBody returns a readable body for a full RFC 822 message. Plain text
// wins; an HTML-only message is converted to text.
func extractBody(raw []byte) string {
	headers, body := splitEntity(raw)
	var accumulator bodyAccumulator
	walkEntity(headers, body, &accumulator)
	text := accumulator.plain
	if strings.TrimSpace(text) == "" {
		text = htmlToText(accumulator.html)
	}
	return normalizeSpace(text)
}

// walkEntity visits a MIME entity and its parts, filling the accumulator.
// The first usable text/plain and text/html parts win.
func walkEntity(headers textproto.MIMEHeader, body []byte, accumulator *bodyAccumulator) {
	if isAttachment(headers.Get("Content-Disposition")) {
		return
	}
	mediaType, params := parseMediaType(headers.Get("Content-Type"))
	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return
		}
		reader := multipart.NewReader(bytes.NewReader(body), boundary)
		for {
			part, err := reader.NextRawPart()
			if err != nil {
				return
			}
			data, readErr := io.ReadAll(part)
			if readErr != nil && len(data) == 0 {
				continue
			}
			data = decodeTransfer(data, part.Header.Get("Content-Transfer-Encoding"))
			walkEntity(part.Header, data, accumulator)
			if accumulator.plain != "" && accumulator.html != "" {
				return
			}
		}
	}
	switch mediaType {
	case "text/plain":
		if accumulator.plain == "" {
			accumulator.plain = decodeCharset(
				decodeTransfer(body, headers.Get("Content-Transfer-Encoding")),
				params["charset"],
			)
		}
	case "text/html":
		if accumulator.html == "" {
			accumulator.html = decodeCharset(
				decodeTransfer(body, headers.Get("Content-Transfer-Encoding")),
				params["charset"],
			)
		}
	}
}

// parseMediaType returns a lower-case media type and its parameters. A
// missing or invalid Content-Type defaults to text/plain, matching MIME.
func parseMediaType(value string) (string, map[string]string) {
	if strings.TrimSpace(value) == "" {
		return "text/plain", nil
	}
	mediaType, params, err := mime.ParseMediaType(value)
	if err != nil {
		return "text/plain", nil
	}
	return strings.ToLower(mediaType), params
}

// isAttachment reports whether a Content-Disposition value marks a part that
// must not be used as the message body.
func isAttachment(disposition string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(disposition)), "attachment")
}

// decodeTransfer undoes base64 and quoted-printable transfer encodings. Any
// other encoding is returned as is. Broken input falls back to the original
// bytes so the caller still sees something instead of an error.
func decodeTransfer(data []byte, encoding string) []byte {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return decodeBase64(data)
	case "quoted-printable":
		decoded, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
		if err != nil {
			if len(decoded) > 0 {
				return decoded
			}
			return data
		}
		return decoded
	default:
		return data
	}
}

// decodeBase64 decodes standard base64, ignoring whitespace and tolerating
// missing padding. Invalid input is returned unchanged.
func decodeBase64(data []byte) []byte {
	cleaned := make([]byte, 0, len(data))
	for _, char := range data {
		switch char {
		case '\r', '\n', ' ', '\t', '\f', '\v':
			continue
		default:
			cleaned = append(cleaned, char)
		}
	}
	if decoded, err := base64.StdEncoding.DecodeString(string(cleaned)); err == nil {
		return decoded
	}
	trimmed := strings.TrimRight(string(cleaned), "=")
	if decoded, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil {
		return decoded
	}
	return data
}

// normalizeSpace collapses every whitespace run to one space and trims the
// result.
func normalizeSpace(text string) string {
	if text == "" {
		return ""
	}
	return strings.Join(strings.Fields(text), " ")
}

var (
	scriptPattern  = regexp.MustCompile(`(?is)<script[^>]*>.*?</script\s*>`)
	stylePattern   = regexp.MustCompile(`(?is)<style[^>]*>.*?</style\s*>`)
	commentPattern = regexp.MustCompile(`(?s)<!--.*?-->`)
	tagPattern     = regexp.MustCompile(`(?s)<[^>]*>`)
)

// htmlToText removes scripts, styles and tags, unescapes entities and
// normalizes whitespace.
func htmlToText(markup string) string {
	if markup == "" {
		return ""
	}
	markup = scriptPattern.ReplaceAllString(markup, " ")
	markup = stylePattern.ReplaceAllString(markup, " ")
	markup = dropUnterminated(markup, "style")
	markup = dropUnterminated(markup, "script")
	markup = commentPattern.ReplaceAllString(markup, " ")
	markup = tagPattern.ReplaceAllString(markup, " ")
	return normalizeSpace(html.UnescapeString(markup))
}

// dropUnterminated removes a style or script block without its closing tag.
//
// A partial fetch can end in the middle of the head, and the closing tag then
// never arrives. The regular expressions keep the whole stylesheet as text in
// that case, so everything from the opening tag is dropped instead.
func dropUnterminated(markup, tag string) string {
	lower := strings.ToLower(markup)
	open := strings.Index(lower, "<"+tag)
	if open < 0 {
		return markup
	}
	if strings.Contains(lower[open:], "</"+tag) {
		return markup
	}
	return markup[:open]
}
