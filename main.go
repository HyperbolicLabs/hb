package main

import (
	"os"

	"github.com/HyperbolicLabs/hb/cmd"
)

func main() {
	if err := cmd.NewRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}
