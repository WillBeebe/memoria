# When to trust a retrieved answer

Fit one cutoff using resolved historical questions. Keep the questions
used for evaluation separate. If retrieval was trained on the calibration
books, produce each calibration prediction with its question held out.
The host supplies one percentage per signal, taking the minimum across
required facts. Higher is better. Use zero coverage for missing evidence.

```go
model, err := reliability.Fit(history)
if err != nil {
    return false, err
}
return model.Trust(current)
```

[Fit](reliability.go) compares withholding everything, accepting every
covered question, and testing a single signal against 10, 20, …, 100.
An active rule needs at least five accepted examples. Each correct
acceptance earns one point, each wrong acceptance costs two, and each
abstention scores zero. Zero or negative gain withholds everything.
Ties favor fewer errors, lower cutoffs, then coverage, margin, agreement,
support and proximity in that order.

The JSON model records total, accepted and correctly accepted calibration
counts. These counts describe the fit. Report coverage and correctness on
new cases separately. The digest detects changes to those counts, the
rule or the underlying Fari policy. Keep a trusted copy of the snapshot.
`Trust` checks the model and evaluates the same [Fari decision](policy.fari)
used during fitting. Invalid inputs return false with an error.

Run from the Memoria root.

```sh
go test -race -short ./cogito/reliability/...
go -C ../fari/wire run ./cmd/faric go -package policy ../../memoria/cogito/reliability/policy.fari |
    cmp - cogito/reliability/internal/policy/policy_gen.go
```
