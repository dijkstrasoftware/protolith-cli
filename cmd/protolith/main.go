// protolith works on a Protolith site from the command line: see man protolith.
package main

import (
	"os"

	"github.com/dijkstrasoftware/protolith-cli/internal/cli"
)

// version is set by the release (-ldflags "-X main.version=…").
var version = "dev"

func main() {
	os.Exit(cli.Execute(version, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
