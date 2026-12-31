# Car Time backend

Go backend for a car website.

The planned first feature is a list of all car models sold in Germany, old and
new. It is not built yet, and its data source and database are undecided.
Today the server has:

- a health check, `GET /healthz`
- a car search, `GET /cars/search`, which starts with 42 sample cars, some with
  real names and some invented
- a data handler service for other Go code, which stores the cars in a file
- a page to read about the API and try it, `GET /docs`
- the API described as an OpenAPI file, `GET /openapi.json`

## Run the server

You need Go 1.27.5. There are no third-party Go dependencies.

From the repository root:

```sh
go run ./cmd/api
```

The server listens on port 8080 by default. In another terminal, check that it
is running:

```sh
curl http://localhost:8080/healthz
```

It returns status `200` with `{"status":"ok"}`.

To stop the server, press Ctrl+C (SIGINT) or send it SIGTERM. Running requests
get up to 10 seconds to finish. Send SIGTERM to the server process itself:
stopping only the `go run` process leaves the server running.

Logs are JSON, written to stderr.

### Configuration

| Variable | Default | Valid values |
| --- | --- | --- |
| `PORT` | `8080` | 1 to 65535 |
| `CARS_FILE` | `cars.json` in the directory the server is started from | Path of the [cars file](#cars-file) |

If a variable is set to an invalid or empty value, the server does not start:
it logs an error and exits with code 1. To use another port and file:

```sh
PORT=9090 CARS_FILE=/path/to/cars.json go run ./cmd/api
```

The program does not load `.env` files. Set the variables in the environment.

### Cars file

The cars are stored in one JSON file, so changes survive a restart:

```json
{
  "cars": [
    {"make": "Examplo", "model": "Samplon"}
  ]
}
```

If the file does not exist, the server creates it on the first start with 42
cars, from
[internal/carstore/starting_cars.json](internal/carstore/starting_cars.json):
33 with real names from Mercedes-Benz, BMW, Toyota, Audi, Honda and Nissan, and
nine invented ones. It never replaces an existing file with this starting data,
and it does not migrate an existing file to newer starting cars. To start again
with the current starting cars, stop the server and delete the file: the server
then creates it again with the 42 cars, and this discards all saved changes.
Git ignores `cars.json` in the repository root.

The server does not start, logs an error with the path and exits with code 1
if the file:

- cannot be read
- does not exist and cannot be created, for example because its directory is
  missing or not writable. The server does not create directories.
- is not valid JSON in the layout above, or has unknown fields
- has a car without make or model, or the same car twice
- has no list of cars

An empty list of cars is valid.

A cars file from an earlier version has a `credit` line, which is now an
unknown field, so the server stops at startup. Do one of these:

- Remove the `credit` line from the file. This keeps the saved cars, but does
  not add the new starting cars.
- Delete the file. The next start creates it again with the starting cars. This
  discards all saved changes.

Only one running server may use the file. Do not edit it while the server runs:
the next change would overwrite your edits. The server needs write access to
the directory, because each change writes a temporary file there and then
renames it.

## Search for cars

`GET /cars/search` finds cars by make, model or both:

```sh
curl 'http://localhost:8080/cars/search?make=examplo&model=samplon'
```

| Parameter | Matches |
| --- | --- |
| `make` | The whole make |
| `model` | The start of the model name |

- At least one parameter is required. If both are given, both must match.
- Each value must be 2 to 50 characters long, not counting surrounding
  whitespace, and may be given only once.
- Upper and lower case are ignored. Characters such as `%` and `*` have no
  special meaning, but must be URL-encoded where needed.
- Unknown parameters are ignored.

A successful search returns status `200`:

```json
{
  "cars": [
    {"make": "Examplo", "model": "Samplon"},
    {"make": "Examplo", "model": "Samplon Plus"}
  ]
}
```

Results are sorted by make, then model. Only the first 50 are returned, and
the response does not say if there are more. If nothing matches, `cars` is
`[]`.

The cars come from the [data handler service](#data-handler-service). Some
of the starting cars have real names and some are invented. All were typed by
hand, not copied from a third-party source.

Because the whole make must match, `make=mercedes` finds nothing. Search for
`mercedes-benz` instead.

Errors look like this:

```json
{"error": {"code": "invalid_request", "message": "give make, model or both"}}
```

| Status | `code` | Meaning |
| --- | --- | --- |
| `400` | `invalid_request` | A parameter is missing or invalid |
| `502` | `source_error` | The car source failed |
| `504` | `source_timeout` | The car source took longer than 10 seconds |

## Data handler service

The package `internal/carstore` is the one place that gets, adds, updates and
deletes cars. The car search uses it too. Other Go code calls its four
functions. There are no HTTP endpoints to add, update or delete cars.

| Function | What it does |
| --- | --- |
| `Get` | Returns all cars that match a make, a model or both, or all cars if neither is given |
| `Add` | Stores a new car |
| `Update` | Changes the make and model of a car |
| `Delete` | Removes a car |

- `Get` matches and sorts like the search, but has no limit of 50.
- The other functions find a car by its exact make and model, so `Samplon` and
  `samplon` are different cars. Whitespace around names is removed.
- A change is saved before the function returns. If it fails, nothing changes.
- Callers can check for `ErrNotFound`, `ErrAlreadyExists`, `ErrInvalidName` and
  `ErrStorage` with `errors.Is`.

Callers do not see how the cars are stored. A later move to a database changes
only this package.

## API documentation

With the server running, open <http://localhost:8080/docs> in a browser. The
page describes each endpoint. To send a real request, open an endpoint, choose
"Try it out", fill in the parameters and choose "Execute". The page then shows
the real response.

The page is always on, needs no login and loads nothing from other servers.

`GET /openapi.json` returns the OpenAPI (Swagger) file that the page shows:

```sh
curl http://localhost:8080/openapi.json
```

The file is [internal/docs/openapi.json](internal/docs/openapi.json). It is
written by hand and built into the program. When you add or change an
endpoint, update it in the same pull request. Restart the server to see the
change.

The page uses Swagger UI, from the npm package `swagger-ui-dist` 5.36.0,
licensed under Apache-2.0. Its unmodified files and licence texts are in
[internal/docs/swagger-ui/](internal/docs/swagger-ui/).

## Development commands

Run these from the repository root:

| Task | Command |
| --- | --- |
| Build | `go build ./...` |
| Test | `go test ./...` |
| Check | `go vet ./...` |
| Code check | `golangci-lint run` |
| Format | `gofmt -w .` |

## Code check

[golangci-lint](https://golangci-lint.run/) checks all Go code against the rules
in [.golangci.yml](.golangci.yml). Use version 2.16.0.

### Install golangci-lint

1. Run this command, from the
   [official install page](https://golangci-lint.run/docs/welcome/install/local/):

   ```sh
   curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b $(go env GOPATH)/bin v2.16.0
   ```

2. Make sure that the directory `$(go env GOPATH)/bin` is on your `PATH`.
3. Check the version. This prints `2.16.0`:

   ```sh
   golangci-lint version --short
   ```

It is a separate program, so `go.mod` does not change.

### Run the check

From the repository root:

```sh
golangci-lint run
```

It checks the whole repository every time, not only the changed code.

| Exit code | Meaning |
| --- | --- |
| 0 | No problems |
| 1 | Problems found |
| Any other | The check could not run properly |

`golangci-lint run` also exits with 0 if `.golangci.yml` is missing or has an unknown setting, so run `golangci-lint config verify` first.

After a change to `.golangci.yml`, run `golangci-lint config verify`.

### Rules

| Rule | Production files | Test files (`_test.go`) | Checked by |
| --- | --- | --- | --- |
| Standard rules | Yes | Yes | `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused` |
| File name | Lower case with underscores, digits allowed | Same | `revive`, rule `filename-format` |
| File length | At most 300 lines | At most 600 lines | `revive`, rule `file-length-limit` |
| Function length | At most 60 lines and at most 40 statements | No limit | `funlen` |
| Line length | At most 140 characters | Same | `lll` |

- File length includes comments and blank lines.
- Function length counts the lines between the first and last line of the
  function, without comment lines.
- In line length, a tab counts as 1 character. Import lines and `//go:`
  directives are not checked.
- For a test file with more than 600 lines, the message names the limit 300.
  The real limit is 600.

An exception needs Danish's approval. It is a `//nolint:<linter>` comment with
the reason or, if that does not work, an exclusion for that file and rule in
`.golangci.yml`.

## Claude workflow

Changes are built from GitHub issues, called tickets, with the help of Claude
Code agents. [CLAUDE.md](CLAUDE.md) has the full rules.

Only tickets opened by the repository owner are processed. Comments are ignored,
except the owner's own comments on a ticket, which are read when the spec is
written.

### Steps

Danish controls the workflow with labels. Two labels start work on GitHub, in
[ticket-workflow.yml](.github/workflows/ticket-workflow.yml), and only when the
repository owner adds them to their own ticket.

1. Open a GitHub issue and add the label `needs-spec`.
2. Claude adds the sections `## Questions` and `## Spec` to the issue. The spec
   contains a checklist.
   - If something is unclear, the issue gets the label `needs-answers`. Answer in
     one or more comments, then add `needs-spec` again.
   - Without open questions, the issue gets the label `spec-ready`.
3. Review the spec, tick the checklist items to build and add the label
   `approved`. Only ticked items are built. Agents never tick items or add this
   label.
4. Claude develops, tests, runs the code check and opens a draft pull request,
   without pauses. It fixes problems at most 3 times.
   - The issue gets the label `pr-open`.
   - If something is missing from the approval, the issue goes back to
     `spec-ready` or `needs-answers`, with a comment.
   - If the build cannot finish, the issue gets the label `blocked`, with a
     comment. The work so far is saved on the branch `ticket-<number>`.
5. Review and merge the pull request.

To change a spec, continue a blocked ticket or change an open pull request,
comment on the issue and add `needs-spec` again. This clears the ticks and the
approval. After the next approval, the build continues on the same branch.

To trace a change: a fact in a `CLAUDE.md` file ends with its ticket number, the
ticket holds the questions, answers and spec, and the pull request lists each
checklist item with its tests. Older facts may have no number.

### One-time setup on GitHub

- Add the repository secret `CLAUDE_CODE_OAUTH_TOKEN`. `claude setup-token`
  creates the token, which is valid for one year.
- Turn on **Settings > Actions > General > Allow GitHub Actions to create and
  approve pull requests**.
- Create the labels listed below.

Run logs are public, like the repository.

### On a computer

`/ticket-spec <number>` and `/ticket-build <number>` do the same work in Claude
Code, opened in this repository. Tickets that change files in `.claude/` or
`.github/workflows/` must be built this way, because the run on GitHub is not
allowed to change them. To keep the label `approved` from starting a build on
GitHub, first turn the workflow off with
`gh workflow disable ticket-workflow.yml`, and later on again with `enable`.

You need:

- Claude Code
- The GitHub CLI (`gh`), signed in with permission to edit issues, push
  branches and open pull requests
- [golangci-lint](#install-golangci-lint) 2.16.0. The workflow file names the
  same version, so change both together.

### Agents

| Agent | Job |
| --- | --- |
| `spec-writer` | Writes the questions and the spec with its checklist |
| `developer` | Writes production code |
| `tester` | Writes and runs tests |
| `code-checker` | Runs the code check and reports problems, changes nothing |
| `pr-creator` | Commits, pushes and opens the draft pull request |

### Labels

| Label | Meaning |
| --- | --- |
| `needs-spec` | Set by Danish: write or update the spec |
| `needs-answers` | Danish needs to answer questions in the ticket |
| `spec-ready` | The spec has no open questions and is ready for review |
| `approved` | Set by Danish: build the ticked checklist items |
| `pr-open` | The draft pull request is open |
| `blocked` | A run could not finish. A comment says why |
