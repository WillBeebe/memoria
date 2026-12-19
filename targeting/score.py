"""Network-paired estimates. The resampling unit includes all 16 events."""
import hashlib
import json
from pathlib import Path
from random import Random

root = Path("build/targeting")
panel = json.loads((root/"audit.json").read_bytes())
networks = panel["networks"]
transfer = json.loads((root/"transfer.json").read_bytes())
methods, worlds = panel["methods"], panel["worlds"]
if not __debug__:
    raise RuntimeError("Assertions required")
assert [n["seed"] for n in networks] == list(range(60000, 60256))
assert [n["seed"] for n in transfer] == list(range(70000, 70256))


def digest(rows):
    return hashlib.sha256("".join(r["trace"] for r in rows).encode()).hexdigest()


assert panel["trace"] == digest(networks)
rng = Random("memoria-targeting-paired-v1")
samples = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]
denominators = {}


def interval(delta, counts, scale=100):
    key = tuple(counts)
    if key not in denominators:
        denominators[key] = [sum(map(counts.__getitem__, s)) for s in samples]
    draws = sorted(scale*sum(map(delta.__getitem__, s))/n
                   for n, s in zip(denominators[key], samples, strict=True))
    return [round(x, 6) for x in (scale*sum(delta)/sum(counts), draws[249], draws[9749])]


def accuracy(rows, group, names=methods):
    metrics, hits = {}, {}
    for m in names:
        hits[m] = [sum(r[w][m]["hits"] for w in group) for r in rows]
        metrics[m] = dict(hits=sum(hits[m]), probes=sum(r[w][m]["probes"] for r in rows for w in group))
    diff = [a-b for a, b in zip(hits["targeted"], hits["lifelong"], strict=True)]
    return dict(rounds=10000*len(group)*256, metrics=metrics, change=interval(diff, [80000*len(group)]*256))


def discovery(rows, discarded=True, names=methods):
    stats, pairs = {}, []
    for net in rows:
        lists = [net[m]["cases"] for m in names]
        records = []
        for group in zip(*lists, strict=True):
            assert len({r[0] for r in group}) == 1
            assert all(0 <= first <= adoption <= 128 for _, first, adoption in group)
            if not discarded or group[0][0]:
                records.append({m: r[1:] for m, r in zip(names, group, strict=True)})
        pairs.append(records)
    counts = [len(g) for g in pairs]
    flat = [x for g in pairs for x in g]
    for m in names:
        a = [x[m] for x in flat]
        stats[m] = dict(contacts=sum(f < 128 for f, _ in a),
                        adopted=[sum(t < k for _, t in a) for k in (32, 64, 128)],
                        contactDelay=round(sum(f for f, _ in a)/len(a), 6),
                        adoptionDelay=round(sum(t for _, t in a)/len(a), 6))
    changes = {}
    for key, fn, scale in (("adoption", lambda r: int(r[1] < 128), 100),
                           ("contactDelay", lambda r: r[0], 1), ("adoptionDelay", lambda r: r[1], 1)):
        changes[key] = interval([sum(fn(x["targeted"])-fn(x["lifelong"]) for x in g)
                                 for g in pairs], counts, scale)
    rescued = sum(x["lifelong"][1] == 128 and x["targeted"][1] < 128 for x in flat)
    lost = sum(x["lifelong"][1] < 128 and x["targeted"][1] == 128 for x in flat)
    assert rescued-lost == stats["targeted"]["adopted"][-1]-stats["lifelong"]["adopted"][-1]
    return dict(cases=len(flat), metrics=stats, rescued=rescued, lost=lost, change=changes)


def ranking():
    r = [n["ranking"] for n in networks]
    stats = {k: round(sum(x[k] for x in r), 6) for k in r[0]}
    for a, b in [("picks", "uniform"), ("picks", "oldest"), ("unseenPicks", "unseenUniform")]:
        stats[a+"Vs"+b[0].upper()+b[1:]] = interval([n[a]-n[b] for n in r], [n["starts"] for n in r])
    return stats


silent = [n["silent"] for n in networks]
control = ["alarm", "lifelong", "targeted"]
report = dict(trace=panel["trace"], firstTrace=networks[0]["trace"], spec=panel["spec"],
              discarded=discovery(silent), allPromotions=discovery(silent, False),
              ranking=ranking(), changing=accuracy(networks, worlds[:3]))
for world in worlds:
    report[world] = accuracy(networks, [world])
report["transfer"] = dict(trace=digest(transfer), firstTrace=transfer[0]["trace"],
                          discarded=discovery(transfer, names=control),
                          accuracy=accuracy([dict(rotating=r) for r in transfer], ["rotating"], control))
d = report["discarded"]["change"]
report["passed"] = (d["adoption"][1] > 0 and d["contactDelay"][2] < 0
                    and report["changing"]["change"][1] >= 0 and report["ranking"]["picksVsUniform"][1] > 0)
(root/"score.json").write_text(json.dumps(report, indent=2)+"\n")
print("Paired bootstrap over 256 networks. Primary criteria passed", report["passed"])
print("Adoption (points), contact delay (ticks), pooled accuracy (points), ranking vs uniform (points)")
print(d["adoption"], d["contactDelay"], report["changing"]["change"], report["ranking"]["picksVsUniform"])
