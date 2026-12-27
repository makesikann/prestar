package main

import (
	"fmt"
	"os"

	"github.com/makesikann/prestar/internal/cli"
)

var version = "0.3.0"

func main() {
	cli.SetVersion(version)
	if err := cli.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Hata: %v\n", err)
		os.Exit(1)
	}
}
