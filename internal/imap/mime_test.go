package imap

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestDecodeHeader(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "empty", value: "", want: ""},
		{name: "plain", value: "Hello", want: "Hello"},
		{
			name:  "utf-8 base64",
			value: "=?utf-8?B?" + base64.StdEncoding.EncodeToString([]byte("Привет")) + "?=",
			want:  "Привет",
		},
		{
			name:  "iso-8859-1 quoted printable",
			value: "=?iso-8859-1?Q?Caf=E9?=",
			want:  "Café",
		},
		{
			name:  "unknown charset",
			value: "=?x-unknown?B?SGVsbG8=?=",
			want:  "Hello",
		},
		{
			name:  "charset language suffix",
			value: "=?utf-8*ru?B?" + base64.StdEncoding.EncodeToString([]byte("Тест")) + "?=",
			want:  "Тест",
		},
		{
			name:  "broken encoding falls back to raw",
			value: "=?utf-8?B?not-base64!?=",
			want:  "=?utf-8?B?not-base64!?=",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := decodeHeader(test.value); got != test.want {
				t.Fatalf("decodeHeader(%q) = %q, want %q", test.value, got, test.want)
			}
		})
	}
}

func TestGmailLink(t *testing.T) {
	escape := func(value string) string {
		return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
	}
	if got, want := gmailLink("abc@example.com", "ignored"), gmailSearchBase+escape("rfc822msgid:abc@example.com"); got != want {
		t.Fatalf("link = %q, want %q", got, want)
	}
	if got, want := gmailLink("", "Hello world"), gmailSearchBase+escape("Hello world"); got != want {
		t.Fatalf("link = %q, want %q", got, want)
	}
	if got, want := gmailDirectLink(1278455344230334865), gmailMessageBase+"11bdfc5cae0c8191"; got != want {
		t.Fatalf("direct link = %q, want %q", got, want)
	}
}

func TestSplitEntity(t *testing.T) {
	tests := []struct {
		name   string
		raw    string
		header string
		body   string
	}{
		{name: "crlf", raw: "Subject: x\r\nFrom: y\r\n\r\nbody", header: "x", body: "body"},
		{name: "lf", raw: "Subject: x\nFrom: y\n\nbody", header: "x", body: "body"},
		{name: "headers only", raw: "Subject: x\r\nFrom: y", header: "x", body: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			headers, body := splitEntity([]byte(test.raw))
			if got := headers.Get("Subject"); got != test.header {
				t.Fatalf("subject = %q, want %q", got, test.header)
			}
			if string(body) != test.body {
				t.Fatalf("body = %q, want %q", body, test.body)
			}
		})
	}
}

func TestParseHeaders(t *testing.T) {
	raw := []byte("Subject: Hello\r\n" +
		"\r\n" +
		"X-Folded: first\r\n" +
		" second\r\n" +
		"\tthird\r\n" +
		"Malformed line\r\n" +
		"From: a@example.com\r\n" +
		"Received: one\r\n" +
		"Received: two\r\n")
	headers := parseHeaders(raw)
	if got := headers.Get("Subject"); got != "Hello" {
		t.Fatalf("subject = %q", got)
	}
	if got := headers.Get("X-Folded"); got != "first second third" {
		t.Fatalf("folded = %q", got)
	}
	if got := headers.Get("From"); got != "a@example.com" {
		t.Fatalf("from = %q", got)
	}
	if got := headers.Values("Received"); len(got) != 2 {
		t.Fatalf("received = %v, want two values", got)
	}
}

