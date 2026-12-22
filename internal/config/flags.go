package config

import (
	"errors"
	"strings"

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

func AddContextFlag(cmd *naja.Command) {
	cmd.Flags().NewVar(new(string), "context", "", "use Personal or a saved organization (slug or ID) for this command")
}

// ContextFlag consumes the selector; a reused command must not inherit it.
func ContextFlag(cmd *naja.Command) (string, error) {
	f := cmd.Flags().Lookup("context")
	if f == nil || !f.Changed {
		return "", nil
	}
	selector := strings.TrimSpace(f.Value.String())
	f.Changed = false
	_ = f.Value.Set("")
	if selector == "" {
		return "", errors.New("--context needs an account selector")
	}
	return selector, nil
}
