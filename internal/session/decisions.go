package session

// Accepted is the list of decisions that the person accepted with one press in the chat. It is stored when the press arrives, so
// that the run can go on with it also after a break.
type Accepted struct {
	Answers     []AcceptedAnswer     `json:"answers"`
	Assumptions []AcceptedAssumption `json:"assumptions"`

	// Applied says that the plan and the brief have all of it. It is stored together with them, so nothing is applied twice.
	Applied bool `json:"applied"`
}

// AcceptedAnswer is the recommended answer to an open question, word for word as the card showed it.
type AcceptedAnswer struct {
	ID       string `json:"id"` // that package settle gives the question
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Reason   string `json:"reason"`
}

// AcceptedAssumption is an assumption that the person said is right.
type AcceptedAssumption struct {
	ID   string `json:"id"`   // the number of the statement
	Text string `json:"text"` // as it stands in the brief
}

// LatestAccepted returns what the newest run has to write into the plan. A run that began with a message has nothing.
func (s *Session) LatestAccepted() (Accepted, bool) {
	accepted, ok := s.Accepted[quickLatest]
	return accepted, ok
}

// SetAccepted stores accepted in place of the one before.
func (s *Session) SetAccepted(accepted Accepted) {
	accepted.Answers = append([]AcceptedAnswer{}, accepted.Answers...)
	accepted.Assumptions = append([]AcceptedAssumption{}, accepted.Assumptions...)
	s.Accepted = map[string]Accepted{quickLatest: accepted}
}

// DropAccepted forgets the list, because the newest run began with a message.
func (s *Session) DropAccepted() { s.Accepted = map[string]Accepted{} }
