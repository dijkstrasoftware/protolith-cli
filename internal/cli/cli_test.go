package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dijkstrasoftware/protolith-cli/internal/api"
	"github.com/dijkstrasoftware/protolith-cli/internal/config"
	"github.com/zalando/go-keyring"
)

// protolith is a Protolith that answers the CLI's API for one site, "shop", and
// says what it was asked.
func protolith(t *testing.T) (string, *[]string) {
	t.Helper()
	var asked []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tool        string          `json:"tool"`
			Input       json.RawMessage `json:"input"`
			Environment string          `json:"environment"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		asked = append(asked, r.URL.Path+" "+body.Tool+" "+body.Environment+" "+string(body.Input))

		switch {
		case r.Header.Get("Authorization") != "Bearer plc_t":
			w.WriteHeader(401)
		case r.URL.Path == "/api/cli/v1/sites":
			w.Write([]byte(`[{"slug": "shop", "name": "Shop", "development": true}]`))
		case body.Tool == "switch_environment":
			w.Write([]byte(`{"result": "Working in development now.", "environment": "development"}`))
		case body.Tool == "nope":
			w.WriteHeader(422)
			w.Write([]byte(`{"error": "There is no tool nope."}`))
		default:
			w.Write([]byte(`{"result": "[]"}`))
		}
	}))
	t.Cleanup(s.Close)
	return s.URL, &asked
}

func run(stdin string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Execute("test", args, strings.NewReader(stdin), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func setup(t *testing.T) (string, *[]string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	keyring.MockInit()
	host, asked := protolith(t)
	if err := config.Save(config.Config{Host: host, Environment: "production"}); err != nil {
		t.Fatal(err)
	}
	return host, asked
}

func TestNotLoggedInOrConnectedSaysSo(t *testing.T) {
	host, _ := setup(t)

	if code, _, stderr := run("", "call", "list_models"); code != exitLoggedOut || !strings.Contains(stderr, "protolith login") {
		t.Fatalf("logged out: %d %q", code, stderr)
	}

	config.SaveToken(host, "plc_t")
	if code, _, stderr := run("", "instructions"); code != exitNotConnected || !strings.Contains(stderr, "protolith connect") {
		t.Fatalf("not connected: %d %q", code, stderr)
	}

	config.SaveToken(host, "plc_gone")
	if code, _, _ := run("", "sites", "list"); code != exitLoggedOut {
		t.Fatalf("token the server doesn't know: %d", code)
	}
}

func TestCallsRunInTheConnectedEnvironment(t *testing.T) {
	host, asked := setup(t)
	config.SaveToken(host, "plc_t")

	if code, stdout, _ := run("", "connect", "SHOP"); code != 0 || !strings.Contains(stdout, "Connected to Shop (shop), production") {
		t.Fatalf("connect: %d %q", code, stdout)
	}

	if code, stdout, _ := run("", "call", "list_models"); code != 0 || stdout != "[]\n" {
		t.Fatalf("call: %d %q", code, stdout)
	}

	// The switch is kept: the next call runs in development.
	run("", "call", "switch_environment", `{"environment": "development"}`)
	run(`{"model": "lead"}`, "call", "query_records", "-")
	if last := (*asked)[len(*asked)-1]; last != `/api/cli/v1/sites/shop/call query_records development {"model":"lead"}` {
		t.Fatalf("last call = %q", last)
	}

	if code, stdout, stderr := run("", "call", "nope"); code != exitRefused || stdout != "" || !strings.Contains(stderr, "There is no tool nope.") {
		t.Fatalf("refused: %d %q %q", code, stdout, stderr)
	}

	if code, _, stderr := run("", "call", "list_models", "[1]"); code != exitUsage || !strings.Contains(stderr, "JSON object") {
		t.Fatalf("not an object: %d %q", code, stderr)
	}
}

func TestFindBySlugOrName(t *testing.T) {
	sites := []api.Site{{Slug: "shop", Name: "Shop"}, {Slug: "shop-eu", Name: "Shop"}, {Slug: "crm", Name: "Sales CRM"}}

	if site, err := find(sites, "crm"); err != nil || site.Slug != "crm" {
		t.Fatalf("by slug: %+v %v", site, err)
	}
	if site, err := find(sites, "sales crm"); err != nil || site.Slug != "crm" {
		t.Fatalf("by name: %+v %v", site, err)
	}
	if _, err := find(sites, "Shop"); err == nil || !strings.Contains(err.Error(), "shop, shop-eu") {
		t.Fatalf("two named so: %v", err)
	}
	if _, err := find(sites, "sales"); err == nil || !strings.Contains(err.Error(), "connect by slug: crm") {
		t.Fatalf("close: %v", err)
	}
}
