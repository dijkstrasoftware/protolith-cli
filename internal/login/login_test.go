package login

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestChallengeIsRFC7636(t *testing.T) {
	// RFC 7636, appendix B.
	got := Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if want := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"; got != want {
		t.Fatalf("Challenge = %q, want %q", got, want)
	}
}

func TestAuthorizeURLAsksForTheCLIWithPKCE(t *testing.T) {
	address := AuthorizeURL("https://protolith.systems/", "http://127.0.0.1:5000/callback", "s1", "c1")
	parsed, _ := url.Parse(address)
	query := parsed.Query()

	if parsed.Host != "protolith.systems" || parsed.Path != "/oauth/authorize" {
		t.Fatalf("address = %s", address)
	}
	for key, want := range map[string]string{
		"client_id": "protolith-cli", "redirect_uri": "http://127.0.0.1:5000/callback",
		"state": "s1", "code_challenge": "c1", "code_challenge_method": "S256", "scope": "openid",
	} {
		if query.Get(key) != want {
			t.Errorf("%s = %q, want %q", key, query.Get(key), want)
		}
	}
}

// answer is the browser coming back with the query; it gives the status shown.
func answer(handler http.Handler, query string) int {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/callback?"+query, nil))
	return recorder.Code
}

func TestCallbackTakesOneAnswerWithItsState(t *testing.T) {
	codes := make(chan result, 1)
	handler := callback("s1", codes)

	if status := answer(handler, "code=abc&state=s1"); status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if got := <-codes; got.err != nil || got.code != "abc" {
		t.Fatalf("got %+v", got)
	}

	// The login is done: another answer, even a good one, is not taken.
	if status := answer(handler, "code=def&state=s1"); status != http.StatusGone {
		t.Fatalf("second status = %d", status)
	}
	select {
	case got := <-codes:
		t.Fatalf("took a second answer: %+v", got)
	default:
	}
}

func TestCallbackRefusesAnotherStateOrNoCode(t *testing.T) {
	for query, says := range map[string]string{
		"code=abc&state=other":         "isn't this one",
		"error=access_denied&state=s1": "cancelled",
		"state=s1":                     "no code",
	} {
		codes := make(chan result, 1)
		if status := answer(callback("s1", codes), query); status != http.StatusBadRequest {
			t.Errorf("%s: status = %d", query, status)
		}
		if got := <-codes; got.err == nil || !strings.Contains(got.err.Error(), says) {
			t.Errorf("%s: got %+v, want an error saying %q", query, got, says)
		}
	}
}

func TestExchangeTradesTheCodeForACLIToken(t *testing.T) {
	var form url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		form = r.PostForm
		if form.Get("code") == "good" {
			w.Write([]byte(`{"access_token": "plc_token", "token_type": "Bearer"}`))
		} else {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error": "invalid_grant"}`))
		}
	}))
	defer server.Close()

	token, err := Exchange(server.URL, "test", "good", "http://127.0.0.1:1/callback", "verifier")
	if err != nil || token != "plc_token" {
		t.Fatalf("Exchange = %q, %v", token, err)
	}
	if form.Get("client_id") != ClientID || form.Get("code_verifier") != "verifier" || form.Get("device_name") == "" {
		t.Errorf("form = %v", form)
	}

	if _, err := Exchange(server.URL, "test", "bad", "http://127.0.0.1:1/callback", "verifier"); err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Errorf("bad code: err = %v", err)
	}
}
