<div align="center">
<img width="96" alt="Hyperbolic logo" src="docs/hyperbolic-logo.svg" />

# The Hyperbolic CLI - `hb`

</div>

## Install

On macOS or Linux (x86_64 or ARM64), install the latest release:

```sh
curl -fsSL https://cli.hyperbolic.ai | sh
```

The installer verifies the binary's SHA-256 checksum and installs `hb` in
`~/.local/bin`. Add that directory to your `PATH` if needed, then run
`hb --version` to verify the installation.

<div align="center">
<img width="800" alt="hb demo: discover, rent and list GPU machines" src="docs/demo.gif" />
</div>

## Quick start

Run `hb` for examples, `hb --help` for services and shared resources,
or `hb compute` to see what you can do with GPU machines.

```sh
hb compute discover h100   # compare offers without signing in
hb login                   # sign in, or run hb account key set to use an API key
hb compute rent h100       # review the price and SSH key before confirming
hb compute ls              # find your machine ID
hb compute ssh ID          # replace ID with the machine ID
hb compute terminate ID    # end billing and delete the local disk
```

Use `--json` on commands that return data. Progress and prompts go to stderr.
Run `hb completion --help` for shell setup. Machine ID completion uses your
active credential to list machines, with a one-second timeout. It never refreshes
a sign-in or changes saved credentials. If the access token needs refreshing,
run `hb compute ls` before trying completion again.

## See what is available

```sh
hb compute discover
hb compute discover rtx --min-count 8
hb compute discover h100 --count 2 --type vm
hb compute discover --json
```

`hb compute discover [MODEL]` searches GPU model names by case-insensitive
substring. Filter with `--type vm` or `--type bare-metal` and `--region`.
`--gpu` is an alternative to `MODEL`, not an additional filter.

The overview shows the largest available configuration per model, region,
machine type and term (on-demand or spot). Prices are **per GPU-hour**.
Use `--min-count N` to explore configurations with at least N GPUs, or
`--count N` to compare hourly prices **for the whole machine** with exactly
N GPUs. `--json` includes all matching options and their hourly prices in cents.

`hb compute discover` shows on-demand availability without a credential. Sign
in or use an API key to see spot prices if your account has spot access.
If a saved sign-in cannot refresh or the API rejects it with HTTP 401, discovery
warns on stderr and shows public availability. It does not retry a rejected API
key or an HTTP 403 anonymously. Other commands that require authentication
never fall back to anonymous access.

Add `--api-url http://localhost:8080`, or set `HYPERBOLIC_API_URL`, to query a local
API. API URLs must use HTTPS; HTTP is accepted only on loopback (`localhost`,
`127.0.0.1`, or `::1`). Only override the API URL with an endpoint you trust:
API keys are sent to the configured endpoint and browser sign-ins are saved
separately for each endpoint.

## Sign in with a browser

```sh
hb login                    # sign in to Personal on a fresh setup
hb login --personal         # explicitly authorize Personal
hb login --orgs             # authorize a work account; approve one organization
hb login --device --orgs    # authorize from a browser on another device
hb account key              # see which credential is active without revealing it
hb logout                   # remove OAuth sign-ins for this API endpoint
```

Authorizing another account does not change the current selection. Use
`--personal` or `--orgs` explicitly if an organization is already selected.
Reauthorizing an account replaces only that account's saved sign-in. Browser
sign-in uses a local callback with PKCE. Use `--device` over SSH or where a
browser cannot reach the local callback. `hb` saves and refreshes grants in
its private config, separately for each API endpoint. With a custom API, pass
its `--api-url` to login and subsequent commands, or set `HYPERBOLIC_API_URL`.
Logout removes the saved OAuth grants for that endpoint and attempts to revoke
them remotely; it does not remove or revoke an API key.

Credential order is `HYPERBOLIC_API_KEY`, saved API key, then the selected OAuth
sign-in. Login and logout report when an API key remains active. Use an API key
scoped to the intended account for unattended scripts and CI.

