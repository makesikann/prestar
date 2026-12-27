package main

import (
	"os"

	"github.com/makesikann/prestar/internal/cli"
)

var version = "0.3.0"

func main() {
	cli.SetVersion(version)
	if err := cli.Execute(); err != nil {
		cli.PrintError(err)
		os.Exit(1)
	}
}
