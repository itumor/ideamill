package session

// Who gave an answer, see Settled.By.
const (
	ByPerson   = "person"
	ByIdeamill = "ideamill"
)

// Settled is the answer to a question that the plan or improving had left open.
type Settled struct {
	Question string `json:"question"` // in plain words, as the person sees it
	Answer   string `json:"answer"`
	By       string `json:"by"`     // ByPerson or ByIdeamill
	Reason   string `json:"reason"` // why this answer; empty if a person gave none
}
