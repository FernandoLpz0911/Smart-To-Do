package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/FernandoLpz0911/smart-to-do/internal/store"
	"github.com/FernandoLpz0911/smart-to-do/migrations"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run the HTTP tests")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(New(db, nil))
	t.Cleanup(func() { ts.Close(); db.Close() })
	return ts
}

func do(t *testing.T, method, url, token, idemKey string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	return resp, out
}

func TestHTTPFlow(t *testing.T) {
	ts := newTestServer(t)
	email := "http" + time.Now().Format("150405.000000000") + "@test.local"

	resp, _ := do(t, "POST", ts.URL+"/signup", "", "", map[string]any{"email": email, "password": "password123", "time_zone": "America/Chicago"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("signup status %d", resp.StatusCode)
	}

	resp, body := do(t, "POST", ts.URL+"/login", "", "", map[string]any{"email": email, "password": "password123"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status %d", resp.StatusCode)
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatal("no token")
	}

	// Add without a key is refused, with the shared error shape.
	resp, body = do(t, "POST", ts.URL+"/tasks", token, "", map[string]any{"text": "buy milk"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing key status %d", resp.StatusCode)
	}
	if code := errorCode(body); code != "no_key" {
		t.Fatalf("missing key code %q", code)
	}

	// Add with a key, then the same key again: one task.
	resp, body = do(t, "POST", ts.URL+"/tasks", token, "abc", map[string]any{"text": "buy milk"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add status %d", resp.StatusCode)
	}
	firstID := body["id"]
	resp, body = do(t, "POST", ts.URL+"/tasks", token, "abc", map[string]any{"text": "buy milk"})
	if resp.StatusCode != http.StatusCreated || body["id"] != firstID {
		t.Fatalf("replay status %d id %v want %v", resp.StatusCode, body["id"], firstID)
	}

	// Same key, different body: refused.
	resp, body = do(t, "POST", ts.URL+"/tasks", token, "abc", map[string]any{"text": "something else"})
	if resp.StatusCode != http.StatusConflict || errorCode(body) != "key_reused" {
		t.Fatalf("reuse status %d code %q", resp.StatusCode, errorCode(body))
	}

	// No token is unauthorized.
	resp, _ = do(t, "GET", ts.URL+"/today", "", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token status %d", resp.StatusCode)
	}
}

func errorCode(body map[string]any) string {
	e, ok := body["error"].(map[string]any)
	if !ok {
		return ""
	}
	c, _ := e["code"].(string)
	return c
}
