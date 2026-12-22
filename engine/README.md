# Coordinate Cogitos with separate memories

The Go package `github.com/WillBeebe/memoria/engine` lets a host give each
worker a fixed view of its inputs. Workers return proposals. The host
validates them and chooses which ones to publish.

```go
func inspect(ctx context.Context, c *engine.Coordinator) ([][]byte, error) {
    var tasks []engine.Task
    for _, scope := range []string{"books/words", "books/dates"} {
        v, err := c.View(scope)
        if err != nil {
            return nil, err
        }
        tasks = append(tasks, engine.Task{
            ID: scope, View: v,
            Work: func(ctx context.Context, v engine.View) ([]byte, error) {
                data, _, err := v.Read(scope)
                return data, err
            },
        })
    }
    return engine.Run(ctx, tasks)
}
```

Start with `c := engine.New()`. Call `c.Publish("books/words", 0, data)`
to create version 1. To change it, supply the version read from a fresh
view. A stale version returns `ErrStale`. Each publication updates one scope.
A view pins the requested versions together, including absent values.
Publication and reads both copy bytes.

Scopes have up to 255 ASCII bytes. Each slash-separated segment starts with
a lowercase letter or digit and contains 1–63 lowercase letters, digits,
hyphens or underscores. Access is exact. A grant for `books` gives no
access to `books/words`. Reading an ungranted name returns `ErrDenied`
regardless of its existence. A granted but absent name returns `ErrMissing`.

`Run` requires unique nonblank task IDs. It starts a goroutine per worker,
returns results in input order and never publishes them. If a worker
fails, its siblings receive cancellation. The host waits for them before
discarding the batch. Workers must honor their context.

## Hand a worker a portable subset

The [runnable example](example_test.go) exports `books/index` and Fred's
reading position in `conversations/fred`. Anna's position stays with the
original host. With `v, err := c.View("books/index", "conversations/fred")`,
check the error and call `v.Save(w)`. This writes just the granted values
as of view creation, with their original versions. Absent grants leave
no record. A zero view exports an empty snapshot.

The receiving host calls `engine.Load(r)` and chooses fresh grants.
It owns an independent copy of everything sent. Later publications on
either host leave the other copy unchanged.

## Let a coordinator organize a catalog

The [organizer](organize/team.go) assigns new notes to disjoint writers
and asks a coordinator to revise the existing room assignments. A host
supplies a fresh constrained generation function for each Cogito using
the [model API](model/model.go). All functions can share model weights.
Each agent proposes one room name per input, in order. The host keeps
the original IDs and text and validates the complete partition before
publishing one version. Repeated IDs, missing labels, stale writes or a
worker error leave the batch unpublished.

```go
func ingest(ctx context.Context, c *engine.Coordinator, scope string,
    version uint64, notes []catalog.Note, generate model.Generate) (organize.Revision, error) {
    team := organize.Team{Coordinator: generate.Coordinator()}
    for range 4 {
        team.Writers = append(team.Writers, generate.Writer())
    }
    return team.Ingest(ctx, c, scope, version, notes)
}
```

Use a concurrency-safe generator. The coordinator receives **all** notes
in this one scope on every revision. Keep separate permission boundaries
in separate scopes, such as `conversations/fred` and `conversations/anna`.
Inside a scope the model can organize the contents as it sees fit.
The host can use [catalog.Export](catalog/README.md) to issue a narrower
snapshot. Treat room names as potentially sensitive information.
The [reader](recall/README.md) builds an index from a pinned grant.

## Learn from resolved misses

The optional [adaptive reader](adaptive/README.md) adds verified source
pairs to a versioned catalog and derives new room assignments and links.
Readers can finish work on earlier versions. The [paired study](lab/adapt/README.md)
checks what happens after each feedback wave and again on 48 new notes.
Keep flat search and fixed links as controls. Every lookup uses the
same host grant, regardless of which links are active.

## Connect Nectere over Comlink

Run [the build helper](bridge/build.sh) to build the opt-in Nectere host
and Memoria peer together. The core Go module still has no Nectere
dependency. The peer runs in a separate process. The host bootstrap
pipes establish temporary public identities and readiness. Signed Fari v1
messages carry the inventory, questions, allowed IDs, evidence and final
acknowledgement on a local Comlink call. The Nectere Supervisor can bind a
reader to an agent's allowed rooms and a shared request budget. The
experiment CLI also offers a flat search across the whole authorized scope.

[Try the replay](lab/README.md) with a fresh Cogito. The learned labels
helped over a shuffled catalog, but restricting retrieval to one or two
rooms lost evidence on this panel. Keep flat search available to callers
who already have the full scope grant.

## Persistence and trust

`c.Save(w)` writes all current scopes in sorted order. `engine.Load(r)`
checks the format, ordering, versions and SHA-256 checksum before returning
a separate coordinator. The checksum detects accidental changes. Use
trusted, size-bounded input and protect every snapshot. Each included
value is stored in plaintext. Check payloads before export since a granted
value can itself contain references or copies of unrelated data.

These views limit what cooperating Go workers receive. They cannot
isolate arbitrary code, captured references or other process resources.
The host controls the publisher, scope grants and payload validation.
Keep sensitive data and held-out answers out of snapshots. Keep worker
proposals separate from verified observations in the
[advisory bank](../docs/advisory-boundary.md).

Run `go test -race -short ./engine` from the Memoria root.
