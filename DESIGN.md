# Designing hb

Start with the task someone wants to accomplish, not the API call that
implements it. Write the shell session first. Could someone find the first
command from `hb --help`, tell what it will cost, and use its result in the
next command without parsing a table?

This is a guide for contributors. See the [README](README.md) for shipped
commands and [AGENTS.md](AGENTS.md) for implementation and test rules.

## Where a command belongs

The root belongs to the platform. A top-level command should be one of:

- A platform operation, like `hb version`. Reserve `hb status` for a view
  across services, not a list of one service's resources.
- A service, like `hb compute`.
- An account or shared resource, like `hb account`, `hb ssh-key` or
  `hb volume`. A volume has a life of its own, even when no machine uses it.

Within a service, prefer `hb <service> <verb> [arguments]`. Add a resource
noun only when the service manages distinct kinds of objects. For example,
a managed Kubernetes service could have both `hb kubernetes cluster create`
and `hb kubernetes node-pool create`. Don't register placeholders for
services or operations that aren't available.

Keep the service name even on frequently used commands. `hb compute exec`
and a sandbox's `exec` can use different transports, credentials and IDs.
Don't guess the service from an ID or try several APIs to find a match.

## Choose words users know

Use the same verb for the same task. Prefer `ls` (with `list` as an alias)
for a collection and `show ID` for one object. Use `create` and `delete`
where they describe the actual lifecycle. When the work differs, name it:
people **rent** a machine, **run** a container and **submit** a batch job.
Stopping a process, deleting its disk and ending billing are different
promises. Say which ones a command makes.

For compute, **discover** answers “what can I rent?” and **ls** answers
“what do I have?”. Call the resource a **machine** in help, tables and
errors. The SDK can still call it a rental. Don't rename API fields in
structured output to match display text.

Use positional arguments for the main subject and flags for choices. Make
operations on existing resources take an explicit ID. A label is useful for
recognizing a machine, not for deciding which machine to terminate.

## Design for a terminal and a shell

Consider both halves of a workflow:

```sh
hb compute discover h100 --count 2
id=$(hb compute rent h100 --count 2 --wait --yes) || exit 1
hb compute exec "$id" -- nvidia-smi
```

- Put the result on stdout. For a single creation, make the default result
  the ID. Put progress, prompts and next steps on stderr. Keep a remote
  program's streams and exit status intact.
- Offer structured output on commands that return data. Keep it free of
  styling and progress messages. Don't force a formatter onto an interactive
  SSH session or a byte stream.
- Define what `wait` means for the service. A machine accepting SSH on all
  nodes is not the same as a provisioning request being accepted. If waiting
  fails after creation, report the ID and how to inspect the resource.
- Before spending money or destroying data, show the target and consequences.
  State the units and scope of a price. A quoted hourly rate for the whole
  machine is a snapshot, not a price lock. Require explicit confirmation
  before the first write, including setup writes. In scripts and JSON mode,
  require `--yes` instead of prompting. Never reuse a previous confirmation.
- Distinguish a rejected request from an unknown outcome. Never repeat an
  ambiguous write. Say how to check what happened, preserve the wrapped
  error and let `hb` return exit status 3 for an unresolved outcome.

Keep bare `hb` short. Use root help to find a service, service help to find
an action and leaf help to explain arguments, examples and side effects.
An error should suggest a valid next command, not print an entire help page.

## Make the Go tree match the command tree

A group owns a package. Its registration file has the group's name. Put
one leaf command per file in the parent package and tests beside it.

| Command | File |
| --- | --- |
| `hb compute` | `cmd/compute/compute.go` |
| `hb compute discover` | `cmd/compute/discover.go` |
| `hb compute rent` | `cmd/compute/rent.go` |
| `hb account key set` | `cmd/account/key/set.go` |

Register a service once in `cmd/root.go`. Let the service register its own
children. Keep service helpers private to that package until another package
needs them. For example, `rent --wait` and `wait ID` should use the same
readiness check, but a batch job need not implement an SSH readiness method.
Share configuration, API setup, confirmation and rendering under `internal/`;
don't create a universal resource interface just because two services have
an `ls` command.

Follow the constructor and `prepare`/`run` split in [AGENTS.md](AGENTS.md).
Validate flags and the API URL before reading credentials or stdin. Use the
same validation for shell completion, which may bypass normal execution.
Completion must be read-only, bounded and silent on failure.

## Before opening a PR

Try the command from the root, not just its constructor. Check help, a
successful pipeline and a failure a user can recover from. Test with a fake
API and captured streams. For writes, assert what **didn't** happen on a
refusal, invalid input or a second invocation of the same command object.
Update the README with runnable examples and run `make check`.
