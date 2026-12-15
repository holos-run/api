# api

The public contract of the Holos API, `holos.api.v1`: the protobuf
definitions, and the Go and Connect code generated from them.

The Holos API is resource-oriented and follows the Google
[AIPs](https://google.aip.dev). The server that implements it is a separate,
private program. This repository holds only the contract, so the public
`holos` CLI and any other client or provider can build against it.

## Resources

| Resource | Name | Methods |
|---|---|---|
| Organization | `organizations/{organization}` | Get, List, Create, Delete |
| Project | `projects/{project}` | Get, List, Update (`parent` only) |
| Kind | `projects/{project}/kinds/{kind}` | Get, List |
| Layer | `projects/{project}/layers/{layer}` | Get, List, Create, Delete, StreamLayerLogs |
| Stack | `projects/{project}/stacks/{stack}` | Get, List, Create, Update, Delete, StreamStackLogs |
| PostgresInstance | `projects/{project}/postgresInstances/{postgres_instance}` | Get, List, Create, Delete |
| ValkeyInstance | `projects/{project}/valkeyInstances/{valkey_instance}` | Get, List, Create, Delete |
| Bucket | `projects/{project}/buckets/{bucket}` | Get, List, Create, Delete |

A kind is a template defined by the platform. A stack is the collection of
containers deployed as a unit, made from a stack kind; a preview is a stack
whose kind is a preview kind. A stack lists its layers in order, lowest
first, and any number of stacks can list the same layer. A workload may
depend only on layers below its own.

Create, Update and Delete of layers, stacks and data services return a
`google.longrunning.Operation` whose metadata is `OperationMetadata`.

## Layout

- `proto/holos/api/v1/` holds the `.proto` files.
- `gen/holos/api/v1/` holds the generated Go messages, package `apiv1`.
- `gen/holos/api/v1/apiv1connect/` holds the generated Connect clients and
  handlers.

The generated code is checked in, so a consumer needs only:

```bash
go get github.com/holos-run/api
```

## Regenerate

Install the tools once, then generate, lint and build:

```bash
make tools
make generate
make lint
make test
```

`make lint` runs `buf lint` and Google's `api-linter`. `make breaking`
compares the protos with `main`. CI runs all of these on every pull request
and fails if `gen/` is not up to date.

## License

Apache 2.0. See [LICENSE](LICENSE).
