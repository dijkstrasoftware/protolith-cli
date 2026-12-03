package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// reply is what the test server answers a request with.
type reply struct {
	status int
	body   string
}

// server answers "METHOD /path" with its reply, and keeps the last request.
func server(t *testing.T, answers map[string]reply) (*Client, *http.Request, *string) {
	t.Helper()
	var last http.Request
	var body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		last, body = *r, string(data)
		answer, ok := answers[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(answer.status)
		w.Write([]byte(answer.body))
	}))
	t.Cleanup(s.Close)
	return New(s.URL, "plc_t", "1.0.0"), &last, &body
}

func TestCallSendsTheToolAndReadsItsResult(t *testing.T) {
	client, last, body := server(t, map[string]reply{
		"POST /api/cli/v1/sites/shop/call": {200, `{"result": "[{\"name\":\"lead\"}]"}`},
	})

	result, err := client.Call("shop", "production", "list_models", json.RawMessage(`{"a":1}`))
	if err != nil || result.Result != `[{"name":"lead"}]` {
		t.Fatalf("Call = %+v, %v", result, err)
	}
	if last.Header.Get("Authorization") != "Bearer plc_t" || !strings.HasPrefix(last.Header.Get("User-Agent"), "protolith-cli/1.0.0 (") {
		t.Errorf("headers = %v", last.Header)
	}

	var sent map[string]any
	json.Unmarshal([]byte(*body), &sent)
	if sent["tool"] != "list_models" || sent["environment"] != "production" || sent["input"].(map[string]any)["a"] != 1.0 {
		t.Errorf("body = %s", *body)
	}
}

func TestErrorsSayWhy(t *testing.T) {
	client, _, _ := server(t, map[string]reply{
		"GET /api/cli/v1/me":               {401, `{"error": "Not logged in"}`},
		"POST /api/cli/v1/sites/shop/call": {422, `{"error": "There is no tool nope."}`},
		"GET /api/cli/v1/sites":            {502, `<html>bad gateway</html>`},
	})

	if _, err := client.Me(); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("401: err = %v", err)
	}

	_, err := client.Call("shop", "production", "nope", json.RawMessage(`{}`))
	var refused *Error
	if !errors.As(err, &refused) || refused.Status != 422 || refused.Message != "There is no tool nope." {
		t.Errorf("422: err = %#v", err)
	}

	if _, err := client.Sites(); err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("502 without JSON: err = %v", err)
	}
}

func TestInstructionsAreText(t *testing.T) {
	client, last, _ := server(t, map[string]reply{
		"GET /api/cli/v1/sites/shop/instructions": {200, "You work on the Protolith site \"Shop\"."},
	})

	text, err := client.Instructions("shop", "development")
	if err != nil || text != `You work on the Protolith site "Shop".` {
		t.Fatalf("Instructions = %q, %v", text, err)
	}
	if last.URL.Query().Get("environment") != "development" {
		t.Errorf("query = %s", last.URL.RawQuery)
	}
}
