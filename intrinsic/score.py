"""Network-paired discovery and accuracy in independently checked traces."""
from pathlib import Path
from random import Random
from statistics import median
import json
import sys

longer = "--longer" in sys.argv
root = Path("build/intrinsic-long" if longer else "build/intrinsic")
data = json.loads((root/"audit.json").read_bytes())
methods, worlds, nets = (data[k] for k in ("methods", "worlds", "networks"))
if not __debug__:
    raise RuntimeError("Assertions required")
assert len(nets) == 256 and all(len(net) == 20 for net in nets)
assert data["trace"] == (root/"trace.txt").read_text().strip()
policy = "lifelong" if longer else "learned"
assert methods[-1] == policy
rng = Random("memoria-long-interest-pairs-v1" if longer else "memoria-interest-pairs-v1")
sample = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]


def interval(delta, counts):
    denominators = [sum(map(counts.__getitem__, s)) for s in sample]
    draws = sorted(100*sum(map(delta.__getitem__, s))/n for n, s in zip(denominators, sample, strict=True))
    return [round(v, 6) for v in (100*sum(delta)/sum(counts), draws[249], draws[9749])]


def accuracy(group):
    measures, hits, paired = {}, {}, {}
    for j, method in enumerate(methods):
        ids = [5*worlds.index(w)+j for w in group]
        rows = [net[i] for net in nets for i in ids]
        measures[method] = {k: sum(r[k] for r in rows) for k in ("hits", "probes", "tries", "visits")}
        hits[method] = [sum(net[i]["hits"] for i in ids) for net in nets]
    for b in methods[:-1]:
        paired[b] = interval([x-y for x, y in zip(hits[policy], hits[b], strict=True)], [80000*len(group)]*256)
    return dict(rounds=10000*len(group)*256, metrics=measures, learnedMinus=paired)


def discovery(discarded):
    measures, paired, by_network = {}, {}, {}
    ref = [[r[0] for r in net[15]["promotions"]] for net in nets]
    sizes = [sum(arr) if discarded else len(arr) for arr in ref]
    for j, method in enumerate(methods):
        per_net = [net[15+j]["promotions"] for net in nets]
        assert ref == [[r[0] for r in rows] for rows in per_net]
        grouped = [[r for r in rows if not discarded or r[0]] for rows in per_net]
        flat = [r for rows in grouped for r in rows]
        assert len(flat) == sum(sizes)
        lags = [r[1] for r in flat if r[1] >= 0]
        by_network[method] = [sum(r[2] for r in rows) for rows in grouped]
        measures[method] = dict(contact=len(lags), medianIfContact=median(lags) if lags else None,
                                adopted=sum(by_network[method]), late=sum(r[3] for r in flat))
    for b in methods[:-1]:
        paired[b] = interval([x-y for x, y in zip(by_network[policy], by_network[b], strict=True)], sizes)
    return dict(cases=sum(sizes), metrics=measures, adoptionLearnedMinus=paired)


report = dict(trace=data["trace"], discarded=discovery(True), allPromotions=discovery(False),
              changing=accuracy(worlds[1:]))
for w in worlds:
    report[w] = accuracy([w])
a = report["discarded"]["adoptionLearnedMinus"]["alarm"]
b = report["changing"]["learnedMinus"]["alarm"]
report["bothGoals"] = all(diff[0] > 0 and diff[1] >= 0 for diff in (a, b))
(root/"score.json").write_text(json.dumps(report, indent=2)+"\n")
print("Paired whole-network bootstrap (256 networks, 10000 resamples). Learned minus alarm in points.")
print("Discarded-source adoption", a, "changing accuracy", b, "both goals", report["bothGoals"])
