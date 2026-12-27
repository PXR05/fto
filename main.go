package main

import (
	_ "embed"
	"os"
	"strings"

	"fto/internal/cli"
)

//go:embed VERSION
var embeddedVersion string

func main() {
	if cli.Version == "" {
		cli.Version = strings.TrimSpace(embeddedVersion)
	}
	os.Exit(cli.Execute(os.Args[1:]))
}
