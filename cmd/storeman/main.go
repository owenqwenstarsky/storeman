// Command storeman finds and reclaims disk space.
package main

import (
	"os"

	"github.com/owenqwenstarsky/storeman/internal/cli"
)

func main() { os.Exit(cli.Execute()) }
