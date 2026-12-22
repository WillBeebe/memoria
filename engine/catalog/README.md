# Organize notes inside one Memoria scope

A host supplies the source notes. Cogitos propose room names and lists
of note IDs. Memoria checks the entire partition before one atomic
publication. A room can group related memories without giving its
organizer authority to edit the original text.

1. Call `catalog.Validate(notes)` before dispatching work. Keep a host
   copy of the complete source set. Each ID must be unique in the scope.
2. Call `catalog.Publish(c, scope, expected, notes, plan)` with the
   complete set and the proposed groups. Use version zero to create a
   catalog. A duplicate, foreign or omitted ID rejects the plan. A stale
   version returns `engine.ErrStale`. Neither failure changes any room.
3. Pass a view from `c.View(scope)` to `catalog.Open(view, scope)`.
   It returns the rooms and version pinned at view creation. Room names
   and note IDs within each room are sorted in ASCII order.
4. For a partial handoff, pass the host view and an explicit list of room
   names to [`catalog.Export`](catalog_test.go). It creates a separate
   coordinator with the requested subset under the same scope name at
   version one. An empty, repeated or unknown name fails the entire
   export. Call `Save` on the new coordinator to transfer that subset.

The host chooses the [scope grant](../README.md) before a model proposes
any room names. All rooms in a scope share visibility. Put unrelated
users' private records in separate scopes. Check the actual contents of
a proposed group before sharing. A model can misclassify a note, and
the partition check verifies membership only. The snapshots are plaintext.

## Format and limits

The scope payload is canonical Go JSON with schema `memoria-catalog-v1`.
Opening a catalog rejects changed ordering, unknown fields, duplicate
keys and malformed data. A catalog holds 1–4,096 nonempty rooms and
1–65,536 distinct notes. Its encoded size is at most 16 MiB.
Room names are 1–63 ASCII bytes, beginning with a lowercase letter or
digit and allowing hyphens thereafter. Note IDs are 1–128 ASCII bytes,
beginning with a letter or digit and allowing hyphens and underscores
thereafter. Note text must contain a non-whitespace character and fit
in 64 KiB of valid UTF-8. Text is preserved exactly.

From the Memoria root, run `go test -race -short ./engine/catalog`.
