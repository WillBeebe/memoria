# Cogito routes observations to Memoria

The router accepts observations in any order. Each names a source, a time slot, a field and a level. The graph locates an endpoint by following the slot and field edges from the source. A separate trusted table fixes which source, slot, field, room and channel that endpoint can represent.

[One Fari policy](policy.fari) checks the origin and destination, then chooses the address within the room. The host supplies field names and their order. A room holds four three-bit fields. Each field has two addresses. The upper bit selects one address and the lower bits count how many of three thresholds the level crosses. The [Go router](router.go) passes the resulting twelve events to the existing bank learner.

## A musical example

For the Cogitamus vinyl study, the host declares 24 beats of a synthetic score. For beat 7, the graph follows `vinyl → 7 → tone` to channel 2 of `vinyl-score-v1-07`. At level 6, the router sends two positive outcomes and one negative to address 5. The same rule works for all four fields.

| Field | Channel | Two addresses |
|---|---:|---|
| Note | 0 | 0, 1 |
| Harmony | 1 | 2, 3 |
| Tone | 2 | 4, 5 |
| Dynamics | 3 | 6, 7 |

The [host](bridge/testdata/host.go) uses the public `nectere/v2/cogitamus/graph.Snapshot`. We shuffled the 96 fields, made 96 graph lookups and checked 648 counters across 24 rooms against independently published snapshots. All matched. Removing the tone edge on beat 7 blocked the batch. A forecast or held-out input also blocked it.

Run from Memoria with the three sibling checkouts. The replay creates a temporary Go module to keep the native bank independent of the runtime. It needs no credentials, network, publisher or active service.

```sh
go test -race ./cogito/...
./cogito/run.sh
go -C ../fari/wire run ./cmd/faric go -package policy ../../memoria/cogito/policy.fari |
    cmp - cogito/internal/policy/policy_gen.go
```

## Use with other sources

Bind a stable graph implementing `Lookup` and an independent map of allowed endpoints with `cogito.New`. Use `Route` for one observation or `Plan` with a writer ID for complete groups. Only labels reach the graph. A plan contains one standard `bank.Contribution` per complete room in lexical room order. Missing, duplicated and crossed fields yield no plan. Binding a new graph version requires a fresh router.

The first version supports four fields of eight levels per group. The host declares the routes and verifies the source of every observation. The policy cannot authenticate those claims. It learns no schema from audio. The caller still owns publication, expected versions, writer uniqueness and the decision to use a plan. Applying several plans to storage has no cross-room atomicity guarantee. See the [advisory boundary](../docs/advisory-boundary.md).

## Follow a learned song

Run `./cogito/run.sh --learned` to replay the pinned Cogitamus vinyl induction bundle. The [reader](bridge/testdata/discovered.go) builds a Nectere snapshot from the 213 recovered nodes. Starting at the root, it follows every join, voice and mix through `Lookup`. It then checks the entire event order, durations and tones against a separate expansion of the same bundle.

All 24 events matched in 260 lookups. Node 194 plays the same 1.5-second phrase at 1 and 7 seconds. Removing the last event's voice edge blocked the entire result. This checks whether Nectere preserves the learned structure. The original recording and its score stay outside this replay.
