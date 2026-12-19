"""Score held-out trajectories with the network as the unit of replication."""
import hashlib
import json
import math
import statistics as stats
from pathlib import Path

folder = Path("build/links")
run = json.loads((folder / "audit.json").read_text())
rows = run["networks"]
methods = run["methods"]
assert [r["seed"] for r in rows] == list(range(140000, 140256))
assert run["rounds"] == 10000 and run["config"] == dict(horizon=384, high=5, low=3)
assert methods == ["live", "isolated", "pool", "frozen"]
assert run["panels"] == ["reunion", "independent", "common", "rapid"]


def interval(xs):
    m = stats.mean(xs)
    d = 1.96 * stats.stdev(xs) / math.sqrt(len(xs))
    return [round(x, 6) for x in (m, m - d, m + d)]


def utility(data, key):
    sizes = [80000 if key == "hits" else 8 * (r["bounds"][1] - r["bounds"][0]) for r in data]
    hits = {m: sum(r[key][m] for r in data) for m in methods}
    paired = {m: interval([100 * (r[key]["live"] - r[key][m]) / n
                           for r, n in zip(data, sizes)]) for m in methods[1:]}
    return dict(decisions=sum(sizes), hits=hits, paired=paired)


def ratio(x, n):
    return round(100 * x / n, 6) if n else None


def graph(data, key):
    tp, fp, pos, n = (sum(r[key][k] for r in data) for k in ("tp", "fp", "positive", "total"))
    assert 0 <= tp <= pos <= n and 0 <= fp <= n - pos
    return dict(tp=tp, fp=fp, positive=pos, total=n, precision=ratio(tp, tp + fp),
                recall=ratio(tp, pos), falseRate=ratio(fp, n - pos))


def latency(events):
    ds = [d for e in events for d in e["delays"]]
    assert all(d is None or 64 <= d <= 1000 for d in ds)
    capped = [d if d is not None else 1000 for d in ds]
    return dict(possible=sum(e["possible"] for e in events), eligible=len(ds),
                missed=ds.count(None), median=stats.median(capped), mean=round(stats.mean(capped), 3))


def changes(data):
    trip = list(map(sum, zip(*(r["trip"] for r in data))))
    assert trip[0] == 2048 and trip == sorted(trip, reverse=True)
    late = [list(map(sum, zip(*(r["late"][i] for r in data)))) for i in range(3)]
    switches = [r["switches"] for r in data]
    lags = {k: [latency([events[i][k] for events in switches for i in indices])
                for indices in [[0], [1], [0, 1]]] for k in ("join", "cut")}
    assert [x["possible"] for x in lags["join"]] == [1536, 2048, 3584]
    assert [x["possible"] for x in lags["cut"]] == [2048, 1536, 3584]
    return dict(trip=trip, tripInterval=interval([100*r["trip"][-1]/8 for r in data]),
                late=late, latency=lags, middle=utility(data, "middle"))


result = dict(config=run["config"], networks=len(rows), first=rows[0]["trace"],
              trace=hashlib.sha256("".join(r["trace"] for r in rows).encode()).hexdigest())
for panel in run["panels"]:
    data = [r[panel] for r in rows]
    out = result[panel] = dict(**utility(data, "hits"), graph=graph(data, "graph"))
    assert out["graph"]["total"] == 256 * 10000 * 28
    if panel != "rapid":
        out["tail"] = graph(data, "tail")
    if panel == "reunion":
        out.update(changes(data))
        assert sum(map(sum, out["late"])) == out["tail"]["tp"] + out["tail"]["fp"]
    print(panel, out["hits"], out["paired"])
(folder / "score.json").write_text(json.dumps(result, indent=2) + "\n")
