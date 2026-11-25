package main

// Account device linking, the Mac's web surface (see link.go and
// internal/devicelink). These three routes are unauthenticated BY DESIGN, like
// /api/pair: a phone has no token yet. What stands in for one is a signed
// assertion from the account service for THIS Mac's own account, proof the
// phone holds its device key, and the owner's click on the Mac. Every route
// is inert unless the owner turned linking on, rate-limited more tightly than
// the rest, and answers every verification failure with the same words.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/devicelink"
)

const linkRoutePrefix = "/api/link/"

func (s *webServer) handleLink(w http.ResponseWriter, r *http.Request) {
	if s.link == nil {
		s.link = newLinker()
	}
	if !s.linkLimiter.allow(webRemoteIP(r), time.Now()) {
		http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
		return
	}
	switch r.URL.Path {
	case linkRoutePrefix + "challenge":
		s.handleLinkChallenge(w)
	case linkRoutePrefix + "request":
		s.handleLinkRequest(w, r)
	case linkRoutePrefix + "poll":
		s.handleLinkPoll(w, r)
	default:
		http.NotFound(w, r)
	}
}

func linkRefused(w http.ResponseWriter, err error) {
	switch err {
	case devicelink.ErrNotEnabled, devicelink.ErrSignedOut:
		http.Error(w, `{"error":"account linking is not available on this Mac"}`, http.StatusForbidden)
	case devicelink.ErrTooManyPending:
		http.Error(w, `{"error":"too many link requests are waiting; ask the owner to answer them"}`, http.StatusTooManyRequests)
	default:
		http.Error(w, `{"error":"link refused"}`, http.StatusForbidden)
	}
}

func (s *webServer) handleLinkChallenge(w http.ResponseWriter) {
	nonce, ttl, err := s.link.Challenge()
	if err != nil {
		linkRefused(w, err)
		return
	}
	writeJSON(w, contract.LinkChallengeResponse{SchemaVersion: devicelink.Schema, Nonce: nonce, ExpiresIn: int(ttl.Seconds()),
		Audience: s.link.LoadConfig().MacDeviceID})
}

func (s *webServer) handleLinkRequest(w http.ResponseWriter, r *http.Request) {
	body, ok := readBoundedWebBody(w, r, maxWebPairBodyBytes)
	if !ok {
		return
	}
	var req contract.LinkRequest
	if json.Unmarshal(body, &req) != nil {
		http.Error(w, `{"error":"invalid link request"}`, http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	id, secret, err := s.link.Submit(ctx, devicelink.RequestInput{Assertion: req.Assertion, PublicKey: req.PublicKey, Nonce: req.Nonce, Proof: req.Proof})
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: link request refused: %v\n", err)
		linkRefused(w, err)
		return
	}
	writeJSON(w, contract.LinkRequestResponse{SchemaVersion: devicelink.Schema, RequestID: id, PollSecret: secret, Status: "pending", ExpiresIn: 300})
}

func (s *webServer) handleLinkPoll(w http.ResponseWriter, r *http.Request) {
	body, ok := readBoundedWebBody(w, r, maxWebPairBodyBytes)
	if !ok {
		return
	}
	var req contract.LinkPollRequest
	if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.PollSecret) == "" {
		http.Error(w, `{"error":"invalid link request"}`, http.StatusBadRequest)
		return
	}
	res, err := s.link.Poll(strings.TrimSpace(req.PollSecret), func(name, scope string) (string, string, error) {
		return mintDeviceTokenWithScope(name, scope)
	})
	if err != nil {
		http.Error(w, `{"error":"could not complete the link"}`, http.StatusInternalServerError)
		return
	}
	out := contract.LinkPollResponse{SchemaVersion: devicelink.Schema, Status: res.Status}
	if res.Status == "allowed" {
		out.Token, out.Name, out.Scope, out.AllowDispatch = res.Token, res.Name, res.Scope, s.cfg.AllowDispatch
	}
	writeJSON(w, out)
}
