package server

import (
	"fmt"
	"log"
	"strings"

	"github.com/itumor/ideamill/internal/tracker/jira"
)

var placeJira = place{name: "Jira", variable: jira.TokenVariable, jira: true}

func init() {
	register(func(s *Server) {
		s.openJira = func() (*jira.Client, error) {
			return jira.NewFromEnv(jira.WithBaseURL(s.cfg.JiraURL), jira.WithCertificate(s.cfg.JiraCA))
		}
	})
}

// otherJira returns the sentence for a project that is not on the Jira server of the settings, or "".
func (s *Server) otherJira(repo string) string {
	if s.cfg.JiraURL == "" {
		return "Set --jira-url to the address of your Jira and start Ideamill again: Ideamill knows no Jira server."
	}
	name, err := jira.ServerName(s.cfg.JiraURL)
	if err != nil {
		log.Printf("%v", err) // Run refuses such an address
		return "Check --jira-url and start Ideamill again: it is not an address that can be used."
	}
	if strings.EqualFold(repo[:strings.LastIndex(repo, "/")], name) {
		return ""
	}
	return fmt.Sprintf("Write the project as %s/KEY, or start Ideamill with another --jira-url: this project is on another server.", name)
}
