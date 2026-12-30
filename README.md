# Car Time backend

Go backend for a car website.

The planned first feature is a list of all car models sold in Germany, old and
new. It is not built yet, and its data source and database are undecided.
Today the server has:

- a health check, `GET /healthz`
- a car search, `GET /cars/search`, which starts with 24 sample cars, some with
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

If the file does not exist, the server creates it on the first start with 24
cars, from
[internal/carstore/starting_cars.json](internal/carstore/starting_cars.json):
15 with real names from Mercedes-Benz, BMW and Toyota, and nine invented ones.
It never replaces an existing file with this starting data. To start again with
it, stop the server and delete the file. Git ignores `cars.json` in the
repository root.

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
| Format | `gofmt -w .` |

## Claude workflow

Changes are built from GitHub issues, called tickets, with the help of Claude
Code agents. [CLAUDE.md](CLAUDE.md) has the full rules.

You need:

- Claude Code
- The GitHub CLI (`gh`), signed in with permission to edit issues, push
  branches and open pull requests

Only tickets opened by the repository owner are processed. Issue and pull
request comments are ignored.

### Steps

Run the `/ticket-` commands in Claude Code, opened in this repository.

1. The owner opens a GitHub issue.
2. `/ticket-spec <number>` adds a `## Spec` section to the issue and the label
   `spec-ready`.
3. Danish reviews the spec, resolves its open questions and adds the label
   `approved`. Agents never add this label.
4. `/ticket-build <number>` checks the ticket, then runs development, testing
   and the draft pull request. It pauses for Danish's go-ahead between stages.
5. Danish reviews and merges the pull request.

`/ticket-build` stops at the check if:

- the label `approved` or the spec is missing
- the spec still has open questions
- the working tree has uncommitted changes

### Agents

| Agent | Job |
| --- | --- |
| `spec-writer` | Writes the spec |
| `developer` | Writes production code |
| `tester` | Writes and runs tests |
| `pr-creator` | Commits, pushes and opens the draft pull request |

### Labels

| Label | Meaning |
| --- | --- |
| `spec-ready` | The spec is ready for review |
| `approved` | Danish has approved the spec |
| `pr-open` | The draft pull request is open |
| `blocked` | May be set if Danish stops a ticket |
