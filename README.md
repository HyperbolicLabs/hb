# `hb`

_**The Hyperbolic CLI**_

A command-line client for the Hyperbolic API. Discover GPU capacity without
an API key, or use a key to create and manage GPU rentals.

```sh
make build
./build/hb --help
```

`make build` embeds the Git version, commit SHA, and UTC build time.
A plain `go build` reports `dev` with unknown commit and build time.

## Find and watch GPU capacity

```sh
hb rent options --gpu h100 --min-count 8
hb rent options --region us-east-1 --output json
hb rent options --watch --interval 1m --output ndjson
hb rent watch --gpu rtx --min-count 8
hb rent watch --once --no-notify --output json
```

`rent options` lists configurations; `--spot` filters to spot offerings the
account can rent. `rent options --watch` refreshes the whole filtered view.
`rent watch` specifically checks for spot capacity and notifies when it appears
or reappears; use `--no-notify` to only print. On macOS, allow notifications
from Script Editor if none appear. Both poll every 30 seconds by default, with
a 10-second minimum. Capacity and prices are snapshots; neither command buys
anything. A key is optional for discovery, but an eligible account key is
needed to see spot prices.

One-shot output defaults to text; `--output json` writes one JSON value.
Repeating views use `--output ndjson` for one JSON array per successful poll.
`hb gpus` and `hb spot` still work with their existing flags and `--json` format.

Add `--api-url http://localhost:8080`, or set `HYPERBOLIC_API_URL`, to query a
local API. API URLs must use HTTPS; HTTP is accepted only on loopback so API
keys are not sent unencrypted over the network.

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

## Create, connect to, and end a rental

Save an API key and add an SSH public key to your account in the Hyperbolic
dashboard before creating a rental. Use `rent options` to choose an available
on-demand configuration, then pass the **exact** GPU model, GPU count and region:

```sh
hb rent create --gpu h100 --count 1 --region us-central-1 --label training
# Set rental_id to the ID printed by create.
hb rent wait "$rental_id"
hb rent show "$rental_id"
hb rent ssh "$rental_id"
hb rent terminate "$rental_id"
```

`create` defaults to `--type vm`. For `--type bare-metal`, also specify
`--network ethernet` or `--network infiniband` and a GPU count that is a
multiple of eight. `--ssh-key KEY_ID` selects a saved public key; otherwise
the API uses the most recently added one. The hourly GPU price shown before
submission is an estimate, not a spending cap. The CLI does not buy spot
capacity or create reserved rentals directly.

`wait` polls until the rental is running, has failed or ended, or reaches
`--timeout` (15 minutes by default). Ctrl+C stops waiting, not the rental.
`ssh` runs local OpenSSH with normal host-key checks and forwards its I/O and
exit status. If `show` lists several endpoints, pass the one-based
`--endpoint N`. `terminate` submits a permanent termination; its acknowledgment
does not mean cleanup is finished.

Spending or disruptive operations ask for confirmation on a terminal. Pass
`--yes` to acknowledge explicitly in scripts or when using JSON output.
No confirmation is read from a pipe. Mutations are not retried. If the SDK
reports an unknown mutation outcome, `hb` warns that it may have taken effect
and exits with status 3. For create, the CLI prints the supplied label
or a generated `hb-rent-…` label before submitting; check both
`hb rent list --label LABEL --all` and `hb rent history --label LABEL --all`
before deciding what to do. A label aids reconciliation; it does not deduplicate
requests, and no match does not prove a create failed.

## Inspect and manage rentals

- `hb rent list` lists active rentals and `hb rent history` lists past ones.
  `--label LABEL` matches exactly; both return up to 25 matches by default.
  Use `--limit N` to change that or `--all` to read all pages.
- `hb rent show RENTAL_ID` handles both active and terminated rentals.
  `hb rent summary` shows active counts and hourly costs by term.
- `hb rent update RENTAL_ID --label LABEL` renames a rental; pass `--label ''`
  to clear it. `hb rent reboot RENTAL_ID --instance INSTANCE_REF` requires a
  reboot-capable running instance shown by `rent show`. `hb rent monitoring
  RENTAL_ID --collection on|off` changes telemetry only on supported standalone
  VMs.

Use `--output json` for one-shot results (except `ssh`). Single-rental
responses such as `create`, `wait`, and `terminate` expose `rentalId`; `show`
returns `state` and `rental.rentalId`; `list` and `history` return arrays whose
items expose `rentalId`. Explicit `*Cents` fields are in USD cents. Prompts,
progress and diagnostics go to stderr, not the JSON stream.

### Reservations

`hb rent reservation options [--days N]` lists terms and discounts.
`hb rent reservation request --count N` sends a large-instance request, not a
purchase. Quote a conversion or extension before purchasing:

```sh
hb rent reservation convert "$rental_id" --days 7 --quote --output json
hb rent reservation extend "$reserved_id" --days 7 --quote --output json
```

Without `--quote`, an interactive confirmation accepts the displayed quote.
With `--yes`, pass `--expected-total-price-cents` with the quote's exact
`requestedOption.totalPriceCents`. For `extend`, also pass
`--current-reserved-until` with the top-level `reservedUntil` timestamp, **not**
`requestedOption.newReservedUntil`. A changed price or current end stops the
purchase; obtain a new quote and review it before deciding again. Quotes can
show fractional cents, but the API accepts only positive integer cents for
purchases. The CLI refuses fractional, nonpositive or out-of-range prices
rather than rounding them.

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

[AGENTS.md](AGENTS.md) lists the rules for changing the code.
