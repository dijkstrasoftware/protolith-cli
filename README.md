# protolith

Work on a [Protolith](https://protolith.systems) site from the command line, with the
tools and the instructions of the studio's Assistant, as the account that logged in.
It is made for agents (Claude Code and others) as much as for people: the agent's own
model does the work, through the same tools the Assistant has, and nothing more.

## Install

```sh
brew install dijkstrasoftware/tap/protolith
```

Until the first release, from source (Go 1.25 or later):

```sh
go install github.com/dijkstrasoftware/protolith-cli/cmd/protolith@latest
```

## Use

```sh
protolith login                # in the browser; the login lasts 90 days from its last use
protolith sites list           # the sites you may build
protolith connect my-shop      # by slug, or by name
protolith instructions         # how to work on it: an agent reads this first
protolith tools                # the tools; protolith tools <name> shows one's input
protolith call list_models
protolith call query_records '{"model": "lead", "limit": 5}'
echo '{"model": "lead"}' | protolith call query_records -
protolith call switch_environment '{"environment": "development"}'
protolith status               # host, account, site, environment
protolith logout
```

`man protolith` has every command. Exit codes: 0 done; 1 the tool or Protolith said
no (why, on stderr); 2 bad usage; 3 not logged in; 4 not connected to a site.

### With Claude Code

Tell it to run `man protolith`, or start with `protolith status` and
`protolith instructions`. A write runs as soon as the agent calls it, as you: approve
`protolith call` in the agent's own permission prompt to keep a say in each one.

## How it works

- **Login:** OAuth's authorization code flow with PKCE. Protolith sends the code back
  to the CLI on `127.0.0.1`, and the CLI trades it for a login of its own (`plc_…`).
  It is kept in the OS keychain, or without one in
  `~/.config/protolith/credentials.json` (mode 600). Account → Devices & activity on
  Protolith lists it and logs it out. `--no-browser` only prints the address, as over
  SSH.
- **Config:** `~/.config/protolith/config.json` (`$XDG_CONFIG_HOME` is honoured): the
  host, the connected site and its environment. One for the machine.
- **API:** `/api/cli/v1` on the host. Reads and writes run as in the studio's
  Assistant; what Protolith refuses comes back with the reason the Assistant would get.

The design is in [bedrock's `docs/cli.md`](https://github.com/JoeriDijkstra/bedrock/blob/main/docs/cli.md).

## Develop

```sh
go test -race ./...
go run ./cmd/protolith login --host http://localhost:4000
```

## License

MIT
