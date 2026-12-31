package notes

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// decode believes a byte order mark. Text without one is UTF-8, or Windows-1252 if it
// cannot be UTF-8: that is what older programs on Windows write.
func decode(data []byte) string {
	if rest, ok := bytes.CutPrefix(data, []byte{0xEF, 0xBB, 0xBF}); ok {
		return strings.ToValidUTF8(string(rest), "\uFFFD")
	}
	if rest, ok := bytes.CutPrefix(data, []byte{0xFF, 0xFE}); ok {
		return decodeUTF16(rest, binary.LittleEndian)
	}
	if rest, ok := bytes.CutPrefix(data, []byte{0xFE, 0xFF}); ok {
		return decodeUTF16(rest, binary.BigEndian)
	}
	if utf8.Valid(data) {
		return string(data)
	}
	var out strings.Builder
	for _, b := range data {
		if b >= 0x80 && b < 0xA0 {
			out.WriteRune(windows1252[b-0x80])
		} else {
			out.WriteRune(rune(b)) // the same as in Latin-1
		}
	}
	return out.String()
}

// decodeUTF16 leaves out half a character at the end.
func decodeUTF16(data []byte, order binary.ByteOrder) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}
	return string(utf16.Decode(units))
}

// windows1252 holds the bytes 0x80 to 0x9F. Five of them have no meaning.
var windows1252 = [32]rune{
	'€', '\uFFFD', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '\uFFFD', 'Ž', '\uFFFD',
	'\uFFFD', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '\uFFFD', 'ž', 'Ÿ',
}
