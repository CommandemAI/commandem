package account

import "net/http"

// teams is organizations, invites and the OIDC issuer. Stub until built.
type teams struct{}

func openTeams(s *Server, mux *http.ServeMux) (*teams, error) { return &teams{}, nil }
func (t *teams) close()                                       {}
func (t *teams) leaveAll(a *Account) error                    { return nil }
