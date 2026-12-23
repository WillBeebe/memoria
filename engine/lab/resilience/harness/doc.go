// Package harness implements the Pkg 10 practice-wave resilience harness over
// Memoria's versioned engine, catalog, and adaptive graph primitives.
//
// It preserves Memoria's advisory invariant: zero Nectere or external module
// dependencies, immutable pinned engine.View snapshots, exact scope grants
// without expansion across links, stale-version CAS fencing, and strict
// isolation of answer keys and reader transcripts from stored memory state.
package harness
