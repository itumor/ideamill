package server

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	defaultMode = "guided"
	maxTitle    = 200 // characters; the page has the same limit
)

const howToWriteRepo = "Write the repo as owner/name, or a project on GitLab as gitlab.com/group/project, or one in Jira as jira:example.atlassian.net/KEY."

// repoName is owner/name on GitHub. The name "." or ".." is refused separately.
var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

func init() {
	register(func(s *Server) {
		s.handle("GET /api/sessions", s.listSessions)
		s.handle("POST /api/sessions", s.createSession)
		s.handle("GET /api/sessions/{id}", s.getSession)
		s.handle("PATCH /api/sessions/{id}", s.changeSession)
	})
}

// sessionEntry is a session in the list: what the side of the page needs.
type sessionEntry struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Stage    string    `json:"stage"`
	Mode     string    `json:"mode"`
	Repo     string    `json:"repo,omitempty"`
	Archived bool      `json:"archived,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`

	// QuickState is the state of the newest run that began with one message. It is not named quick, because that is a map
	// in the session itself.
	QuickState string `json:"quick_state,omitempty"`
}

// sessions returns the only Store of this server and opens it at the first use.
// A failure is not kept, so the next request tries again.
func (s *Server) sessions() (*session.Store, error) {
	s.storeMu.Lock()
	defer s.storeMu.Unlock()
	if s.store == nil {
		store, err := session.NewStore(s.cfg.Data)
		if err != nil {
			return nil, err
		}
		s.store = store
	}
	return s.store, nil
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	working := s.quicksNow() // before the files are read, as in getQuick
	list, err := store.List()
	if list == nil && err != nil {
		writeSessionError(w, err)
		return
	}
	if err != nil {
		// One broken file must not hide the good sessions.
		log.Printf("list sessions: %v", err)
	}
	entries := make([]sessionEntry, 0, len(list))
	for _, v := range list {
		entries = append(entries, sessionEntry{
			ID: v.ID, Title: v.Title, Stage: v.Stage, Mode: v.Mode, Repo: v.Repo,
			Archived: v.Archived, Created: v.Created, Updated: v.Updated,
			QuickState: s.quickState(v, working[v.ID]),
		})
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string `json:"title"`
		Mode  string `json:"mode"`
		Repo  string `json:"repo"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Mode == "" {
		in.Mode = defaultMode
	}
	in.Title = strings.TrimSpace(in.Title)
	if problem := checkSession(&in.Title, &in.Mode, &in.Repo); problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Create(in.Title, in.Mode, in.Repo)
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Get(r.PathValue("id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) changeSession(w http.ResponseWriter, r *http.Request) {
	// A field that is missing stays as it is.
	var in struct {
		Title    *string `json:"title"`
		Mode     *string `json:"mode"`
		Repo     *string `json:"repo"`
		Archived *bool   `json:"archived"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Title == nil && in.Mode == nil && in.Repo == nil && in.Archived == nil {
		writeError(w, http.StatusBadRequest, "Send at least one of title, mode, repo and archived.")
		return
	}
	if in.Title != nil {
		*in.Title = strings.TrimSpace(*in.Title)
	}
	if problem := checkSession(in.Title, in.Mode, in.Repo); problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	sess, err := store.Update(r.PathValue("id"), func(v *session.Session) error {
		set(&v.Title, in.Title)
		set(&v.Mode, in.Mode)
		set(&v.Repo, in.Repo)
		set(&v.Archived, in.Archived)
		return nil
	})
	if err != nil {
		writeSessionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func set[T any](field, value *T) {
	if value != nil {
		*field = *value
	}
}

// checkSession checks the values that are not nil. It returns the sentence for
// the person, or "" if all are good.
func checkSession(title, mode, repo *string) string {
	if title != nil && *title == "" {
		return "Give the session a name."
	}
	if title != nil && utf8.RuneCountInString(*title) > maxTitle {
		return "Use a shorter name: at most 200 characters."
	}
	if mode != nil {
		switch *mode {
		case "guided", "assisted", "autonomous":
		default:
			return "Use one of the modes guided, assisted and autonomous."
		}
	}
	if repo != nil && *repo != "" {
		onGitHub := repoName.MatchString(*repo) && !strings.HasSuffix(*repo, "/.") && !strings.HasSuffix(*repo, "/..")
		if !onGitHub && !issue.IsGitLab(*repo) && !issue.IsJira(*repo) {
			return howToWriteRepo
		}
	}
	return ""
}

// writeSessionError answers an error of the Store. The browser does not see the
// details, because they hold paths of this machine.
func writeSessionError(w http.ResponseWriter, err error) {
	if errors.Is(err, session.ErrNotFound) || errors.Is(err, session.ErrBadID) {
		writeError(w, http.StatusNotFound, "Choose a session from the list: this one does not exist.")
		return
	}
	log.Printf("sessions: %v", err)
	writeError(w, http.StatusInternalServerError, "Look at the output of Ideamill: the session files could not be used.")
}
