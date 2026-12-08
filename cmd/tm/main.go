//go:build windows

package main

import (
	"os"

	"tunnel-manager/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
