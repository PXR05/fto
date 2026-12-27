package main

import (
	"os"

	"fto/internal/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:]))
}
