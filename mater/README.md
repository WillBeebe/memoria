# Memoria Mater Watcher (`github.com/WillBeebe/memoria/mater`)

Read-only Design-B integration binding Memoria's immutable snapshot reader (`bank.Open`) to Mater's `Projection` lifecycle.

## Boundary and Guarantees

- **Zero pollution of root `memoria/go.mod`**: Lives in nested module `memoria/mater/` (`go 1.26.0`) requiring published `github.com/WillBeebe/mater v0.1.0` with a local replacement to `..` (`memoria`), keeping `make -C memoria verify` green and `github.com/WillBeebe/memoria` dependency-free.
- **Design-B pin-only reads**: `Watcher` only opens explicitly approved SHA-256 content pins via `bank.Open(cfg.Root, cfg.Room, pin)`. It never consults `<room>/current` or any mutable manifest head.
- **Synchronous revocation and explicit abstention**:
  - `Approve("")` synchronously invalidates any cached `Forecast` before signaling the loop.
  - Missing, corrupt, or non-pin inputs yield `Forecast{Pin: pin, Reason: "unavailable", Prediction: ""}` (encoded as `"prediction":null`), never retaining an earlier pin's prediction.
  - Zero model calls and zero network calls; the reducer executes deterministically inside `mater.Limits`.

## Run & Test

```sh
make -C memoria verify
make -C memoria test-mater
go -C memoria/mater run ./cmd/memoria-watch -root ../../bank/testdata -room test \
  -pin 7cd14ecc0c8ea67696f491fdfcd4a08654ec0b91e50cb087bff6e51477417dbf,798280f7923e1fa61cb5ec0323d2cb353987d81cbd773138079f26da4bc3b023
```
