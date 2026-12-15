# `hb`

_**The Hyperbolic CLI**_

Find, rent and use GPU machines on Hyperbolic. Run `hb` for a quick start,
`hb --help` for all commands, or `hb <command> --help` for examples.

```sh
hb gpus h100         # browse offers without an API key
hb account key set   # verify and save an API key
hb rent h100         # review the cost and SSH key before renting
hb status            # find your rental ID
hb ssh ID            # replace ID with the rental ID
hb terminate ID      # end billing for the rental and delete the local disk
```

Use `--json` on data commands for machine-readable results. Prompts, progress
and suggestions go to stderr. Run `hb completion --help` for shell setup.
Tab completion for a rental ID uses your API key to list active rentals, with
a one-second timeout. It never starts a machine, connects to one, or ends it.

## Build from source

```sh
make build
./build/hb --help
```

`make build` embeds the Git version, commit SHA, and UTC build time.
A plain `go build` reports `dev` with unknown commit and build time.

## See what is available

```sh
hb gpus
hb gpus rtx --min-count 8
hb gpus h100 --count 2 --type vm
hb gpus --json
```

`hb gpus [QUERY]` searches GPU model names by case-insensitive substring.
Use `--type vm` or `--type bare-metal` to narrow the machine type and
`--region` to select a region. `--gpu` is an alternative to `QUERY`, not an
additional filter.

The overview shows one row per GPU model, region, and machine type. It shows
`MAX`, the largest available size for a single rental on each term (on-demand
and spot), with a node count when known. Those prices are per GPU-hour
(`$/GPU/HR`). Use `--count N` to see offers with exactly N GPUs and compare
the hourly prices **for the whole rental**. Use `--min-count N` instead to
explore sizes of N GPUs or larger. `--json` returns every matching API option,
with raw fields and whole-rental hourly prices in cents.

`hb gpus` needs no API key. Add `--api-url http://localhost:8080`, or set
`HYPERBOLIC_API_URL`, to query a local API. API URLs must use HTTPS; HTTP
is accepted only for loopback hosts (`localhost`, `127.0.0.1`, or `::1`) so
API keys are not sent unencrypted over the network.

## Save an API key

A key adds spot pricing for accounts that can rent spot capacity.

```sh
hb account key set       # verify and save a key at the hidden prompt
hb account key           # show the source and last 4 characters offline
hb account key remove    # forget the saved key without revoking it
```

The key is saved to `~/.config/hyperbolic/config.json` (or under
`XDG_CONFIG_HOME`), readable only by you. Config updates are written to a private
`0600` temporary file, flushed and closed, then atomically renamed into place;
a failed update leaves the previous config intact. It is also read from a pipe, such as
`pbpaste | hb account key set`, and never taken as an argument. `HYPERBOLIC_API_KEY`,
when set, is used instead of the saved key.

