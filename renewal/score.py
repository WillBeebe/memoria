"""Preserve agent, event and world pairing when resampling networks."""
import json
from pathlib import Path
from random import Random
from statistics import median

if not __debug__:
    raise RuntimeError("Assertions required")
base = Path("build/renewal")
data = json.loads((base/"audit.json").read_bytes())
assert data["trace"] == (base/"trace.txt").read_text().strip()
worlds, methods, networks = [data[k] for k in ("worlds", "methods", "networks")]
assert len(networks) == 256
rng = Random("memoria-renew-bootstrap-v1")
sample = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]


def contrast(a, b, denom):
    diff = [x-y for x, y in zip(a, b, strict=True)]
    assert len(diff) == 256
    draws = sorted(sum(map(diff.__getitem__, indices)) for indices in sample)
    return [round(100*v/denom, 6) for v in (sum(diff), draws[249], draws[9749])]


def events(rows):
    lags = [r[2] for r in rows if r[2] >= 0]
    bins = [sum(r[5+i] for r in rows) for i in range(10)]
    return dict(topics=len(rows), before=sum(r[1] for r in rows), early=len(lags),
                lagIfDetected=median(lags) if lags else None, hits128=sum(r[3] for r in rows),
                adopted=sum(r[4] for r in rows), probesBy32=bins)


def summarize(selected):
    count = len(selected)
    runs = 256*count
    metrics, hits = {}, {}
    for m in methods:
        slots = [worlds.index(w)*len(methods)+methods.index(m) for w in selected]
        histories = [net[s] for net in networks for s in slots]
        hits[m] = [sum(net[s]["hits"] for s in slots) for net in networks]
        ws = [w for r in histories for w in r["windows"]]
        assert len(ws) == runs*15
        topics = [topic for w in ws for topic in w[1:]]
        assert len(topics) == runs*30
        by_run = [sum(any(y[2] >= 0 for y in w[1:]) for w in r["windows"]) for r in histories]
        metrics[m] = dict(hits=sum(hits[m]), probes=sum(r["probes"] for r in histories),
                          bursts=sum(r["bursts"] for r in histories),
                          unaffectedEarly=sum(w[0] for w in ws),
                          detectedEvents=sum(by_run), multiple=sum(v >= 2 for v in by_run),
                          aligned=events(topics))
        if selected == ["silent"]:
            metrics[m]["improved"] = events([t for t in topics if t[0]])
            metrics[m]["reverted"] = events([t for t in topics if not t[0]])
    assert metrics["alarm"]["probes"] == metrics["shifted"]["probes"]
    assert metrics["periodic"]["probes"] == 251*runs
    assert metrics["stop96"]["probes"] == 96*runs
    assert metrics["none"]["probes"] == 0 and metrics["risk"]["probes"] == 10000*runs
    comparisons = {}
    for a, b in [("alarm", "stop96"), ("alarm", "shifted"), ("alarm", "risk"),
                 ("alarm", "none"), ("hybrid", "alarm"), ("periodic", "stop96")]:
        comparisons[a+"-"+b] = contrast(hits[a], hits[b], runs*80000)
    def detection_rates(net):
        rows = [net[worlds.index(w)*len(methods)+methods.index("alarm")] for w in selected]
        marked = [q for row in rows for e in row["windows"] for q in e[1:]]
        return (sum(q[2] >= 0 for q in marked), sum(q[1] for q in marked))
    early, before = zip(*(detection_rates(net) for net in networks))
    comparisons["alarmAfterMinusBefore"] = contrast(early, before, runs*30)
    return dict(runs=runs, metrics=metrics, pairedPoints=comparisons)


out = dict(trace=data["trace"], changing=summarize(worlds[1:]))
for world in worlds:
    out[world] = summarize([world])
    print(world, "alarm vs stop in points", out[world]["pairedPoints"]["alarm-stop96"])
print("primary", out["changing"]["pairedPoints"]["alarm-stop96"])
(base/"score.json").write_text(json.dumps(out, indent=2)+"\n")
