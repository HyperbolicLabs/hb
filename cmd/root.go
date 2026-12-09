package cmd

import (
	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/cmd/version"
)

// NewRootCmd creates the root Naja command for the hb Hyperbolic CLI.
func NewRootCmd() *naja.Command {
	root := &naja.Command{
		Use:   "hb",
		Short: "The Hyperbolic CLI",
	}

	root.AddCommand(version.NewVersionCmd())
	return root
}
