package bldr

import (
	"fmt"
	"net"
	"net/http"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

// StartGitSmartHTTPServer starts a Git Smart HTTP Server.
// Pushing to the Git Server is not supported.
// Shallow clones are not supported.
// Not thread-safe.
func StartGitSmartHTTPServer(t *testing.T, repo *git.Repository, options ...func(*GitSmartHTTPServer)) string {
	listener, port := TCPPort(t).Listen("0")

	gitServer := NewGitSmartHTTPServer(listener, repo, options...)
	gitServer.Serve()
	t.Cleanup(gitServer.Close)

	return fmt.Sprintf("http://127.0.0.1:%s/", port)
}

type GitSmartHTTPServer struct {
	repo       *git.Repository
	listener   net.Listener
	httpServer *http.Server
	authUser   func(username, password string) bool
}

func NewGitSmartHTTPServer(listener net.Listener, repo *git.Repository, options ...func(*GitSmartHTTPServer)) *GitSmartHTTPServer {
	srvr := &GitSmartHTTPServer{
		repo:       repo,
		listener:   listener,
		httpServer: nil,
		authUser:   nil, // no auth
	}

	for _, opt := range options {
		opt(srvr)
	}

	return srvr
}

func WithGitBasicAuth(authUser func(username, password string) bool) func(*GitSmartHTTPServer) {
	return func(s *GitSmartHTTPServer) {
		s.authUser = authUser
	}
}

func (s *GitSmartHTTPServer) Serve() {
	// See https://git-scm.com/docs/http-protocol/2.34.0#_smart_clients
	mux := http.NewServeMux()
	mux.HandleFunc("/info/refs", s.requireAuth(s.handleAdvertizedRefs))
	mux.HandleFunc("/git-upload-pack", s.requireAuth(s.handleUploadPack))
	s.httpServer = &http.Server{Handler: mux}

	go func() { _ = s.httpServer.Serve(s.listener) }()
}

func (s *GitSmartHTTPServer) Close() {
	if s.httpServer != nil {
		_ = s.httpServer.Close()
	}
}

func (s *GitSmartHTTPServer) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Skip auth if no credentials are set
		if s.authUser == nil {
			next(w, r)
			return
		}

		username, password, ok := r.BasicAuth()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Basic realm="Git Repository"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		if !s.authUser(username, password) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Git Repository"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		next(w, r)
	}
}

func (s *GitSmartHTTPServer) handleAdvertizedRefs(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("service") != "git-upload-pack" {
		http.Error(w, `"Dumb" HTTP Git clients are not supported`, http.StatusNotImplemented)
		return
	}

	session, err := s.establishUploadPackSession()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to establish git-upload-pack session: %v", err), http.StatusInternalServerError)
		return
	}

	advRefs, err := session.AdvertisedReferencesContext(r.Context())
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to retrieve the advertised references: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Add("Content-Type", "application/x-git-upload-pack-advertisement")
	w.Header().Add("Cache-Control", "no-cache")
	advRefs.Prefix = append(advRefs.Prefix, []byte("# service=git-upload-pack"), pktline.Flush)
	err = advRefs.Encode(w)
	if err != nil {
		panic(err) // too late to write the error to the response
	}
}

func (s *GitSmartHTTPServer) handleUploadPack(w http.ResponseWriter, r *http.Request) {
	uploadReq := packp.NewUploadPackRequest()
	err := uploadReq.Decode(r.Body)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to decode HTTP request body: %v", err), http.StatusBadRequest)
		return
	}

	session, err := s.establishUploadPackSession()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to establish git-upload-pack session: %v", err), http.StatusInternalServerError)
		return
	}

	uploadResponse, err := session.UploadPack(r.Context(), uploadReq)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to upload pack: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Add("Content-Type", "application/x-git-upload-pack-result")
	w.Header().Add("Cache-Control", "no-cache")
	err = uploadResponse.Encode(w)
	if err != nil {
		panic(err) // too late to write the error to the response
	}
}

func (s *GitSmartHTTPServer) establishUploadPackSession() (transport.UploadPackSession, error) {
	endpoint, _ := transport.NewEndpoint("/")
	gitServer := server.NewServer(server.MapLoader{endpoint.String(): s.repo.Storer})
	return gitServer.NewUploadPackSession(endpoint, nil)
}
