package notes

import (
	"errors"
	"strings"
	"testing"
)

type sample struct{ name, file, in, want string }

func run(t *testing.T, samples []sample) {
	t.Helper()
	for _, tt := range samples {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Read(tt.file, []byte(tt.in))
			if err != nil || got != tt.want {
				t.Errorf("got %q and error %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestTXT(t *testing.T) {
	run(t, []sample{
		{"notes stay", "a.txt", "\r\nPlants die.\r\n\r\n9:00 daily reminder  \r\n10:30 - 11:00 tests\r\n", "Plants die.\n\n9:00 daily reminder\n10:30 - 11:00 tests"},
		{"capital ending", "My notes.v2.TXT", "Plants die.", "Plants die."},
		{"time in brackets", "a.txt", "[00:00:01] Anna: Hi\n(00:00:02.500) Bob: Hello\n[00:00:03.000 --> 00:00:05.000]  Good.", "Anna: Hi\nBob: Hello\nGood."},
		{"time before a speaker", "a.txt", "00:00:01 Anna: Hi\n00:00:04\nBob: Hello", "Anna: Hi\nBob: Hello"},
		{"time that is meant", "a.txt", "02:00:00 the backup runs\n[9:00] coffee\nStart at 02:00:00", "02:00:00 the backup runs\n[9:00] coffee\nStart at 02:00:00"},
		{"numbers and signs", "a.txt", "1\nIf a <b and c> d &amp; e", "1\nIf a <b and c> d &amp; e"},
		{"transcript inside", "a.txt", "1\n00:00:01,000 --> 00:00:02,000\nHi", "Hi"},
	})
}

func TestMD(t *testing.T) {
	run(t, []sample{
		{"markdown stays", "a.md", "# Plants\n\n- [ ] 9:00 daily reminder\n  - **Anna**: Monday\n", "# Plants\n\n- [ ] 9:00 daily reminder\n  - **Anna**: Monday"},
		{"cue in the middle stays", "a.md", "Example:\n\n00:01.000 --> 00:02.000\nHi", "Example:\n\n00:01.000 --> 00:02.000\nHi"},
	})
}

func TestVTT(t *testing.T) {
	run(t, []sample{
		{"voices", "a.vtt", `WEBVTT - Weekly
Kind: captions

STYLE
::cue { color: red }

NOTE
made by a machine

intro
00:01.000 --> 00:02.000 align:start
<v Anna Meier>We send it
each <b>Monday</b>.</v>

7f3a/1-0
00:00:02.000 --> 00:00:03.000
<v.loud Anna Meier>In the <00:00:02.500><c.big>chat</c>.

NOTE not said

00:00:03.000 --> 00:00:04.000
<v Bob>R&amp;D &lt;b&gt; if 3 < 4</v> <v Anna Meier>Good.</v>
`, "Anna Meier: We send it each Monday. In the chat.\nBob: R&D <b> if 3 < 4\nAnna Meier: Good."},
		{"names in the text", "a.vtt", "WEBVTT\n\n1\n00:00:01.000 --> 00:00:02.000\nAnna Meier: Monday\n\n2\n00:00:02.000 --> 00:00:03.000\nAnna Meier: or Tuesday.\n\n3\n00:00:03.000 --> 00:00:04.000\nBob: No.\n", "Anna Meier: Monday or Tuesday.\nBob: No."},
		{"no blank line after the head", "a.vtt", "WEBVTT\n00:01.000 --> 00:02.000\nHi", "Hi"},
		{"no head", "a.vtt", "00:01.000 --> 00:02.000\nHi", "Hi"},
		{"pasted", "", "\n\nWEBVTT\n\n00:01.000 --> 00:02.000\n<v Anna>Hi", "Anna: Hi"},
		{"byte order mark", "a.vtt", "\uFEFFWEBVTT\n\n00:01.000 --> 00:02.000\nHi", "Hi"},
	})
}

func TestSRT(t *testing.T) {
	run(t, []sample{
		{"cues", "a.srt", "1\r\n00:00:01,000 --> 00:00:02,000\r\n{\\an8}<font color=\"red\">We start</font>\r\non <i>Monday</i>.\r\n\r\n2\r\n00:00:02,000 --> 00:00:03,000\r\nHow many?\r\n\r\n42\r\n\r\n3\r\n00:00:03,000 --> 00:00:04,000\r\n- Anna: Yes.\r\n- No.\r\n", "We start on Monday.\nHow many? 42\n- Anna: Yes.\n- No."},
		{"two speakers in a cue", "a.srt", "1\n00:00:01,000 --> 00:00:02,000\nAnna: Monday,\nas always.\nBob: Fine.\n2\n00:00:02,000 --> 00:00:03,000\nBob: Bye.", "Anna: Monday, as always.\nBob: Fine. Bye."},
		{"an unnamed speaker is nobody else", "a.srt", "1\n00:00:01,000 --> 00:00:02,000\nAnna: Monday.\n\n2\n00:00:02,000 --> 00:00:03,000\nNo, Tuesday.", "Anna: Monday.\nNo, Tuesday."},
		{"pasted", "", "1\n00:00:01,000 --> 00:00:02,000\nHi", "Hi"},
		{"no cues at all", "a.srt", "Only notes", "Only notes"},
	})
}

func TestNotUTF8(t *testing.T) {
	run(t, []sample{
		{"Windows-1252", "a.txt", "M\xfcller: \x84Montag\x93 \x96 5 \x80", "Müller: „Montag“ – 5 €"},
		{"UTF-16 little endian", "a.txt", "\xff\xfeM\x00\xfc\x00\r\x00\n\x00=\xd8\xa1\xdc", "Mü\n💡"},
		{"UTF-16 big endian", "a.txt", "\xfe\xff\x00M\x00\xfc", "Mü"},
		{"UTF-8 with a mark", "a.txt", "\xef\xbb\xbfMü", "Mü"},
		{"broken UTF-8 with a mark", "a.txt", "\xef\xbb\xbfM\xfc.", "M\uFFFD."},
	})
	for _, in := range []string{"M\x00\xfc\x00", "\x89PNG\r\n\x1a\n\x00\x00", "\xff\xfe\x00\x00M\x00\x00\x00"} {
		if got, err := Read("a.txt", []byte(in)); !errors.Is(err, ErrNotText) {
			t.Errorf("%q: got %q and error %v", in, got, err)
		}
	}
}

func TestEmptyFile(t *testing.T) {
	for _, tt := range []struct{ file, in string }{
		{"a.txt", ""}, {"a.md", " \r\n\t\n"}, {"a.txt", "\xef\xbb\xbf"}, {"a.txt", "\xff\xfe"}, {"", ""}, {"a.srt", ""},
		{"a.txt", "[00:00:01]\n00:00:02\n"},
		{"a.vtt", "WEBVTT\n\nNOTE nothing\n"},
		{"a.vtt", "WEBVTT\n\n00:01.000 --> 00:02.000\n<v Anna></v>\n"},
		{"a.srt", "1\n00:00:01,000 --> 00:00:02,000\n\n2\n00:00:02,000 --> 00:00:03,000\n"},
	} {
		if got, err := Read(tt.file, []byte(tt.in)); !errors.Is(err, ErrEmpty) {
			t.Errorf("%s %q: got %q and error %v", tt.file, tt.in, got, err)
		}
	}
}

func TestEnding(t *testing.T) {
	for _, file := range []string{"a.pdf", "a.docx", "a.mp3", "txt", "a.txt.exe", "a.txt/", strings.Repeat("a", 9)} {
		if got, err := Read(file, []byte("text")); !errors.Is(err, ErrEnding) {
			t.Errorf("%s: got %q and error %v", file, got, err)
		}
	}
}
