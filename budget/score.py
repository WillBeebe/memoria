"""Paired inference with networks as the unit of replication."""
from hashlib import sha256
import json
from math import fsum
from random import Random
from statistics import median

from audit import arms, audit_test, audit_training, root, worlds


def calibration(predictions, observed):
    def group(keys):
        count = sum(sum(observed[i]) for i in keys)
        misses = sum(observed[i][1] for i in keys)
        losses = {}
        means = {}
        for j, name in enumerate(("constant", "flat", "trend")):
            loss = fsum(n*(predictions[i][j]-y)**2 for i in keys for y, n in enumerate(observed[i]))
            losses[name] = round(loss/count, 9)
            means[name] = round(fsum(sum(observed[i])*predictions[i][j] for i in keys)/count, 8)
        return dict(count=count, misses=misses, brier=losses, mean=means)
    return {key: group(range(i, 72, 3)) for i, key in enumerate(("decline", "even", "improve"))} | {
        "all": group(range(72))}


def summarize(rows, k):
    hits, focus, declining, times = zip(*rows)
    times = sum(times, [])
    return dict(hits=sum(hits), total=len(hits)*768, targetProbes=sum(focus),
                earlyProbes=len(rows)*16*k, decliningProbes=sum(declining), probes=len(rows)*96*k,
                adopted=len(times), targets=len(rows)*2, medianIfAdopted=median(times) if times else None)


def compare(sample, records, selected, pairs=None):
    def hits(name):
        return [sum(records[w][name][i][0] for w in selected) for i in range(256)]

    def delta(one, two):
        diff = [a-b for a, b in zip(hits(one), hits(two))]
        totals = sorted(sum(map(diff.__getitem__, indices)) for indices in sample)
        def points(n):
            return round(100*n/(256*len(selected)*768), 6)
        return [points(n) for n in (sum(diff), totals[249], totals[9749])]
    if pairs:
        return {a+'-'+b: delta(a, b) for a, b in pairs}
    result = {}
    for k in ("1-", "2-"):
        for method in ("value", "risk", "valueFlat", "decline", "random", "qwen"):
            result[k+method+"-cycle"] = delta(k+method, k+"cycle")
        result[k+"value-flat"] = delta(k+"value", k+"valueFlat")
        result[k+"value-none"] = delta(k+"value", "0-none")
    return result


def main():
    records, predictions, observed = audit_test(audit_training())
    rng = Random("memoria-budget-bootstrap-v1")
    sample = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]
    results = {}
    for condition in ("all", *worlds):
        selected = worlds if condition == "all" else (condition,)
        metrics = {}
        for k, method in arms:
            key = f"{k}-{method}"
            metrics[key] = summarize([row for w in selected for row in records[w][key]], k)
        deltas = compare(sample, records, selected)
        results[condition] = dict(metrics=metrics, pairedPoints=deltas)
        print(condition, "value minus cycle (pp)", deltas["1-value-cycle"], flush=True)
    data = dict(conditions=results, calibration=calibration(predictions, observed),
                digests={f: sha256((root/f).read_bytes()).hexdigest()
                         for f in ("train.bin", "model.json", "eval.bin")})
    (root/"score.json").write_text(json.dumps(data, indent=2)+"\n")


if __name__ == "__main__":
    main()
