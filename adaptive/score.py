"""Paired, whole-network summaries of hidden switches and constant schedules."""
import hashlib
import json
from pathlib import Path
from random import Random
from statistics import mean

if not __debug__:
    raise RuntimeError("Assertions required")
root = Path('build/adaptive')
panel = json.loads((root/'audit.json').read_bytes())
nets, methods = panel['networks'], panel['methods']
assert [n['seed'] for n in nets] == list(range(100000, 100256))
assert panel['trace'] == hashlib.sha256(''.join(n['trace'] for n in nets).encode()).hexdigest()
assert panel['paths'] == ['RUR', 'URU', 'R', 'U']
rng = Random('memoria-adaptive-interval-v1')
samples = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]
denoms = {}


def interval(delta, counts):
    key = tuple(counts)
    if key not in denoms:
        denoms[key] = [sum(map(counts.__getitem__, s)) for s in samples]
    draws = sorted(100*sum(map(delta.__getitem__, s))/n for n, s in zip(denoms[key], samples, strict=True))
    return [round(v, 6) for v in (100*sum(delta)/sum(counts), draws[249], draws[9749])]


def performance(paths, regime=None):
    ticks, totals, changes = [], {}, {}
    hits = {m: [] for m in methods}
    for m in methods:
        row = dict(hits=0, probes=0)
        if not regime:
            row.update(cases=0, contacts=0, adopted=0)
        for net in nets:
            correct = 0
            for p in paths:
                r = net[p]['metrics'][m]
                if regime:
                    for j, k in enumerate(p):
                        if k == regime:
                            correct += r['phases'][j]['hits']
                            row['probes'] += r['phases'][j]['probes']
                else:
                    correct += r['hits']
                    for k in ('cases', 'contacts', 'adopted', 'probes'):
                        row[k] += r[k]
            hits[m].append(correct)
            row['hits'] += correct
        totals[m] = row
    for net in nets:
        ticks.append(sum(net[p]['bounds'][j+1]-net[p]['bounds'][j]
                         for p in paths for j, k in enumerate(p) if not regime or k == regime))
    if not regime:
        assert len({r['cases'] for r in totals.values()}) == 1
    for m in methods[1:-1]:
        delta = [a-b for a, b in zip(hits['adaptive'], hits[m], strict=True)]
        changes[m] = interval(delta, [8*t for t in ticks])
    return dict(rounds=sum(ticks), totals=totals, change=changes)


def lag(events):
    return dict(n=len(events), within=sum(r['crossed'] for r in events),
                delay=round(mean(r['lag'] for r in events), 4) if events else None)


def movement(target):
    groups = [[r for p in ('RUR', 'URU') for r in n[p]['switches'] if r['to'] == target] for n in nets]
    assert all(len(pair) == 2 for pair in groups)
    all_events = [r for pair in groups for r in pair]
    sign = 1 if target == 'R' else -1
    move = [sum(sign*(r['post']-r['pre']) for r in pair) for pair in groups]
    placebo = [sum(r['placebo'] for r in pair) for pair in groups]
    adjusted = [d-p for d, p in zip(move, placebo, strict=True)]
    return dict(pre=round(100*mean(r['pre'] for r in all_events), 6),
                post=round(100*mean(r['post'] for r in all_events), 6),
                movement=interval(move, [2]*256), placebo=interval(placebo, [2]*256),
                adjusted=interval(adjusted, [2]*256), all=lag(all_events),
                initiallyOld=lag([r for r in all_events if r['initiallyOld']]))


report = dict(trace=panel['trace'], firstTrace=nets[0]['trace'], options=panel['options'],
              mixed=performance(['RUR', 'URU']))
for p in panel['paths']:
    report[p] = performance([p])
for target in ('R', 'U'):
    report['during'+target] = performance(['RUR', 'URU'], target)
    report['to'+target] = movement(target)
changes = report['mixed']['change']
report['primary'] = (all(changes[m][1] >= 0 for m in ('lifelong', 'targeted'))
                     and all(report['to'+t]['movement'][1] > 0 for t in ('R', 'U')))
report['beatsAllFixed'] = all(changes[m][1] > 0 for m in ('fixedR', 'fixedU', 'fixedHalf'))
(root/'score.json').write_text(json.dumps(report, indent=2)+'\n')
print('Primary criteria passed', report['primary'], 'beats all fixed', report['beatsAllFixed'])
print('Mixed accuracy differences in points', changes)
for t in ('R', 'U'):
    print('To', t, report['to'+t])
