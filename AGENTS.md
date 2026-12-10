# Changing hb

The README explains how hb behaves. This file is the rules for changing the
code. They come from John McBride's commits on
[#3](https://github.com/HyperbolicLabs/hb/pull/3), linked under each heading.
Agree a rule change with John rather than working around it.

## Commands

From [36a87df](https://github.com/HyperbolicLabs/hb/pull/3/commits/36a87df9047bc86c3336ed4e095b4cead240bdef)
(separate command setup from execution).

- Each command is a constructor pair: `NewXCmd()` calls `newXCmd(&xCommander{})`,
  so tests can pass in state. `Short` and `Long` are package constants.
- `PreRunE` calls `cmder.prepare(cmd)`: resolve config and validate every flag
  and URL. `RunE` only calls `cmder.run(cmd)`.
- Reset per-run state (seen maps, warned flags) in `prepare`, not in the
  constructor. A command object can run more than once.
- No package-level variables as test seams. Give the commander or `query` a
  field instead, as `query.minimumInterval` does.
- One subcommand per file. A command with no flags or state stays a plain
  function (`runRemove`, `showKey`).

## API

From [15bd8c6](https://github.com/HyperbolicLabs/hb/pull/3/commits/15bd8c64260c2ffb4e9874d58d6c4b84cbcf463d)
(use hyperbolic-go for API requests).

- Every request goes through `internal/client.New`, which wraps hyperbolic-go
  with a 15-second timeout, the `hyperbolic-cli` user agent, and no retries.
  `cmd/` never imports `net/http`.
- Retries belong to the caller's loop, such as `poll`.
- When the SDK lacks a field, project it from the raw JSON and keep the raw
  bytes so `--json` loses nothing, as `internal/rentaloptions` does. Do not fork
  the SDK's types.
- Check API errors with `hyperbolic.IsUnauthorized` and `hyperbolic.StatusCode`,
  and wrap them with `%w`.

## Secure API URLs

From [dd40d76](https://github.com/HyperbolicLabs/hb/pull/3/commits/dd40d767639725781e60a07300ced640714686e9)
(require secure API URLs before sending credentials).

- API URLs must be HTTPS. Plain HTTP is allowed only on loopback.
  `client.ValidateBaseURL` checks this.
- Nothing reads stdin, reads a secret or sends a request until `prepare` has
  validated the URL.

## Configuration

From [c83d9ad](https://github.com/HyperbolicLabs/hb/pull/3/commits/c83d9ad692ee33c4daafb9f842feea3943af26db)
(resolve CLI configuration with ophio).

- Read settings only through `internal/config`. It layers default, file,
  environment, then an explicit flag, using ophio. Nothing else calls
  `os.Getenv`.
- Register `--api-url` with `config.AddAPIURLFlag` and resolve it in `prepare`
  with `config.ResolveAPIURL`. The environment is read when the command runs,
  never when it is constructed. A flag overrides only when the user set it.
- Saving keeps keys hb does not know, and never saves environment or flag
  values.

## Writing secrets

From [8e8559a](https://github.com/HyperbolicLabs/hb/pull/3/commits/8e8559a9616f02cc1694906e6a91b9530dbf0cab)
(write credential configuration privately and atomically).

- Config writes go through `writeConfig`: a 0600 temp file in the same
  directory, synced, closed, then renamed over the old file. Never write in
  place or through a symlink.

## Tests

- Use `httptest.Server` with `--api-url`, `t.Setenv`, `XDG_CONFIG_HOME` set to
  `t.TempDir()`, and `cmd.SetIn`, `SetOut` and `SetErr`.
- Any new path that sends a key or a request gets a test that an unsafe URL
  fails in `prepare` with no request sent and no stdin read. See
  `TestPreparationRejectsUnsafeURLWithoutFetching`.
- Run `make check` before pushing.

## Docs

From [e7b0acf](https://github.com/HyperbolicLabs/hb/pull/3/commits/e7b0acf400b04518862d219cde3b221c30c1e4b0)
(remove unnecessary migration doc).

- Behaviour goes in the README. Do not add porting or migration notes.
