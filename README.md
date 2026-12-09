# `hb`

_**The Hyperbolic CLI**_

A command-line client for the public Hyperbolic API. It is read-only: it shows
what is available to rent and does not rent anything.

```sh
make build
./build/hb --help
```

`make build` embeds the Git version, commit SHA, and UTC build time.
A plain `go build` reports `dev` with unknown commit and build time.

## See what is available

```sh
hb gpus
hb gpus --gpu h100 --min-count 8
hb gpus --json
hb gpus --watch --interval 1m
```

`hb gpus` needs no API key. Add `--api-url http://localhost:8080`, or set
`HYPERBOLIC_API_URL`, to query a local API. API URLs must use HTTPS; HTTP
is accepted only for loopback hosts (`localhost`, `127.0.0.1`, or `::1`) so
API keys are not sent unencrypted over the network.

## Save an API key

A key adds spot prices and spot capacity, for accounts that have spot rentals.

```sh
hb key set       # paste your key at the hidden prompt; it is checked, then saved
hb key           # show which key is in use (last 4 characters only)
hb key remove    # delete the saved key
```

The key is saved to `~/.config/hyperbolic/config.json` (or under
`XDG_CONFIG_HOME`), readable only by you. Config updates are written to a private
`0600` temporary file, flushed and closed, then atomically renamed into place;
a failed update leaves the previous config intact. It is also read from a pipe, such as
`pbpaste | hb key set`, and never taken as an argument. `HYPERBOLIC_API_KEY`,
when set, is used instead of the saved key.

Configuration is loaded with [ophio](https://github.com/naja-go/ophio). The JSON
file can also contain `apiURL` to set a default endpoint. Precedence is explicit
`--api-url` > `HYPERBOLIC_API_URL` > saved `apiURL` > the production API.
Empty/whitespace-only environment values do not override saved settings.
Saving or removing a key preserves other file settings and never saves environment
or flag overrides. Missing or malformed JSON is treated as an empty config for
compatibility with the original CLI; filesystem errors are reported.

## Watch for spot capacity

```sh
hb spot
hb spot --gpu rtx --min-count 8 --interval 1m
hb spot --once
```

`hb spot` polls until you press Ctrl+C and sends a desktop notification when
spot capacity matching your filters appears. On macOS the notification is
posted by Script Editor, so allow its notifications in System Settings if none
appear. Pass `--no-notify` to only print.

## Development

```sh
make check    # build, test and lint
```

The code is laid out as `cmd/<command>` for commands and `internal/` for
SDK setup, rental-option presentation, config, notifications and terminal UI.
API requests use [hyperbolic-go](https://github.com/HyperbolicLabs/hyperbolic-go)
with a 15-second timeout and one attempt per poll. Rental-option JSON retains
fields not yet exposed by the SDK's typed models, including spot pricing.

Command constructors own metadata, flags and hook wiring. Stateful operations use
an unexported `<name>Commander`: `PreRunE` resolves configuration and validates
options, and `RunE` delegates to its `run` method. GPU listing and spot watching
share query/rendering helpers; each command owns its execution state. Key
subcommands live in separate files, and simple show/remove operations remain
standalone functions. Tests can inject command-local state without mutating
package globals.

See [docs/porting.md](docs/porting.md) for the original port's mapping to the
TypeScript CLI.
