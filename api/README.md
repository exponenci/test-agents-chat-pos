# API contracts

This directory is the authoritative Protobuf source. Packages are versioned as `pos.<domain>.v1`; generated Go and ConnectRPC bindings are committed under `gen/go/`.

Run:

```bash
buf lint
buf breaking --against '.git#branch=main'
make generate
```

Compatibility rules:

- Never reuse or renumber an existing field number.
- Reserve removed field numbers and names.
- Add a new `vN` package for an intentionally incompatible API.
- Keep commands imperative and events past tense.
- Prefer typed messages/enums over unstructured maps at durable boundaries.
- Keep workspace identity explicit on tenant-scoped operations.
- Keep `provider_account_id` on transport identities: it distinguishes user-visible bots that share one provider and Gateway.

Generated bindings are build artifacts, not an implementation. A service is reachable only after its handler is implemented and mounted by a command. At present, `internal/api` implements the Workflow command/query services; the other schemas define the intended surface but are not yet exposed.
