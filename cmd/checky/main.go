// Checky visualises and judges a codebase. checky --help lists the commands.
package main

import (
	"os"

	"github.com/Project-Checky/Checky/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