Configuration is loaded with [ophio](https://github.com/naja-go/ophio). The JSON
file can also contain `apiURL` to set a default endpoint. Precedence is explicit
`--api-url` > `HYPERBOLIC_API_URL` > saved `apiURL` > the production API.
Empty/whitespace-only environment values do not override saved settings.
Saving or removing a key preserves other file settings and never saves environment
or flag overrides. Missing or malformed JSON is treated as an empty config for
compatibility with the original CLI; filesystem errors are reported.

## Inspect your account

```sh
hb account                    # show account command help
hb account whoami             # show the user authenticated by the API key
hb account balance            # show the credit balance and maximum overdraft
hb account api-keys           # list remote API key metadata, never the secrets
hb account balance --json
```

Use `hb account key set` or `HYPERBOLIC_API_KEY` to supply a credential.
These three commands only read from the API; `hb account key` manages the
local credential. All three accept `--api-url` and `--json`. In JSON, `whoami`
includes the user's `id` and `email`, `balance` reports `balanceCents` and
`maxOverdraftCents` in cents (text shows USD), and `api-keys` returns an array
with metadata such as `publicId`, `last4`, `createdAt`, and `revokedAt`.

## Manage account SSH public keys

`hb ssh-key` prints help. Its subcommands require an API key and do not change
which API key `hb` uses. Add only an OpenSSH public key file (usually `.pub`),
never its private key. Use the numeric key ID printed by `add` or `list`:

```sh
hb ssh-key list --json
hb ssh-key add ~/.ssh/id_ed25519.pub --name laptop
hb ssh-key rename 42 --name workstation
hb ssh-key attach 42 --rental "$vm_id"  # VM supporting key changes
hb ssh-key list --rental "$vm_id"
hb ssh-key detach 42 --rental "$vm_id" --yes
hb ssh-key remove 42 --yes
```

Attach and detach require a running or pending VM that supports SSH key updates.
Detaching can prevent new SSH logins with that key, but does not delete it from
your account. A key attached to a live rental cannot be removed. `detach` and
`remove` prompt in a terminal; pass `--yes` when noninteractive or using JSON.

All six operations accept `--json`. `list` returns an array, and the
write commands return an object. `id` is the numeric key ID; attach and detach
also return `rentalId` and `success`. If `add` reports an uncertain outcome, run
`hb ssh-key list` against the same API and look for the reported fingerprint
before trying again. A missing match does not prove the original request failed.

## Watch GPU availability

```sh
hb gpus h100 --spot                               # check spot capacity once
hb gpus rtx --min-count 8 --watch                  # refresh the overview
hb gpus h100 --spot --watch --notify --interval 1m # alert on new spot matches
```

`--spot` shows reported spot capacity, even without a key. The table marks
capacity as `rentable` or `reported only`, showing whole-rental hourly prices
only for rentable offers and the interruption notice when known.

`--watch` polls until Ctrl+C (every 30 seconds by default, with a 10-second
minimum). It prints without notifying unless you also pass `--notify`.
Notifications track rentable on-demand matches by default, or reported spot
capacity with `--spot`. They include matches found on the first poll, and
notify again only when a match newly appears. On macOS, allow Script Editor
notifications in System Settings; on Linux, notifications use `notify-send`.
If notifications aren't available, `hb` rings the terminal bell and prints
the match on stderr. Watching never rents anything.

With `--json`, watching writes one compact JSON array per successful poll
(including `[]` when there are no matches). Retry and notification fallback
messages go to stderr.

## Rent a machine and use it

`hb rent MODEL` selects the cheapest available offer for the exact GPU model
(ignoring case). The default is one on-demand GPU in a VM. Choose a size with
`--count`, restrict the search with `--region` or `--type bare-metal`, or
request interruptible capacity with `--spot`. The preview shows the current
hourly rate for the whole rental, not a price lock. An API key is required.

```sh
hb gpus h100 --count 1 --type vm      # compare prices without renting
id=$(hb rent h100 --ssh-key ~/.ssh/id_ed25519.pub) || exit $?
hb status                             # your active rentals
hb status "$id"                       # inspect one active or ended rental
hb wait "$id" --timeout 5m            # wait without buying another machine
hb exec "$id" -- nvidia-smi           # run a command; hb exits with its status
hb ssh "$id"                          # open a shell
hb forward "$id" 8000                 # reach port 8000 on it at localhost:8000
hb cp train.py "$id":                 # copy files; -r for directories
hb cp -r "$id":checkpoints ./out      # save your work before terminating
hb terminate "$id"                    # terminate it; asks first, or pass --yes
```

If you have one saved SSH key, `hb rent` uses it. Choose among several with
`--ssh-key-id 42` from `hb ssh-key list`, or supply a public key file with
`--ssh-key`. Review the key and price before confirming. If needed, `hb` saves
the public key to your account after confirmation, before requesting a rental.
Both `rent` and `terminate` require `--yes` without an interactive terminal
or with `--json`. Termination deletes the local disk; disconnecting does not
stop billing.

`rent` writes the ID to stdout, with progress and next steps on stderr.
Add `--wait` to print the ID only once SSH is ready. For scripts, capture
the ID first and run `hb wait "$id"` separately so you have it on timeout.

`hb` never resubmits a create request. If the outcome is unknown (exit 3),
check `hb status` on the same API for the label and region before trying
again. Labels need not be unique. A missing match does not prove failure.

`hb status` includes pending machines, hourly rates when available and
scheduled spot interruptions. `hb status ID` shows node and connection details
or reports that the rental has ended. `hb wait ID` waits for every node to
answer with an SSH banner, then prints the ID. It does not validate a private
key. Timing out or pressing Ctrl+C stops the wait, not the rental. Use `--json`
for the active list, the single-rental lookup or the SSH-ready rental.

The SSH commands use the `ssh` and `scp` on your PATH. Pass `-i` for a local
private key and `--node` for a node of a multi-node rental (starting at zero).
Put `hb exec` flags before the ID. `hb forward ID 9000:8888` maps localhost
port 9000 to port 8888 on the machine until you press Ctrl+C.

## Network storage volumes

Volume commands require an API key. Use `hb volume` for help and
`hb volume options` to see regions, maximum sizes and prices in US cents per
GB-hour. Then select a region and size explicitly:

```sh
hb volume create --region us-central-1 --size-gb 256 --label training-data
hb volume list --json
# Set volume_id to the storageVolumeId returned by create or list.
hb volume update "$volume_id" --size-gb 512
hb volume update "$volume_id" --label training-data-v2
# Set bm_id to the ID of an eligible bare-metal rental.
hb volume attach "$volume_id" --rental "$bm_id"
hb volume delete "$volume_id"
```

Creation uses 256 GB increments. If you omit `--label`, the CLI generates a
unique label and shows it on stderr before submission. Creation and resizing
can change hourly storage charges. `delete` permanently removes the volume and
its data; ending a rental does not delete its volumes. Creating, resizing, and
deleting prompt in a terminal; pass `--yes` in a script or with `--json`. A
label-only update does not require confirmation.

Write responses acknowledge the request, not completion. Check `hb volume list`
for the current status and attachments. `--json` returns the SDK response:
options and list return arrays; volume records and write responses use
`storageVolumeId` and, where available, `sizeInGb` and `attachedRentalIds`. A
write acknowledged without a response body prints `null`.
Prices use `costPerGbHourCents` for options and `costPerHourCents` for owned
volumes.

The CLI does not retry writes. If creation reports an unknown outcome (exit
status 3), run `hb volume list --json` against the same API and look for
the submitted label and region. A missing match does not prove creation failed;
verify the result before making another request to avoid duplicate charges.

## Build and publish releases

`make release` builds every release asset into `build/`. Each step is its own
target, so you can run one on its own:

| Target | Output |
| --- | --- |
| `release-linux-amd64`, `release-linux-arm64`, `release-darwin-amd64`, `release-darwin-arm64` | `build/hb_<os>_<arch>`, a static (CGO-free) binary |
| `release-checksums` | `build/checksums.txt`, SHA-256 sums of the binaries |
| `release-installer` | `build/install.sh` |

`make release VERSION=v0.1.0` embeds that version. Nothing is published.

To publish, create a GitHub Release from a tag on `main`. The `release.yaml`
workflow runs `make release` at that tag inside the Nix development flake,
saves `build/` as the `hb-<tag>` Actions artifact, then attaches its files to
the release. Wait for the workflow to finish before announcing the release.
If the upload fails, rerun the workflow, or run
`gh workflow run release.yaml --ref v0.1.0` for the existing tag. Releases must
allow assets to be added after publication.

## Development

```sh
make check    # format, tidy, lint, test and build
```

The Go packages follow the command tree. `hb rent` lives in `cmd/rent/`,
`hb account key set` in `cmd/account/key/set.go`, and `hb volume delete`
in `cmd/volume/delete.go`. `cmd/root.go` assembles the commands. Shared code
lives under `internal/`, including rental sessions and SSH readiness checks in
`internal/rentalcmd/`.
API requests use [hyperbolic-go](https://github.com/HyperbolicLabs/hyperbolic-go)
with a 15-second timeout and one attempt per poll. Rental-option JSON retains
fields not yet exposed by the SDK's typed models, including spot pricing.

Command constructors own metadata, flags and hook wiring. Stateful operations use
an unexported `<name>Commander`: `PreRunE` resolves configuration and validates
options, and `RunE` delegates to its `run` method. GPU discovery and watches share query and
rendering helpers; each command owns its execution state. Key
subcommands live in separate files, and simple show/remove operations remain
standalone functions. Tests can inject command-local state without mutating
package globals.

[AGENTS.md](AGENTS.md) lists the rules for changing the code.