Sign-in defaults to Hyperbolic's public OAuth client on
`https://clerk.hyperbolic.ai`. `hb` discovers the OAuth endpoints from the
issuer. To use a different client trusted by the target API, set
`HYPERBOLIC_OIDC_ISSUER` and `HYPERBOLIC_OIDC_CLIENT_ID` (or `oidcIssuer` and
`oidcClientID` in the config file). The client must allow offline access and
register `http://127.0.0.1:<port>/callback` for browser login. `hb` selects a
free port by default; use `--callback-port <port>` if the client registration
requires a fixed port. For `--device`, the client must also allow the device
authorization grant.

## Save an API key

```sh
hb account key set       # verify and save a key at the hidden prompt
hb account key           # show the active credential (API keys show only the last 4 characters)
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
hb account whoami             # show the authenticated user and effective account
hb account balance            # show the credit balance and maximum overdraft
hb account api-keys           # list remote API key metadata, never the secrets
hb account balance --json
```

Use `hb login`, `hb account key set`, or `HYPERBOLIC_API_KEY` to supply a credential.
These three commands only read from the API; `hb account key` manages local API keys
and shows which credential is active.
All three subcommands accept `--api-url`, `--json`, and `--context`. In JSON,
`whoami` includes the user's `id`, `email`, and `accountContext` (when the API
reports it), `balance` reports `balanceCents` and
`maxOverdraftCents` in cents (text shows USD), and `api-keys` returns an array
with metadata such as `publicId`, `last4`, `createdAt`, and `revokedAt`.

## Switch between accounts

```sh
hb account context                   # show the account this credential actually uses
hb account context list              # list saved OAuth accounts
hb account context use acme          # switch by organization slug or ID
hb account context use personal      # switch back to Personal
hb compute ls --context org_123      # use an authorized org for this command only
```

Switching is independent of the dashboard dropdown. `hb` checks that the saved
sign-in still works for the selected account. An in-flight command keeps its
original account and stops if that sign-in is removed or replaced. If you haven't
authorized a context, add it with `hb login --personal` or `hb login --orgs`.
API keys already belong to an account. To use `context use` or `--context`, unset
`HYPERBOLIC_API_KEY` or remove the saved key with `hb account key remove`.

## Manage account SSH public keys

`hb ssh-key` prints help. Its subcommands require a sign-in or API key and
do not change which credential `hb` uses. Add only an OpenSSH public key file
(usually `.pub`), never its private key. Use the numeric key ID printed by `add`
or `ls`:

```sh
hb ssh-key ls --json
hb ssh-key add ~/.ssh/id_ed25519.pub --name laptop
hb ssh-key rename 42 --name workstation
hb ssh-key attach 42 --machine "$id"
hb ssh-key ls --machine "$id"
hb ssh-key detach 42 --machine "$id" --yes
hb ssh-key remove 42 --yes
```

Attach and detach require a running or pending VM that supports SSH key updates.
Detaching can prevent new SSH logins with that key, but does not delete it from
your account. A key attached to a live machine cannot be removed. `detach` and
`remove` prompt in a terminal; pass `--yes` when noninteractive or using JSON.

All six operations accept `--json`. `ls` returns an array, and the
write commands return an object. `id` is the numeric key ID; attach and detach
also return `rentalId` and `success`. If `add` reports an uncertain outcome, run
`hb ssh-key ls` against the same API and look for the reported fingerprint
before trying again. A missing match does not prove the original request failed.

## Watch GPU availability

```sh
hb compute discover h100 --spot
hb compute discover rtx --min-count 8 --watch
hb compute discover h100 --spot --watch --notify --interval 1m
```

`--spot` includes reported capacity even when your account can't rent it.
The table distinguishes `reported only` capacity from `rentable` offers and
shows the interruption notice when known.

`--watch` polls until Ctrl+C (every 30 seconds by default, with a 10-second
minimum). Add `--notify` for desktop alerts on new on-demand offers or, with
`--spot`, reported spot capacity. The first poll counts as new. On macOS,
allow Script Editor notifications; on Linux, hb uses `notify-send`. If those
aren't available, hb rings the terminal bell and prints the match on stderr.
Watching never rents anything.

