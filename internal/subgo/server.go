package subgo

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var allowedSchemes = map[string]bool{
	"vmess": true, "vless": true, "trojan": true,
	"ss": true, "ssr": true, "socks": true,
	"http": true, "https": true, "hysteria2": true, "tuic": true,
}

type Server struct {
	config Config
	store  *Store
	logger *slog.Logger
	now    func() time.Time
	Mux    *http.ServeMux
}

func NewServer(config Config, store *Store, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{config: config, store: store, logger: logger, now: time.Now, Mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) routes() {
	s.Mux.HandleFunc("GET /healthz", s.handleHealth)
	s.Mux.HandleFunc("GET /c", s.handleSubscription)
	s.Mux.HandleFunc("GET /c/", s.handleSubscription)
	s.Mux.HandleFunc("GET /sub/{token}", s.handleSubscription)
	s.Mux.Handle("GET /api/nodes", s.requireAPIKey(http.HandlerFunc(s.handleListNodes)))
	s.Mux.Handle("POST /api/nodes", s.requireAPIKey(http.HandlerFunc(s.handleAddNode)))
	s.Mux.Handle("DELETE /api/nodes", s.requireAPIKey(http.HandlerFunc(s.handleDeleteAll)))
	s.Mux.Handle("DELETE /api/nodes/{id}", s.requireAPIKey(http.HandlerFunc(s.handleDeleteNode)))
	s.Mux.Handle("POST /api/import", s.requireAPIKey(http.HandlerFunc(s.handleImport)))
}

func (s *Server) Handler() http.Handler {
	return s.recoverPanic(s.logRequest(s.Mux))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "nodes": len(s.store.List())})
}

func (s *Server) handleSubscription(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		token = r.PathValue("token")
	}
	if !secureEqual(token, s.config.SubscriptionToken) {
		writeError(w, http.StatusNotFound, "subscription not found")
		return
	}

	nodes := s.store.List()
	uris := make([]string, 0, len(nodes))
	for _, node := range nodes {
		uris = append(uris, node.URI)
	}
	content := strings.Join(uris, "\n")
	if r.URL.Query().Get("format") != "raw" {
		content = base64.StdEncoding.EncodeToString([]byte(content))
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Profile-Update-Interval", "1")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, content+"\n")
}

func (s *Server) handleListNodes(w http.ResponseWriter, _ *http.Request) {
	nodes := s.store.List()
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "total": len(nodes)})
}

func (s *Server) handleAddNode(w http.ResponseWriter, r *http.Request) {
	var request struct {
		URI string `json:"uri"`
	}
	if err := s.decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	uri, err := normalizeURI(request.URI)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.store.Import([]string{uri}, false, s.now())
	if err != nil {
		s.internalError(w, err)
		return
	}
	status := http.StatusCreated
	if result.Added == 0 {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	uris, requestedReplace, err := s.readImport(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	replace := requestedReplace || s.config.CleanupPolicy == CleanupOnImport
	result, err := s.store.Import(uris, replace, s.now())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.store.Delete(r.PathValue("id"))
	if err != nil {
		s.internalError(w, err)
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteAll(w http.ResponseWriter, _ *http.Request) {
	deleted, err := s.store.DeleteAll()
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": deleted})
}

func (s *Server) readImport(w http.ResponseWriter, r *http.Request) ([]string, bool, error) {
	r.Body = http.MaxBytesReader(w, r.Body, s.config.MaxRequestBytes)
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	var content string
	replace := false
	if strings.Contains(contentType, "application/json") {
		var request struct {
			URIs    []string `json:"uris"`
			Content string   `json:"content"`
			Replace bool     `json:"replace"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			return nil, false, fmt.Errorf("invalid JSON: %w", err)
		}
		replace = request.Replace
		if len(request.URIs) > 0 {
			uris, err := normalizeURIs(request.URIs)
			return uris, replace, err
		}
		content = request.Content
	} else {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, false, fmt.Errorf("read request: %w", err)
		}
		content = string(data)
		replace = parseBool(r.URL.Query().Get("replace"))
	}

	uris, err := parseSubscription(content)
	if err != nil {
		return nil, false, err
	}
	return uris, replace, nil
}

func normalizeURIs(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	for index, value := range values {
		uri, err := normalizeURI(value)
		if err != nil {
			return nil, fmt.Errorf("uri %d: %w", index+1, err)
		}
		result = append(result, uri)
	}
	if len(result) == 0 {
		return nil, errors.New("no node URI supplied")
	}
	return result, nil
}

func parseSubscription(content string) ([]string, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, errors.New("no node URI supplied")
	}
	if !strings.Contains(content, "://") {
		compact := strings.Join(strings.Fields(content), "")
		decoded, err := base64.StdEncoding.DecodeString(compact)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(compact)
		}
		if err != nil {
			return nil, errors.New("content is neither node URIs nor a Base64 subscription")
		}
		content = string(decoded)
	}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	values := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			values = append(values, line)
		}
	}
	result, err := normalizeURIs(values)
	return result, err
}

func normalizeURI(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("node URI is empty")
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", errors.New("node URI contains invalid control characters")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" {
		return "", errors.New("invalid node URI")
	}
	if !allowedSchemes[strings.ToLower(parsed.Scheme)] {
		return "", fmt.Errorf("unsupported node scheme %q", parsed.Scheme)
	}
	return value, nil
}

func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, s.config.MaxRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func (s *Server) requireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if key == "" {
			key = r.Header.Get("X-API-Key")
		}
		if !secureEqual(key, s.config.APIKey) {
			writeError(w, http.StatusUnauthorized, "invalid API key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		s.logger.Info("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(started))
	})
}

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("request panic", "error", recovered)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.logger.Error("request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func secureEqual(left, right string) bool {
	return len(left) == len(right) && subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func parseBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
