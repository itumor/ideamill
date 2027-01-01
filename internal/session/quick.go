package session

import "time"

// States of a run that goes from one message to a finished specification by itself.
const (
	QuickRunning = "running"
	QuickReady   = "ready"   // there is a plan with a specification; nothing is approved
	QuickDropped = "dropped" // the interview advised against the idea, so there is no plan of this run
	QuickFailed  = "failed"  // a step that is needed gave nothing
	QuickStopped = "stopped" // a person or the end of the program stopped it
)

// quickLatest is the only key of Session.Quick, Session.QuickInputs and Session.QuickText.
const quickLatest = "latest"

// Quick is such a run and how far it is.
type Quick struct {
	State  string      `json:"state"`
	Reason string      `json:"reason,omitempty"` // why it ended; empty while it runs and when it is ready
	Began  time.Time   `json:"began"`
	Ended  *time.Time  `json:"ended,omitempty"`
	Steps  []QuickStep `json:"steps"` // all of the run in their order, also those that did not begin
}

// QuickStep is one step of a run.
type QuickStep struct {
	Name  string     `json:"name"`
	Began *time.Time `json:"began,omitempty"`
	Ended *time.Time `json:"ended,omitempty"`
	Says  string     `json:"says"` // one sentence with the result or the problem; empty until the step ended
}

// LatestQuick returns the newest run, if there was one.
func (s *Session) LatestQuick() (Quick, bool) {
	run, ok := s.Quick[quickLatest]
	return run, ok
}

// SetQuick stores run in place of the one before.
func (s *Session) SetQuick(run Quick) { s.Quick = map[string]Quick{quickLatest: run} }

// QuickInput is what a run needs beside its state to go on after it ended.
type QuickInput struct {
	Text string `json:"text"` // what the person said
	Repo string `json:"repo"` // owner/name of the repo that the run reads; empty for none

	// Messages is how many messages the session had when the run began. So an interview is known that was stored just
	// before the program was cut off.
	Messages int `json:"messages"`

	// Plan is the hash of the plan that the run made last, or of the one before it. Another plan was made or changed by a person.
	Plan string `json:"plan_sha256"`
}

// LatestQuickInput returns the input of the newest run. A run of an older version has none.
func (s *Session) LatestQuickInput() (QuickInput, bool) {
	in, ok := s.QuickInputs[quickLatest]
	return in, ok
}

// SetQuickInput stores in in place of the one before.
func (s *Session) SetQuickInput(in QuickInput) {
	s.QuickInputs = map[string]QuickInput{quickLatest: in}
}

// SetQuickText stores what the person typed for the newest run in place of the text before.
func (s *Session) SetQuickText(text string) { s.QuickText = map[string]string{quickLatest: text} }
