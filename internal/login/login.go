// Package login logs the CLI in through the browser: OAuth's authorization code flow
// with PKCE, Protolith sending the code back to a listener on 127.0.0.1 (RFC 8252).
package login

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ClientID is the CLI's client at Protolith.
const ClientID = "protolith-cli"

// Timeout is how long the CLI waits for the browser.
const Timeout = 5 * time.Minute

// Options say where to log in, and how to show the address.
type Options struct {
	Host      string
	UserAgent string
	// OpenBrowser opens the address; nil to only print it.
	OpenBrowser func(string) error
	// Print says what the person needs to know (the address, while waiting).
	Print func(string)
}

// Login runs the flow and gives the CLI token.
func Login(ctx context.Context, opts Options) (string, error) {
	verifier, err := random()
	if err != nil {
		return "", err
	}
	state, err := random()
	if err != nil {
		return "", err
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("could not listen for the browser: %w", err)
	}
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", listener.Addr().(*net.TCPAddr).Port)
	address := AuthorizeURL(opts.Host, redirect, state, Challenge(verifier))

	codes := make(chan result, 1)
	server := &http.Server{Handler: callback(state, codes)}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	opts.Print("Log in in your browser:\n\n  " + address + "\n")
	if opts.OpenBrowser != nil {
		if err := opts.OpenBrowser(address); err != nil {
			opts.Print("Could not open a browser; open the address above.")
		}
	}

	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()

	select {
	case got := <-codes:
		if got.err != nil {
			return "", got.err
		}
		return Exchange(opts.Host, opts.UserAgent, got.code, redirect, verifier)
	case <-ctx.Done():
		return "", errors.New("gave up waiting for the browser")
	}
}

type result struct {
	code string
	err  error
}

// callback takes one answer from the browser: the code, if the state is ours. The
// browser may ask twice at once; the first is the answer.
func callback(state string, codes chan<- result) http.Handler {
	var mu sync.Mutex
	answered := false
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		mu.Lock()
		defer mu.Unlock()
		if answered {
			http.Error(w, "This login is done.", http.StatusGone)
			return
		}

		var got result
		switch {
		case query.Get("state") != state:
			got.err = errors.New("the browser sent back a login that isn't this one; run protolith login again")
		case query.Get("error") == "access_denied":
			got.err = errors.New("the login was cancelled in the browser")
		case query.Get("error") != "":
			got.err = fmt.Errorf("Protolith said no: %s", query.Get("error"))
		case query.Get("code") == "":
			got.err = errors.New("the browser sent back no code")
		default:
			got.code = query.Get("code")
		}

		answered = true
		if got.err != nil {
			http.Error(w, got.err.Error(), http.StatusBadRequest)
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, page)
		}
		codes <- got
	})
	return mux
}

const page = `<!doctype html><meta charset="utf-8"><title>Protolith CLI</title>
<body style="font: 15px system-ui; display: grid; place-items: center; height: 90vh">
<p>The Protolith CLI is logged in. You can close this tab.</p>`

// AuthorizeURL is where the browser logs in.
func AuthorizeURL(host, redirect, state, challenge string) string {
	query := url.Values{
		"response_type":         {"code"},
		"client_id":             {ClientID},
		"redirect_uri":          {redirect},
		"scope":                 {"openid"},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return strings.TrimRight(host, "/") + "/oauth/authorize?" + query.Encode()
}

// Exchange trades the code for the CLI token, naming this computer.
func Exchange(host, userAgent, code, redirect, verifier string) (string, error) {
	device, _ := os.Hostname()
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {ClientID},
		"redirect_uri":  {redirect},
		"code_verifier": {verifier},
		"device_name":   {device},
	}

	req, err := http.NewRequest("POST", strings.TrimRight(host, "/")+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)

	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("could not reach %s: %w", host, err)
	}
	defer resp.Body.Close()

	var answer struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		return "", fmt.Errorf("Protolith answered %s", resp.Status)
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(answer.AccessToken, "plc_") {
		return "", fmt.Errorf("Protolith did not log the CLI in: %s", answer.Error)
	}
	return answer.AccessToken, nil
}

// Challenge is PKCE's S256 of a verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// random is 32 random bytes, base64url: a verifier, or a state.
func random() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

// OpenBrowser opens the address in the default browser.
func OpenBrowser(address string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", address).Start()
	default:
		return exec.Command("xdg-open", address).Start()
	}
}
