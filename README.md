# `hb`

_**The Hyperbolic CLI**_

A command-line client for the public Hyperbolic API. It shows what is
available to rent, rents GPU machines, reaches them over SSH, and terminates
them.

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

## Rent a machine and use it

`hb rentals` manages rentals. `hb rent` is the same command, shorter to type.
These commands need an API key.

```sh
id=$(hb rent up --gpu h100 --wait)   # rent, then wait until it accepts SSH
hb rent ls                            # your active rentals
hb rent exec "$id" -- nvidia-smi      # run a command; hb exits with its status
hb rent ssh "$id"                     # open a shell
hb rent forward "$id" 8000            # reach port 8000 on it at localhost:8000
hb rent cp train.py "$id":            # copy files; -r for directories
hb rent down "$id"                    # terminate it; asks first, or pass --yes
hb rent up --gpu h100 --spot          # rent at the spot price instead
```

`hb rent up` rents the cheapest available on-demand option matching `--gpu`,
`--count`, `--type` (`vm` or `bare-metal`) and `--region`, and prints the
rental id on stdout. `--ssh-key ~/.ssh/id_ed25519.pub` authorizes that key,
saving it to your account first if it is not there; otherwise the account's
newest saved key is used.

A rental request is never retried. If it fails in a way that may still have
created a rental, hb looks for one with the request's label (`hb-<random>`
unless you pass `--label`) and uses it, so a failure cannot rent twice.
`--wait` stops at `--timeout` (15 minutes) or Ctrl+C, and the rental keeps
running and billing until `hb rent down`.

`ssh`, `exec`, `forward` and `cp` run the `ssh` and `scp` on your PATH, so your
keys, agent and `~/.ssh/config` apply. Pass `-i` for a specific key and
`--node` to pick a node of a multi-node rental. Host keys of rented machines
are kept in `known_hosts` next to the config file rather than in
`~/.ssh/known_hosts`, because rented addresses are reused. `exec`, `forward`
and `cp` run ssh in batch mode, so they fail instead of waiting for a
password.

## Development

```sh
make check    # build, test and lint
```

The code is laid out as `cmd/<command>` for commands and `internal/` for
SDK setup, rental-option presentation, rental lookups, running ssh and scp,
config, notifications and terminal UI.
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

[AGENTS.md](AGENTS.md) lists the rules for changing the code.
