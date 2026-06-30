package subgo

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestServer(t *testing.T, policy CleanupPolicy) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "nodes.json"))
	if err != nil {
		t.Fatal(err)
	}
	config := Config{
		SubscriptionToken: "subscription-secret",
		APIKey:            "management-secret",
		CleanupPolicy:     policy,
		MaxRequestBytes:   1 << 20,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	server := NewServer(config, store, logger)
	server.now = func() time.Time { return time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC) }
	return server, store
}

func request(t *testing.T, handler http.Handler, method, target, apiKey, contentType string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func TestAddListDeleteAndSubscription(t *testing.T) {
	server, _ := newTestServer(t, CleanupNever)
	handler := server.Handler()
	uri := "vless://user@example.com:443?security=tls#demo"
	body := strings.NewReader(`{"uri":"` + uri + `"}`)

	unauthorized := request(t, handler, http.MethodPost, "/api/nodes", "", "application/json", body)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.Code)
	}

	added := request(t, handler, http.MethodPost, "/api/nodes", "management-secret", "application/json", strings.NewReader(`{"uri":"`+uri+`"}`))
	if added.Code != http.StatusCreated {
		t.Fatalf("add status = %d, body = %s", added.Code, added.Body.String())
	}

	subscription := request(t, handler, http.MethodGet, "/c/?token=subscription-secret", "", "", nil)
	if subscription.Code != http.StatusOK {
		t.Fatalf("subscription status = %d", subscription.Code)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(subscription.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != uri {
		t.Fatalf("decoded subscription = %q", decoded)
	}

	list := request(t, handler, http.MethodGet, "/api/nodes", "management-secret", "", nil)
	var listed struct {
		Nodes []Node `json:"nodes"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Nodes) != 1 {
		t.Fatalf("listed nodes = %+v", listed.Nodes)
	}

	deleted := request(t, handler, http.MethodDelete, "/api/nodes/"+listed.Nodes[0].ID, "management-secret", "", nil)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", deleted.Code)
	}
}

func TestImportBase64AndOnImportReplacement(t *testing.T) {
	server, store := newTestServer(t, CleanupOnImport)
	if _, err := store.Import([]string{"vmess://old"}, false, time.Now()); err != nil {
		t.Fatal(err)
	}

	content := "vmess://new-one\ntrojan://password@example.com:443#new-two"
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	response := request(t, server.Handler(), http.MethodPost, "/api/import", "management-secret", "text/plain", bytes.NewBufferString(encoded))
	if response.Code != http.StatusOK {
		t.Fatalf("import status = %d, body = %s", response.Code, response.Body.String())
	}

	var result ImportResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Removed != 1 || result.Added != 2 || result.Total != 2 {
		t.Fatalf("unexpected import result: %+v", result)
	}
}

func TestJSONImportHonorsReplace(t *testing.T) {
	server, store := newTestServer(t, CleanupNever)
	if _, err := store.Import([]string{"vmess://old"}, false, time.Now()); err != nil {
		t.Fatal(err)
	}

	payload := `{"uris":["vmess://replacement"],"replace":true}`
	response := request(t, server.Handler(), http.MethodPost, "/api/import", "management-secret", "application/json", strings.NewReader(payload))
	if response.Code != http.StatusOK {
		t.Fatalf("import status = %d, body = %s", response.Code, response.Body.String())
	}
	if nodes := store.List(); len(nodes) != 1 || nodes[0].URI != "vmess://replacement" {
		t.Fatalf("replace produced nodes %+v", nodes)
	}
}

func TestRejectsUnsupportedURI(t *testing.T) {
	server, _ := newTestServer(t, CleanupNever)
	response := request(t, server.Handler(), http.MethodPost, "/api/nodes", "management-secret", "application/json", strings.NewReader(`{"uri":"ftp://example.com/node"}`))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}