func TestExtractBody(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "plain preferred",
			raw: "Content-Type: multipart/alternative; boundary=b\r\n\r\n" +
				"--b\r\nContent-Type: text/plain\r\n\r\nplain\r\n" +
				"--b\r\nContent-Type: text/html\r\n\r\n<p>html</p>\r\n--b--\r\n",
			want: "plain",
		},
		{
			name: "html fallback",
			raw:  "Content-Type: text/html; charset=utf-8\r\n\r\n<p>only <b>html</b></p>",
			want: "only html",
		},
		{
			name: "no content type is plain",
			raw:  "\r\nno headers body",
			want: "no headers body",
		},
		{
			name: "multipart without boundary",
			raw:  "Content-Type: multipart/mixed\r\n\r\nbody",
			want: "",
		},
		{
			name: "unterminated style is dropped",
			raw:  "Content-Type: text/html; charset=utf-8\r\n\r\n<style>p{color:red}",
			want: "",
		},
		{
			name: "text after a closed style survives",
			raw:  "Content-Type: text/html; charset=utf-8\r\n\r\n<style>p{color:red}</style><p>hello</p>",
			want: "hello",
		},
		{
			name: "attachment only",
			raw:  "Content-Type: application/pdf\r\n\r\nbinary",
			want: "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := extractBody([]byte(test.raw)); got != test.want {
				t.Fatalf("extractBody() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestParseMediaType(t *testing.T) {
	mediaType, params := parseMediaType("")
	if mediaType != "text/plain" || params != nil {
		t.Fatalf("empty = (%q, %v)", mediaType, params)
	}
	mediaType, params = parseMediaType("TEXT/HTML; charset=UTF-8")
	if mediaType != "text/html" || params["charset"] != "UTF-8" {
		t.Fatalf("valid = (%q, %v)", mediaType, params)
	}
	mediaType, _ = parseMediaType("not a media type")
	if mediaType != "text/plain" {
		t.Fatalf("invalid = %q, want text/plain", mediaType)
	}
}

func TestIsAttachment(t *testing.T) {
	if !isAttachment("Attachment; filename=a.txt") {
		t.Fatal("attachment not detected")
	}
	if isAttachment("inline") || isAttachment("") {
		t.Fatal("false attachment")
	}
}

func TestDecodeTransfer(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("base64 body"))
	if got := string(decodeTransfer([]byte(encoded), "BASE64")); got != "base64 body" {
		t.Fatalf("base64 = %q", got)
	}
	if got := string(decodeTransfer([]byte("SGVsbG8"), "base64")); got != "Hello" {
		t.Fatalf("unpadded base64 = %q", got)
	}
	if got := string(decodeTransfer([]byte("SGVsbG8="), "base64")); got != "Hello" {
		t.Fatalf("padded base64 = %q", got)
	}
	if got := string(decodeTransfer([]byte("not base64!"), "base64")); got != "not base64!" {
		t.Fatalf("invalid base64 = %q", got)
	}
	if got := string(decodeTransfer([]byte("Hello=20world"), "quoted-printable")); got != "Hello world" {
		t.Fatalf("quoted-printable = %q", got)
	}
	if got := string(decodeTransfer([]byte("as is"), "7bit")); got != "as is" {
		t.Fatalf("7bit = %q", got)
	}
}

func TestDecodeCharset(t *testing.T) {
	tests := []struct {
		name    string
		data    []byte
		charset string
		want    string
	}{
		{name: "utf-8", data: []byte("Привет"), charset: "utf-8", want: "Привет"},
		{name: "utf-8 default", data: []byte("Привет"), charset: "", want: "Привет"},
		{name: "utf-8 invalid", data: []byte{0xFF}, charset: "utf-8", want: "\uFFFD"},
		{name: "us-ascii", data: []byte("abc"), charset: "us-ascii", want: "abc"},
		{name: "latin-1", data: []byte("Caf\xe9"), charset: "latin-1", want: "Café"},
		{name: "iso-8859-1", data: []byte{0xA9}, charset: "ISO-8859-1", want: "©"},
		{
			name:    "windows-1251",
			data:    []byte{0xCF, 0xF0, 0xE8, 0xE2, 0xE5, 0xF2, 0x21},
			charset: "windows-1251",
			want:    "Привет!",
		},
		{
			name:    "windows-1251 punctuation",
			data:    []byte{0xAB, 0xE0, 0xBB, 0x97, 0x98},
			charset: "cp1251",
			want:    "«а»—\uFFFD",
		},
		{name: "unknown charset", data: []byte("ok"), charset: "x-none", want: "ok"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := decodeCharset(test.data, test.charset); got != test.want {
				t.Fatalf("decodeCharset(%q, %q) = %q, want %q", test.data, test.charset, got, test.want)
			}
		})
	}
}

func TestDecodeWindows1251ASCII(t *testing.T) {
	if got := decodeWindows1251([]byte("plain ascii")); got != "plain ascii" {
		t.Fatalf("ascii = %q", got)
	}
}

func TestNormalizeSpace(t *testing.T) {
	tests := map[string]string{
		"":                      "",
		"  hello   world  ":     "hello world",
		"line\r\nbreak\t\there": "line break here",
		"\u00a0non\u00a0break":  "non break",
	}
	for input, want := range tests {
		if got := normalizeSpace(input); got != want {
			t.Fatalf("normalizeSpace(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestHTMLToText(t *testing.T) {
	tests := map[string]string{
		"":                                  "",
		"<p>Hello <b>world</b></p>":         "Hello world",
		"<script>alert(1)</script>ok":       "ok",
		"<style>p { color: red }</style>ok": "ok",
		"<!-- comment -->a &amp; b":         "a & b",
		"<div>a</div><div>b</div>":          "a b",
	}
	for input, want := range tests {
		if got := htmlToText(input); got != want {
			t.Fatalf("htmlToText(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDecodeBodyPriority(t *testing.T) {
	raw := []byte("Content-Type: multipart/alternative; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n   \r\n" +
		"--b\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<b>html</b>\r\n--b--\r\n")
	if got := extractBody(raw); got != "html" {
		t.Fatalf("body = %q, want html", got)
	}
	if !strings.Contains(decodeCharset([]byte{0x98}, "windows-1251"), "\uFFFD") {
		t.Fatal("undefined cp1251 byte was not replaced")
	}
}