With `--json`, each successful poll writes one compact JSON array, including
`[]` when there are no matches. Retry and notification messages go to stderr.

## Rent a machine and use it

`hb compute rent MODEL` selects the cheapest offer for the exact GPU model
(ignoring case). The default is one on-demand GPU in a virtual machine. Use
`--count` to select a size, `--region` to choose a region, `--type bare-metal`
for a dedicated server or `--spot` for interruptible capacity. The preview
shows the current hourly price for the whole machine, not a price lock.

```sh
hb compute discover h100 --count 1 --type vm
id=$(hb compute rent h100 --ssh-key ~/.ssh/id_ed25519.pub) || exit $?
hb compute ls                         # list your active machines
hb compute show "$id"                 # inspect an active or terminated machine
hb compute wait "$id" --timeout 5m    # wait for SSH on every node
hb compute exec "$id" -- nvidia-smi   # run a command and return its exit status
hb compute ssh "$id"                  # open a shell
hb compute forward "$id" 8000         # reach port 8000 at localhost:8000
hb compute cp train.py "$id":         # copy files; -r for directories
hb compute cp -r "$id":checkpoints ./out
hb compute terminate "$id"            # asks first; use --yes in scripts
```

Renting requires a sign-in or API key. If you have one saved SSH key, `rent` uses it.
Choose among several with `--ssh-key-id` and the ID from `hb ssh-key ls`, or
supply a public key file with `--ssh-key`. Review the key and price before
confirming. If needed, hb saves the public key after confirmation, before
requesting a machine. Pass `--yes` in scripts and with `--json`.

`rent` prints the machine ID on stdout. With `--wait`, it reports the ID on
stderr immediately and writes stdout only once SSH is ready. To keep the ID
on timeout, capture it first and run `hb compute wait "$id"` separately.

`rent` never resubmits a create request. If the outcome is unknown (exit 3),
check `hb compute ls` on the same API for the label and region before trying
again. Labels need not be unique. A missing match does not prove failure.

`ls` (alias `list`) includes pending machines, hourly prices when known and
scheduled spot interruptions. `show ID` includes connection details for active
machines. `wait ID` prints the ID once every node answers with an SSH banner.
It does not check your private key. All three commands support `--json`.

The connection commands use `ssh` and `scp` on your PATH. Pass `-i` for a
local private key and `--node` for a node of a multi-node machine (starting
at zero). Put `hb compute exec` flags before the ID. `hb compute forward ID
9000:8888` maps localhost port 9000 to port 8888 on the machine until Ctrl+C.

Disconnecting or cancelling a wait does not stop billing. Terminating the
machine deletes its local disk. Pass `--yes` to terminate noninteractively or
with `--json`.

## Find out what happened to a spot machine

```sh
hb compute ls --spot                   # active spot machines
hb compute history --spot              # recently ended spot machines
hb compute show r_7kd2                 # use a machine ID from history
hb compute history --spot --limit 10 --json
```

`history` lists ended machines, newest first. Omit `--spot` to include all
terms returned by the API. `--limit` sets the page size (1–100, default 25).
If there are more results, pass the next `--cursor` with the same filter and
limit. In JSON, use `items[].rentalId` to identify machines and `nextCursor`
to fetch the next page; `totalCount` is only set on the first page.

For an active spot machine, `show ID` can display the notice period promised
at creation and the scheduled interruption time. For an ended machine, it
shows the API's termination reason and, when reported, the scheduled and
actual interruption times. A machine ending on the spot term does not by
itself mean capacity was recalled.

## Manage Kubernetes clusters

```sh
hb kubernetes gpu-offers                  # GPU types, regions and USD per GPU-hour
hb kubernetes options                     # supported versions and default add-ons
hb kubernetes create training --gpu h100 --gpus-per-node 8 --nodes 2
hb kubernetes ls                          # find the cluster ID, not the display name
hb kubernetes show "$cluster"             # get the Ready condition and node-group ID
hb kubernetes kubeconfig "$cluster"       # print the SSO kubeconfig as YAML
hb kubernetes rename "$cluster" "Training v2"
hb kubernetes scale "$cluster" "$pool" --nodes 3
hb kubernetes delete "$cluster"
```

