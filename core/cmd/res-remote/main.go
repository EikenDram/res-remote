package main

import (
	"fmt"
	"os"

	"github.com/EikenDram/res-remote/core/pkg/server/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
