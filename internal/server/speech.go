package server

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/itumor/ideamill/internal/speech"
)

const (
	maxRecording = 25 << 20
	maxEnvelope  = 64 << 10 // what multipart adds around the recording

	uploadTimeout = 2 * time.Minute
	answerTimeout = speech.Timeout + time.Minute
)

func init() {
	register(func(s *Server) {
		// Run has refused a wrong address already. Without Run it means no speech.
		if c, err := newSpeech(s.cfg); err == nil {
			s.speech = c
		}
		s.handleLimit("POST /api/transcribe", maxRecording+maxEnvelope, s.transcribe)
	})
}

// newSpeech returns nil without an error if no whisper server is configured.
func newSpeech(cfg Config) (*speech.Client, error) {
	if cfg.Whisper == "" {
		return nil, nil
	}
	c, err := speech.New(cfg.Whisper, cfg.WhisperRemote)
	if errors.Is(err, speech.ErrRemote) {
		return nil, fmt.Errorf("check --whisper: %w; set --whisper-remote to send recordings there", err)
	}
	if err != nil {
		return nil, fmt.Errorf("check --whisper: %w", err)
	}
	return c, nil
}

// transcribe keeps the recording in memory only and never logs it or its text.
func (s *Server) transcribe(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w, uploadTimeout)
	wav, ok := readRecording(w, r)
	if !ok {
		return
	}
	if s.speech == nil {
		writeError(w, http.StatusServiceUnavailable,
			"Set --whisper to the address of a speech server and start it: "+speech.StartCommand)
		return
	}
	extendDeadlines(w, answerTimeout)
	text, err := s.speech.Transcribe(r.Context(), wav)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]string{"text": text})
	case errors.Is(err, speech.ErrNotWAV):
		writeError(w, http.StatusBadRequest, "Send the recording as a WAV file with 16 kHz, mono and 16 bit.")
	case errors.Is(err, speech.ErrAway):
		writeError(w, http.StatusServiceUnavailable, fmt.Sprintf(
			"Start the speech server that Ideamill expects at %s and try again: %s", s.speech.Address(), speech.StartCommand))
	case errors.Is(err, speech.ErrTimeout):
		writeError(w, http.StatusGatewayTimeout, "Send a shorter recording: the speech server took too long.")
	default:
		if r.Context().Err() == nil {
			log.Printf("transcribe: %v", err) // the errors of speech hold no content
		}
		writeError(w, http.StatusBadGateway, "Look at the output of the speech server: it could not handle the recording.")
	}
}

// readRecording returns the field file. If it returns false, the error is
// answered. It reads the parts itself because the form functions of net/http
// can write a file to the disk.
func readRecording(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	wav, err := recording(r)
	var tooLarge *http.MaxBytesError
	switch {
	case err == nil:
		return wav, true
	case errors.Is(err, errRecordingTooLarge), errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "Send a recording of at most 25 MB.")
	default:
		writeError(w, http.StatusBadRequest, "Send the recording as multipart/form-data in the field file.")
	}
	return nil, false
}

var (
	errRecordingTooLarge = errors.New("the recording is too large")
	errNoRecording       = errors.New("the field file is missing")
)

func recording(r *http.Request) ([]byte, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	var wav []byte
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() != "file" || wav != nil {
			continue // NextPart skips the content
		}
		wav, err = io.ReadAll(io.LimitReader(part, maxRecording+1))
		if err != nil {
			return nil, err
		}
		if len(wav) > maxRecording {
			return nil, errRecordingTooLarge
		}
	}
	// Only after the end of the body does net/http notice that the browser left.
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return nil, err
	}
	if wav == nil {
		return nil, errNoRecording
	}
	return wav, nil
}

// extendDeadlines gives this request d from now. The read deadline counts while
// the handler works too: when it passes, net/http ends the context of the request.
func extendDeadlines(w http.ResponseWriter, d time.Duration) {
	c := http.NewResponseController(w)
	end := time.Now().Add(d)
	// An error means a connection that is gone or a recorder in a test.
	_ = c.SetReadDeadline(end)
	_ = c.SetWriteDeadline(end)
}
