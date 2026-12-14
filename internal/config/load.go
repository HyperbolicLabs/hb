package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	hyperbolic "github.com/HyperbolicLabs/hyperbolic-go"
	"github.com/naja-go/ophio"
	jsonparser "github.com/naja-go/ophio/parsers/json"
	"github.com/naja-go/ophio/providers/confmap"
	"github.com/naja-go/ophio/providers/env"
	"github.com/naja-go/ophio/providers/file"
)

// EnvAPIURL names the environment variable that overrides the saved API URL.
const EnvAPIURL = "HYPERBOLIC_API_URL"

// APIURL resolves defaults, the saved file, environment, then an explicit flag.
// A nil override means the user did not supply --api-url.
func APIURL(override *string) (string, error) {
	k := ophio.New(".")
	if err := k.Load(confmap.Provider(map[string]any{"apiURL": hyperbolic.DefaultBaseURL}, "."), nil); err != nil {
		return "", err
	}
	persisted, err := loadFile()
	if err != nil {
		return "", err
	}
	if err := k.Merge(persisted); err != nil {
		return "", err
	}
	environ, err := loadEnv()
	if err != nil {
		return "", err
	}
	if err := k.Merge(environ); err != nil {
		return "", err
	}
	// Naja uses gpflag; ophio's released posflag provider uses pflag.
	// Bridge only explicit flags, so defaults cannot mask file/env values.
	if override != nil {
		if err := k.Load(confmap.Provider(map[string]any{"apiURL": *override}, "."), nil); err != nil {
			return "", err
		}
	}
	return k.Lookup[string]("apiURL")
}

func loadEnv() (*ophio.Ophio, error) {
	k := ophio.New(".")
	err := k.Load(env.Provider(".", env.Opt{
		Prefix: "HYPERBOLIC_",
		TransformFunc: func(key, value string) (string, any) {
			value = strings.TrimSpace(value)
			if value == "" {
				return "", nil
			}
			switch key {
			case EnvAPIKey:
				return "apiKey", value
			case EnvAPIURL:
				return "apiURL", value
			case EnvOIDCIssuer:
				return "oidcIssuer", value
			case EnvOIDCClientID:
				return "oidcClientID", value
			default:
				return "", nil
			}
		},
	}), nil)
	return k, err
}

func loadFile() (*ophio.Ophio, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	k := ophio.New(".")
	if err := k.Load(file.Provider(path), jsonparser.Parser()); err != nil {
		// Preserve the original CLI's treatment of missing or malformed JSON
		// as an empty config, but do not hide filesystem failures.
		var syntax *json.SyntaxError
		var wrongType *json.UnmarshalTypeError
		if errors.Is(err, fs.ErrNotExist) || errors.As(err, &syntax) || errors.As(err, &wrongType) {
			return k, nil
		}
		return nil, fmt.Errorf("loading config %s: %w", path, err)
	}
	return k, nil
}
