"""Check the separate rise and optional-spending panel using the frozen bank."""
from hashlib import sha256
import json
from random import Random
from audit import environment, estimates, replay, root, worlds
from score import compare, summarize

methods = ("none", "cycle", "risk", "rise", "riskFlat", "optional", "sparse")
pairs = [("rise", "risk"), ("risk", "riskFlat"), ("optional", "none"),
         ("optional", "sparse"), ("optional", "risk"), ("risk", "cycle")]
model = (root/"model.json").read_bytes()
assert sha256(model).hexdigest() == json.loads((root/"score.json").read_bytes())["digests"]["model.json"]
predictions, ranks = estimates(json.loads(model)["cells"])
records = {w: {m: [] for m in methods} for w in worlds}
path = root/"follow.bin"
with path.open("rb") as stream:
    for i in range(256):
        env = environment("follow", i)
        refs = {}
        for world in worlds:
            for method in methods:
                log = stream.read(1280)
                if world == "stable":
                    refs[method] = log
                row = replay(log, env, world, int(method != "none"), method, ranks=ranks,
                             stable=refs[method] if world == "silent" else None, forecast=predictions)
                records[world][method].append(row)
    assert not stream.read(1)
rng = Random("memoria-budget-follow-bootstrap-v1")
sample = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]
results = {}
for condition in ("all", *worlds):
    selected = worlds if condition == "all" else (condition,)
    metrics = {}
    for m in methods:
        rows = [r for w in selected for r in records[w][m]]
        summary = summarize([r[:4] for r in rows], 1)
        summary.update(probes=sum(r[4] for r in rows), beforeTarget=sum(r[5] for r in rows),
                       beforeProbes=sum(r[6] for r in rows), earlyProbes=sum(r[7] for r in rows))
        metrics[m] = summary
    deltas = compare(sample, records, selected, pairs)
    results[condition] = dict(metrics=metrics, pairedPoints=deltas)
    print(condition, "rise minus risk (pp)", deltas["rise-risk"])
data = dict(conditions=results, digest=sha256(path.read_bytes()).hexdigest())
(root/"follow.json").write_text(json.dumps(data, indent=2)+"\n")
