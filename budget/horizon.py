"""Score only independently verified, matched 10,000-round trajectories."""
import json
from pathlib import Path
from random import Random

root = Path("build/horizon")
frozen = Path("budget/results")
data = json.loads((root/"audit.json").read_bytes())
first = json.loads((frozen/"follow.json").read_bytes())
worlds, methods, steps = (data[k] for k in ("worlds", "methods", "steps"))
rows, daily = data["networks"], data["daily"]
if not __debug__:
    raise RuntimeError("Assertions required")
assert len(rows) == 256 and all(len(row) == 32 for row in rows)
assert steps[0] == 96 and steps[-1] == 10000
assert data["trace"] == (root/"trace.txt").read_text().strip()
rng = Random("memoria-budget-10000-bootstrap-v1")
samples = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]


def paired(a, b, n):
    diff = [x-y for x, y in zip(a, b, strict=True)]
    draws = sorted(sum(map(diff.__getitem__, sample)) for sample in samples)
    return [round(100*x/n, 6) for x in (sum(diff), draws[249], draws[9749])]


def crossings(a, b):
    gain = 0
    first_positive = None
    last_nonpositive = 96
    for t, (x, y) in enumerate(zip(a, b, strict=True), 1):
        gain += x-y
        if t > 96:
            if gain <= 0:
                last_nonpositive = t
            elif first_positive is None:
                first_positive = t
    lasting = last_nonpositive+1 if last_nonpositive < 10000 else None
    return dict(firstPositive=first_positive, lasting=lasting)


def summarize(world):
    indices = range(4) if world == "all" else [worlds.index(world)]
    n = 256*len(indices)
    metrics, hits, paths = {}, {}, {}
    for j, name in enumerate(methods):
        slots = [w*8+j for w in indices]
        runs = [row[s] for row in rows for s in slots]
        hits[name] = [sum(row[s]["rows"][-1][0] for s in slots) for row in rows]
        paths[name] = [sum(col) for col in zip(*(daily[s] for s in slots), strict=True)]
        assert len(paths[name]) == 10000
        progress = []
        for k, t in enumerate(steps):
            entries = [r["rows"][k] for r in runs]
            correct, focus, probes, adopted = map(sum, zip(*entries, strict=True))
            assert sum(paths[name][:t]) == correct
            if k == 0:
                ref = first["conditions"][world]["metrics"]["risk" if name == "stop96" else name]
                assert (correct, probes) == (ref["hits"], ref["probes"])
            if name != "optional":
                budget = {"none": 0, "sparse": (t+3)//4, "stop96": 96}.get(name, t)
                assert probes == budget*n
            else:
                assert n*((t+3)//4) <= probes <= n*t
            progress.append([correct, focus, probes, adopted])
        metrics[name] = dict(progress=progress, last1000Visits=sum(r["lateVisits"] for r in runs))
    for name in methods[1:]:
        metrics[name]["vsNone"] = paired(hits[name], hits["none"], n*80000)
        metrics[name].update(crossings(paths[name], paths["none"]))
    contrasts = {a+"-"+b: paired(hits[a], hits[b], n*80000)
                 for a, b in [("risk", "cycle"), ("stop96", "risk"), ("risk", "rise")]}
    # Preserve exact per-round counts near the crossover and fixed samples
    # further out. The first/lasting checks above use every round.
    anchors = set(steps + list(range(96, 201)) + list(range(210, 1001, 10))
                  + list(range(1100, 10001, 100)))
    totals = [0, 0, 0]
    curve = []
    for t, correct in enumerate(zip(paths["none"], paths["risk"], paths["stop96"], strict=True), 1):
        totals = [a+b for a, b in zip(totals, correct, strict=True)]
        if t in anchors:
            curve.append([t, *totals])
    return dict(networkFutures=n, metrics=metrics, contrasts=contrasts, curve=curve)


result = dict(trace=data["trace"], steps=steps, curveColumns=["round", "none", "risk", "stop96"], columns=["hits", "markedHits", "probes", "everAdopted"],
              conditions={world: summarize(world) for world in ["all", *worlds]})
(root/"score.json").write_text(json.dumps(result, separators=(",", ":"))+"\n")
for world, group in result["conditions"].items():
    print(world, "risk minus none (pp)", group["metrics"]["risk"]["vsNone"])
