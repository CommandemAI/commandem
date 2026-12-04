package account

import (
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/safeerr"
)

func (s *Server) health(w http.ResponseWriter) {
	for _, check := range []struct{ path, reason string }{
		{s.c.DataDir, "data directory is not readable or writable"},
		{filepath.Join(s.c.DataDir, "accounts"), "accounts store is not readable or writable"},
	} {
		info, err := os.Stat(check.path)
		if err != nil || !info.IsDir() || !readWriteDir(check.path) {
			http.Error(w, check.reason, http.StatusServiceUnavailable)
			return
		}
	}
	if s.c.CheckSigningFiles != nil {
		if err := s.c.CheckSigningFiles(); err != nil {
			http.Error(w, "signing material: "+safeerr.Clean(err.Error(), "signing files unavailable or changed"), http.StatusServiceUnavailable)
			return
		}
	}
	if s.teams != nil {
		keys, err := readSigningKeys(s.teams.keys.path)
		if err != nil || !hasActiveSigningKey(keys) {
			http.Error(w, "signing material: team issuer key unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	s.signups.mu.Lock()
	s.signups.reset(s.c.Now())
	reason := s.signupPauseReason()
	s.signups.mu.Unlock()
	if reason != "" {
		w.Header().Set("Commandem-Signups-Paused", reason)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "ok\n")
}

func (s *Server) appleDomainAssociation(w http.ResponseWriter, r *http.Request) {
	path := s.c.AppleDomainAssociationFile
	if path != "" {
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() {
			file, err := os.Open(path)
			if err == nil {
				defer file.Close()
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				http.ServeContent(w, r, "", info.ModTime(), file)
				return
			}
		}
	}
	http.NotFound(w, r)
}

func hasActiveSigningKey(keys []*signingKey) bool {
	for _, key := range keys {
		if key.Retired == 0 {
			return true
		}
	}
	return false
}
