# whisper.cpp server

MIT, <https://github.com/ggml-org/whisper.cpp>. Recorded with `whisper-server` from Homebrew on 2026-12-31.

```bash
whisper-server -m ggml-base.bin -l auto --port 8178
```

`POST /inference`, multipart: `file` (WAV, 16 kHz, mono, 16 bit), `response_format=json`, `language=auto` or a code such as `en`.

```text
200 application/json   {"text":" I want a page that shows the lunch menu of today.\n"}
400                    Invalid request          (plain text; for a file that is no WAV)
```

Trim the text. A long one has a line break after each segment, also in the middle of a sentence: turn each into one space. Other formats such as WebM need the server flag `--convert` and ffmpeg, so the page sends WAV.
A silent recording can give an empty text or something like `[BLANK_AUDIO]`: treat text that is only one pair of brackets as empty.
