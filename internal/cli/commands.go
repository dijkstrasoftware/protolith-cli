package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/dijkstrasoftware/protolith-cli/internal/api"
	"github.com/dijkstrasoftware/protolith-cli/internal/config"
	"github.com/dijkstrasoftware/protolith-cli/internal/login"
	"github.com/spf13/cobra"
	"github.com/spf13/cobra/doc"
)

func loginCommand(version string) *cobra.Command {
	var host string
	var noBrowser bool

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Log in to Protolith, in the browser",
		Long: `Opens the browser to log in to Protolith, which sends the CLI back a login of
its own. It is kept in the keychain (or, without one, in credentials.json in the
config directory, mode 600), and lasts 90 days from its last use. Account →
Devices & activity lists it, and logs it out.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if host == "" {
				host = cfg.Host
			}
			host = strings.TrimRight(host, "/")

			opts := login.Options{
				Host:        host,
				UserAgent:   api.UserAgent(version),
				OpenBrowser: login.OpenBrowser,
				Print:       func(text string) { fmt.Fprintln(cmd.ErrOrStderr(), text) },
			}
			if noBrowser {
				opts.OpenBrowser = nil
			}

			token, err := login.Login(context.Background(), opts)
			if err != nil {
				return err
			}
			where, err := config.SaveToken(host, token)
			if err != nil {
				return err
			}
			me, err := api.New(host, token, version).Me()
			if err != nil {
				return err
			}

			// Another host has other sites.
			if host != cfg.Host {
				cfg = config.Config{Host: host, Environment: "production"}
			}
			if err := config.Save(cfg); err != nil {
				return err
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Logged in to %s as %s; the login is in %s.\n", host, me.Email, where)
			if cfg.Site == "" {
				fmt.Fprintln(cmd.OutOrStdout(), "Next: protolith sites list, then protolith connect <app>.")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "host", "", "Protolith's address (default "+config.DefaultHost+", or the last one logged in to)")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "only print the address to open, as over SSH")
	return cmd
}

func logoutCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Log the CLI out, on Protolith and here",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, client, err := session(version)
			if err != nil {
				return err
			}
			// Already gone on the server is logged out too.
			if err := client.Logout(); err != nil && !errors.Is(err, api.ErrUnauthorized) {
				return err
			}
			if err := config.DeleteToken(cfg.Host); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Logged out of %s.\n", cfg.Host)
			return nil
		},
	}
}

func whoamiCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "The account the CLI works as",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, client, err := session(version)
			if err != nil {
				return err
			}
			me, err := client.Me()
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s (%s) on %s\n", me.Email, me.Name, cfg.Host)
			return nil
		},
	}
}

func sitesCommand(version string) *cobra.Command {
	var asJSON bool

	list := &cobra.Command{
		Use:   "list",
		Short: "The sites you may build",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, client, err := session(version)
			if err != nil {
				return err
			}
			sites, err := client.Sites()
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), sites)
			}
			if len(sites) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No sites you may build.")
				return nil
			}
			table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
			fmt.Fprintln(table, "SLUG\tNAME\tENVIRONMENTS")
			for _, site := range sites {
				fmt.Fprintf(table, "%s\t%s\t%s\n", site.Slug, site.Name, environments(site))
			}
			return table.Flush()
		},
	}
	list.Flags().BoolVar(&asJSON, "json", false, "as JSON")

	cmd := &cobra.Command{Use: "sites", Short: "The sites you may build", Args: cobra.NoArgs}
	cmd.AddCommand(list)
	return cmd
}

func connectCommand(version string) *cobra.Command {
	var environment string

	cmd := &cobra.Command{
		Use:   "connect <app>",
		Short: "Work on a site: by its slug, or its name",
		Long: `Connects to a site you may build, by its slug or its name (any case). Every
command after it works on that site, in its production, or in its development
environment with --env development. One site for the machine: connecting moves
everything that uses the CLI here.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, client, err := session(version)
			if err != nil {
				return err
			}
			sites, err := client.Sites()
			if err != nil {
				return err
			}

			site, err := find(sites, args[0])
			if err != nil {
				return err
			}
			switch environment {
			case "production":
			case "development":
				if !site.Development {
					return fmt.Errorf("%s has no development environment: an Admin makes one in Settings → Environments", site.Name)
				}
			default:
				return &exitError{exitUsage, errors.New("--env is production or development")}
			}

			cfg.Site, cfg.Environment = site.Slug, environment
			if err := config.Save(cfg); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Connected to %s (%s), %s. Next: protolith instructions.\n", site.Name, site.Slug, environment)
			return nil
		},
	}
	cmd.Flags().StringVar(&environment, "env", "production", "production or development")
	return cmd
}

// find is the site by slug, or else by name, in any case. None, or more than one,
// says which come close.
func find(sites []api.Site, wanted string) (api.Site, error) {
	for _, site := range sites {
		if site.Slug == wanted {
			return site, nil
		}
	}

	var named, close []api.Site
	lower := strings.ToLower(wanted)
	for _, site := range sites {
		name, slug := strings.ToLower(site.Name), strings.ToLower(site.Slug)
		switch {
		case name == lower:
			named = append(named, site)
		case strings.Contains(name, lower) || strings.Contains(slug, lower):
			close = append(close, site)
		}
	}

	switch {
	case len(named) == 1:
		return named[0], nil
	case len(named) > 1:
		close = named
	}

	message := fmt.Sprintf("no site %q you may build", wanted)
	if len(named) > 1 {
		message = fmt.Sprintf("more than one site is called %q", wanted)
	}
	if len(close) > 0 {
		slugs := make([]string, len(close))
		for i, site := range close {
			slugs[i] = site.Slug
		}
		sort.Strings(slugs)
		message += "; connect by slug: " + strings.Join(slugs, ", ")
	}
	return api.Site{}, errors.New(message + ". protolith sites list has them all")
}

func statusCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Where the CLI works: host, account, site, environment",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := cmd.OutOrStdout()
			cfg, client, err := session(version)
			fmt.Fprintf(out, "Host:        %s\n", cfg.Host)
			if err != nil {
				fmt.Fprintln(out, "Account:     not logged in")
				return err
			}
			me, err := client.Me()
			if err != nil {
				fmt.Fprintln(out, "Account:     not logged in")
				return err
			}
			fmt.Fprintf(out, "Account:     %s\n", me.Email)
			if cfg.Site == "" {
				fmt.Fprintln(out, "Site:        none")
				_, _, err := connected(version)
				return err
			}
			fmt.Fprintf(out, "Site:        %s\nEnvironment: %s\n", cfg.Site, cfg.Environment)
			return nil
		},
	}
}

func instructionsCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "instructions",
		Short: "How to work on the connected site: an agent reads this first",
		Long: `The studio Assistant's instructions for the connected site, for an agent: what
a site is made of, the site's files as they are now, its environments, who may do
what, and how to call the tools through this CLI.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, client, err := connected(version)
			if err != nil {
				return err
			}
			text, err := client.Instructions(cfg.Site, cfg.Environment)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), strings.TrimRight(text, "\n"))
			return nil
		},
	}
}

func toolsCommand(version string) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "tools [<name>]",
		Short: "The tools, or one tool's input",
		Long: `Without a name, every tool: its name, whether it reads or writes, and what it
does. With one, that tool's description and input schema (JSON Schema).`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, client, err := session(version)
			if err != nil {
				return err
			}
			tools, err := client.Tools()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()

			if len(args) == 1 {
				for _, tool := range tools {
					if tool.Name == args[0] {
						if asJSON {
							return printJSON(out, tool)
						}
						fmt.Fprintf(out, "%s (%s)\n\n%s\n\nInput:\n", tool.Name, tool.Kind, strings.TrimSpace(tool.Description))
						return printJSON(out, tool.InputSchema)
					}
				}
				return fmt.Errorf("there is no tool %s: protolith tools lists them", args[0])
			}

			if asJSON {
				return printJSON(out, tools)
			}
			table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
			for _, tool := range tools {
				fmt.Fprintf(table, "%s\t%s\t%s\n", tool.Name, tool.Kind, firstSentence(tool.Description))
			}
			return table.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "as JSON")
	return cmd
}

func callCommand(version string, stdin io.Reader) *cobra.Command {
	return &cobra.Command{
		Use:   "call <tool> [<json> | -]",
		Short: "Run a tool on the connected site",
		Long: `Runs a tool on the connected site, in its environment, with the input as a JSON
object: the argument, or stdin with -; without one, {}. Prints the tool's result,
as JSON. When the tool says no, it prints why on stderr and exits with 1.

A write runs at once, as the account that logged in. switch_environment moves the
connection to the other environment, for every call after it.

    protolith call list_models
    protolith call query_records '{"model": "lead", "limit": 5}'
    protolith call switch_environment '{"environment": "development"}'`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			input, err := readInput(args, stdin)
			if err != nil {
				return err
			}
			cfg, client, err := connected(version)
			if err != nil {
				return err
			}

			result, err := client.Call(cfg.Site, cfg.Environment, args[0], input)
			if err != nil {
				return err
			}
			if result.Environment != "" && result.Environment != cfg.Environment {
				cfg.Environment = result.Environment
				if err := config.Save(cfg); err != nil {
					return err
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), result.Result)
			return nil
		},
	}
}

// readInput is the tool's input: a JSON object, from the argument or stdin.
func readInput(args []string, stdin io.Reader) (json.RawMessage, error) {
	text := "{}"
	if len(args) == 2 {
		text = args[1]
	}
	if text == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, err
		}
		text = string(data)
	}

	var object map[string]any
	if err := json.Unmarshal([]byte(text), &object); err != nil || object == nil {
		return nil, &exitError{exitUsage, errors.New(`the input is a JSON object, like '{"model": "lead"}'`)}
	}
	return json.RawMessage(text), nil
}

func versionCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "The CLI's version",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "protolith %s\n", version)
		},
	}
}

// manCommand writes the man pages, for the release.
func manCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "man <dir>",
		Short:  "Write the man pages into a directory",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := os.MkdirAll(args[0], 0o755); err != nil {
				return err
			}
			header := &doc.GenManHeader{Title: "PROTOLITH", Section: "1", Source: "Protolith"}
			return doc.GenManTree(cmd.Root(), header, args[0])
		},
	}
}

func environments(site api.Site) string {
	if site.Development {
		return "production, development"
	}
	return "production"
}

func firstSentence(text string) string {
	text = strings.TrimSpace(text)
	if i := strings.Index(text, ". "); i >= 0 {
		return text[:i+1]
	}
	return text
}

func printJSON(out io.Writer, value any) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return err
	}
	_, err := out.Write(buffer.Bytes())
	return err
}
