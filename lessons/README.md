# Shared experiment memory

Use this read-only catalog when choosing a baseline, a control or a follow-up. Each record in [records.json](records.json) names a room, an evidence file in one of the three repositories, its SHA-256 digest, a finding and any relevant implementation. Several files can belong to the same study. The catalog contains no individual examples or transcripts. It never trains a model, writes a bank observation or enables a live policy.

From the Memoria root, search by room or keyword, check the local evidence, or audit all three trusted checkouts.

```sh
go run ./cmd/lessons -room coding -find rework
go run ./cmd/lessons -find "shortcut"
go run ./cmd/lessons -source memoria -verify memoria=.
go run ./cmd/lessons -audit -verify memoria=. -verify cogitamus=../cogitamus -verify nectere=../nectere
```

For Go callers, `lessons.Find(room, term)` gives independent copies. Call `lessons.Check(id, room, roots)` on the original ID with a map of repository names to trusted `fs.FS` roots. File access and hash errors return `Withhold` and an error. The [Fari rule](policy.fari) withholds across rooms and for a recorded hold. A study is a hypothesis, a control is a comparator, and a baseline applies only to the recorded task. The study summaries support experiment design. A digest alone cannot replicate the scientific result.

The full audit checks registered entries in the Nectere protocol table, the Cogitamus lab guide and [Memoria retention guide](../docs/retention.md). It checks the primary evidence for each catalog record and the existence of referenced libraries. A library link can identify a comparator or reusable part of the study. Some records only carry a finding. Historical harnesses retain their own toolchains.

When adding a study, record the control, observed outcome, limitations and code link. Give it a stable ID and use the exact register path for `protocol` where present. Compute the primary evidence digest with `shasum -a 256` on the reviewed archive. Keep failed experiments and prior evidence intact. Add decision and counterexample tests before changing a shared behavior. Run the audit again. After editing Fari, regenerate from this directory with `faric go -package policy policy.fari > internal/policy/policy_gen.go` and run `go test ./...` from the repository root.