Commands require a sign-in or API key. With scoped API keys, use `compute:read`
for inspection and discovery; writes and `kubeconfig` require `compute:write`.
Select `--gpu`, `--gpus-per-node` and optionally `--region` from `gpu-offers`.
`create`, `scale` and `delete` require confirmation; pass `--yes` in scripts or
with `--json`. `create` prints the cluster ID on stdout and the request UUID on
stderr before submitting. Billing starts when the cluster is ready. If the
create outcome is uncertain, rerun with `--request-id` set to that UUID, with
otherwise identical create arguments against the same API. A new UUID can
launch a second cluster.

`scale` uses the desired worker count from `show` to guard against concurrent
updates, or accepts `--expected-nodes` to compare against a count you already
observed. If scaling reports a conflict, check `show` before retrying. To
withdraw a scale-up waiting for capacity, pass `--cancel` and set `--nodes`
to the count to return to. Scaling down removes workers. Deletion stops billing
when accepted even if cleanup is still pending. `rename` changes only the display
name; pass `""` to clear it.

`--json` returns the SDK response. `kubeconfig` prints YAML without modifying
`~/.kube/config`; it needs kubelogin and a browser SSO session to use with
`kubectl`. While the control plane is coming up, YAML mode returns an error
without printing YAML, and JSON mode returns `{ "kubeconfig": null }`.
Clusters without downloadable SSO kubeconfig return HTTP 412.

## Network storage volumes

Volume commands require a sign-in or API key. Use `hb volume` for help and
`hb volume options` to see regions, maximum sizes and prices in US cents per
GB-hour. Then select a region and size explicitly:

```sh
hb volume create --region us-central-1 --size-gb 256 --label training-data
hb volume ls --json
# Set volume_id to the storageVolumeId returned by create or ls.
hb volume update "$volume_id" --size-gb 512
hb volume update "$volume_id" --label training-data-v2
# Set id to the ID of an eligible bare-metal machine.
hb volume attach "$volume_id" --machine "$id"
hb volume delete "$volume_id"
```

Creation uses 256 GB increments. If you omit `--label`, the CLI generates a
unique label and shows it on stderr before submission. Creation and resizing
can change hourly storage charges. `delete` permanently removes the volume
and its data; terminating a machine does not delete its volumes. Creating,
resizing and deleting prompt in a terminal; pass `--yes` in a script or with
`--json`. A label-only update does not require confirmation.

Write responses acknowledge the request, not completion. Check `hb volume ls`
for the current status and attachments. `--json` returns the SDK response:
options and ls return arrays; volume records and write responses use
`storageVolumeId` and, where available, `sizeInGb` and `attachedRentalIds`. A
write acknowledged without a response body prints `null`.
Prices use `costPerGbHourCents` for options and `costPerHourCents` for owned
volumes.

The CLI does not retry writes. If creation reports an unknown outcome (exit
status 3), run `hb volume ls --json` against the same API and look for
the submitted label and region. A missing match does not prove creation failed;
verify the result before making another request to avoid duplicate charges.

## Build from source

```sh
make build
./build/hb --help
```

`make build` embeds the Git version, commit SHA, and UTC build time.
A plain `go build` reports `dev` with unknown commit and build time.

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

The Go packages follow the command tree: `hb compute rent` lives in
`cmd/compute/rent.go`, `hb account key set` in `cmd/account/key/set.go`.
Service helpers stay with the commands that use them. Shared code lives in
`internal/`. API requests use [hyperbolic-go](https://github.com/HyperbolicLabs/hyperbolic-go)
with a 15-second timeout and one attempt per poll. Discovery retains the API's
raw JSON for matching options, including fields the CLI does not display.

See [DESIGN.md](DESIGN.md) for how to add a service or command and
[AGENTS.md](AGENTS.md) for the rules for changing the code.
