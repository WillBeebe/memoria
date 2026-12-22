# Cite the evidence before giving the answer

`Generate.Prove` asks one independent Cogito call to answer a short
question from at most two notes. The caller supplies the authorized notes.
The same instruction applies regardless of their source. The constrained
reply lists the first source, an optional second source and a literal answer,
in that order. The schema limits each citation to an input ID or an empty
string. With missing evidence, the reader should return three empty strings.

For a direct fact, the first ID identifies its source. For an indirect
question, the first ID identifies the intermediate link and the second
identifies the next fact. The model decides how many facts it needs.

```go
candidate, err := generate.Prove(ctx, question, notes)
if err != nil {
    return model.Answer{}, err
}
return candidate.Supported(notes), nil
```

Keep the raw candidate private. [Supported](proof.go) checks the input notes
and looks for the exact answer as a case-sensitive substring of a cited
note. The [Fari decision](proof.fari) requires a known first ID, a known
and different second ID if supplied, and a literal match. Failure yields
an empty answer with no sources.

A match establishes that the text occurs in a cited source. It cannot
determine whether the reader omitted a needed hop, selected the right
person or answered the question. Score these properties separately.

Run from the Memoria checkout.

```sh
go test -race -short ./engine/model
go -C ../fari/wire run ./cmd/faric go -package proof ../../memoria/engine/model/proof.fari |
    cmp - engine/model/internal/proof/proof_gen.go
```
