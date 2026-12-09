package config

import (
	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/naja"
)

// AddAPIURLFlag registers the shared endpoint flag without capturing environment
// at command construction time. Configuration is resolved after flags are parsed.
func AddAPIURLFlag(cmd *naja.Command, target *string) {
	cmd.Flags().NewVar(target, "api-url", hyperbolic.DefaultBaseURL, "API to query (env "+EnvAPIURL+")")
}

// ResolveAPIURL bridges an explicitly supplied Naja flag into ophio's layers.
func ResolveAPIURL(cmd *naja.Command, value string) (string, error) {
	if cmd.Flags().Changed("api-url") {
		return APIURL(&value)
	}
	return APIURL(nil)
}
