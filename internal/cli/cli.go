// Package cli is the protolith command: logging in, connecting to a site, and
// running the studio Assistant's tools on it.
package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/dijkstrasoftware/protolith-cli/internal/api"
	"github.com/dijkstrasoftware/protolith-cli/internal/config"
	"github.com/spf13/cobra"
)

// Exit codes, as the man page says.
const (
	exitRefused      = 1
	exitUsage        = 2
	exitLoggedOut    = 3
	exitNotConnected = 4
)

const long = `protolith works on a Protolith site from the command line, with the tools and
the instructions of the studio's Assistant, as the account that logged in. It is
made for agents (Claude Code and others) as much as for people.

    protolith login              log in, in the browser
    protolith sites list         the sites you may build
    protolith connect <app>      work on one of them
    protolith instructions       how to work on it: read this first
    protolith call <tool> [json] run a tool

For agents: run protolith status to see the site and the environment, then
protolith instructions. They say what a site is made of and how to change it. Work
through protolith call; protolith tools lists the tools and their input. Writes run
at once, as the account that logged in.

Exit codes: 0 done; 1 the tool or Protolith said no (why, on stderr); 2 bad usage;
3 not logged in; 4 not connected to a site.`

// exitError is an error with the exit code it ends the command with.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

// Execute runs the command line and gives the exit code.
func Execute(version string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ran := false
	root := newRoot(version, stdin)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	// Cobra checks flags and arguments first: past them, a failure is the command's.
	root.PersistentPreRun = func(*cobra.Command, []string) { ran = true }

	err := root.Execute()
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, err.Error())

	var exit *exitError
	switch {
	case !ran:
		fmt.Fprintln(stderr, "See protolith --help.")
		return exitUsage
	case errors.As(err, &exit):
		return exit.code
	case errors.Is(err, api.ErrUnauthorized):
		return exitLoggedOut
	default:
		return exitRefused
	}
}

func newRoot(version string, stdin io.Reader) *cobra.Command {
	root := &cobra.Command{
		Use:           "protolith",
		Short:         "Work on a Protolith site with the studio Assistant's tools",
		Long:          long,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("protolith {{.Version}}\n")

	root.AddCommand(
		loginCommand(version),
		logoutCommand(version),
		whoamiCommand(version),
		sitesCommand(version),
		connectCommand(version),
		statusCommand(version),
		instructionsCommand(version),
		toolsCommand(version),
		callCommand(version, stdin),
		versionCommand(version),
		manCommand(),
	)
	return root
}

// session is the config and a client for its host, logged in.
func session(version string) (config.Config, *api.Client, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, nil, err
	}
	token, err := config.Token(cfg.Host)
	if err != nil {
		return cfg, nil, err
	}
	if token == "" {
		return cfg, nil, &exitError{exitLoggedOut, fmt.Errorf("not logged in to %s: run protolith login", cfg.Host)}
	}
	return cfg, api.New(cfg.Host, token, version), nil
}

// connected is the session, connected to a site.
func connected(version string) (config.Config, *api.Client, error) {
	cfg, client, err := session(version)
	if err == nil && cfg.Site == "" {
		err = &exitError{exitNotConnected, errors.New("not connected to a site: run protolith connect <app>; protolith sites list has them")}
	}
	return cfg, client, err
}
