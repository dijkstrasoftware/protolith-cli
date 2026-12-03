// Package api calls Protolith's API for the CLI (/api/cli/v1), as the account a CLI
// login is for.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// ErrUnauthorized is a token that is gone, ran out, or was never given: log in again.
var ErrUnauthorized = errors.New("not logged in: run protolith login")

// Error is what the server said no with: a tool that refused, a site that isn't
// one the account builds, too many calls.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Client calls one host with one token.
type Client struct {
	Host    string
	Token   string
	Version string
	HTTP    *http.Client
}

// New is a client for the host with the token.
func New(host, token, version string) *Client {
	return &Client{
		Host:    strings.TrimRight(host, "/"),
		Token:   token,
		Version: version,
		HTTP:    &http.Client{Timeout: 2 * time.Minute},
	}
}

// UserAgent is how the CLI names itself to the server.
func UserAgent(version string) string {
	return fmt.Sprintf("protolith-cli/%s (%s/%s)", version, runtime.GOOS, runtime.GOARCH)
}

// Me is who the token is for.
type Me struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// Site is a site the account may build.
type Site struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Development bool   `json:"development"`
}

// Tool is one of the Assistant's tools.
type Tool struct {
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Result is what a tool answered: its JSON as text, and for switch_environment the
// environment to keep.
type Result struct {
	Result      string `json:"result"`
	Environment string `json:"environment"`
}

func (c *Client) Me() (Me, error) {
	var me Me
	return me, c.do("GET", "/me", nil, &me)
}

// Logout ends this login on the server.
func (c *Client) Logout() error { return c.do("DELETE", "/session", nil, nil) }

func (c *Client) Sites() ([]Site, error) {
	var sites []Site
	return sites, c.do("GET", "/sites", nil, &sites)
}

func (c *Client) Tools() ([]Tool, error) {
	var tools []Tool
	return tools, c.do("GET", "/tools", nil, &tools)
}

// Instructions are the site's instructions for an agent, in the environment.
func (c *Client) Instructions(site, environment string) (string, error) {
	var text string
	path := "/sites/" + url.PathEscape(site) + "/instructions?environment=" + url.QueryEscape(environment)
	return text, c.do("GET", path, nil, &text)
}

// Call runs a tool on the site, in the environment, with the input (a JSON object).
func (c *Client) Call(site, environment, tool string, input json.RawMessage) (Result, error) {
	var result Result
	body := map[string]any{"tool": tool, "input": input, "environment": environment}
	return result, c.do("POST", "/sites/"+url.PathEscape(site)+"/call", body, &result)
}

// do sends the request and reads the answer into out: JSON, or the text itself
// when out is a *string.
func (c *Client) do(method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequest(method, c.Host+"/api/cli/v1"+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", UserAgent(c.Version))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", c.Host, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	case resp.StatusCode >= 400:
		var answer struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &answer) != nil || answer.Error == "" {
			answer.Error = fmt.Sprintf("%s %s: %s", method, path, resp.Status)
		}
		return &Error{Status: resp.StatusCode, Message: answer.Error}
	case out == nil:
		return nil
	}

	if text, ok := out.(*string); ok {
		*text = string(data)
		return nil
	}
	return json.Unmarshal(data, out)
}
