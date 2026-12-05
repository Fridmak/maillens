package imap

import "strings"

// cp1251High maps Windows-1251 bytes 0x80-0xBF to Unicode. Bytes 0xC0-0xFF
// map linearly to U+0410-U+044F and are handled in decodeWindows1251.
var cp1251High = [64]rune{
	'\u0402', '\u0403', '\u201A', '\u0453', '\u201E', '\u2026', '\u2020', '\u2021',
	'\u20AC', '\u2030', '\u0409', '\u2039', '\u040A', '\u040C', '\u040B', '\u040F',
	'\u0452', '\u2018', '\u2019', '\u201C', '\u201D', '\u2022', '\u2013', '\u2014',
	'\uFFFD', '\u2122', '\u0459', '\u203A', '\u045A', '\u045C', '\u045B', '\u045F',
	'\u00A0', '\u040E', '\u045E', '\u0408', '\u00A4', '\u0490', '\u00A6', '\u00A7',
	'\u0401', '\u00A9', '\u0404', '\u00AB', '\u00AC', '\u00AD', '\u00AE', '\u0407',
	'\u00B0', '\u00B1', '\u0406', '\u0456', '\u0491', '\u00B5', '\u00B6', '\u00B7',
	'\u0451', '\u2116', '\u0454', '\u00BB', '\u0458', '\u0405', '\u0455', '\u0457',
}

// decodeCharset converts message bytes to a Go string for the charsets Gmail
// sends most often. Unknown charsets are interpreted as UTF-8 with replacement
// characters so a broken label never fails the fetch.
func decodeCharset(data []byte, charset string) string {
	name := strings.ToLower(strings.TrimSpace(charset))
	if index := strings.IndexByte(name, '*'); index >= 0 {
		name = name[:index]
	}
	switch name {
	case "iso-8859-1", "iso8859-1", "latin1", "latin-1":
		var builder strings.Builder
		builder.Grow(len(data))
		for _, char := range data {
			builder.WriteRune(rune(char))
		}
		return builder.String()
	case "windows-1251", "cp1251", "win-1251", "x-cp1251":
		return decodeWindows1251(data)
	default:
		return strings.ToValidUTF8(string(data), "\uFFFD")
	}
}

// decodeWindows1251 converts Windows-1251 bytes to UTF-8.
func decodeWindows1251(data []byte) string {
	var builder strings.Builder
	builder.Grow(len(data))
	for _, char := range data {
		switch {
		case char < 0x80:
			builder.WriteByte(char)
		case char < 0xC0:
			builder.WriteRune(cp1251High[char-0x80])
		default:
			builder.WriteRune(0x0410 + rune(char-0xC0))
		}
	}
	return builder.String()
}
