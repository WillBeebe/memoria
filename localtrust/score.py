"""Whole-network resampling keeps all four domains and both changes paired."""
import hashlib
import json
from pathlib import Path
from random import Random
from statistics import mean

root = Path('build/localtrust')
raw = json.loads((root/'audit.json').read_bytes())
methods, nets = raw['methods'], raw['networks']
if not __debug__:
    raise RuntimeError('Assertions required')
assert [r['seed'] for r in nets] == list(range(120000, 120256))
assert raw['trace'] == hashlib.sha256(''.join(n['trace'] for n in nets).encode()).hexdigest()
rng = Random('memoria-domain-switches-v1')
samples = [bytes(rng.choices(range(256), k=256)) for _ in range(10000)]


def interval(deltas):
    """Equal numbers of decisions or switches on every network. Return points."""
    assert len(deltas) == 256
    values = sorted(sum(map(deltas.__getitem__, s)) for s in samples)
    return [round(v*100/256, 6) for v in (sum(deltas), values[249], values[9749])]


def compare(a, b, units):
    return interval([(x-y)/units for x, y in zip(a, b, strict=True)])


def rates(rows):
    counts, changes, wins, hits = {}, {}, {}, {}
    for m in methods:
        group = [n['metrics'][m] for n in rows]
        counts[m] = {k: sum(x[k] for x in group) for k in ('hits', 'probes', 'cases', 'contacts', 'adopted')}
        hits[m] = [x['hits'] for x in group]
    for m in methods[1:-1]:
        changes[m] = compare(hits['local'], hits[m], 80000)
        wins[m] = [sum((x > y)-(x < y) == sign for x, y in zip(hits['local'], hits[m], strict=True))
                   for sign in (1, 0, -1)]
    return dict(rounds=2560000, counts=counts, accuracyDelta=changes, winsTiesLosses=wins)


def separation(rows):
    summary, gaps, joint = {}, {}, {}
    for m in methods[1:]:
        pairs = [n['metrics'][m]['switches'] for n in rows]
        events = [e for p in pairs for e in p]
        assert len(events) == 512
        joint[m] = [sum(e['joint'] for e in p) for p in pairs]
        gaps[m] = [mean(e['up']-e['down'] for e in p) for p in pairs]
        prior = [e for e in events if e['beforeUp'] < .5 < e['beforeDown']]
        stats = {k: sum(e[k] for e in events) for k in ('joint', 'strong', 'all')}
        stats.update(prior=len(prior), reversed=sum(e['joint'] for e in prior),
                     jointByChange=[sum(p[j]['joint'] for p in pairs) for j in (0, 1)],
                     postGap=round(100*mean(gaps[m]), 6))
        summary[m] = stats
    assert all(g == 0 for g in gaps['adaptive']+gaps['pooled'])
    local = [n['metrics']['local']['switches'] for n in rows]
    measures = {}
    for k, f in [('up', lambda e: e['up']-e['beforeUp']),
                 ('down', lambda e: e['beforeDown']-e['down']),
                 ('anchorGap', lambda e: e['stable']-e['random'])]:
        measures[k] = interval([mean(f(e) for e in pair) for pair in local])
    measures['gap'] = interval(gaps['local'])
    measures['gapOverCrossed'] = compare(gaps['local'], gaps['crossed'], 1)
    measures['jointOverCrossed'] = compare(joint['local'], joint['crossed'], 2)
    return dict(switches=512, byMethod=summary, differences=measures)


def trajectories(rows):
    result = {}
    for path in ['RUR', 'URU', 'RRR', 'UUU']:
        idx = [n['regimes'].index(path) for n in rows]
        metrics, hits = {}, {}
        for method in methods[1:]:
            records = [r['metrics'][method] for r in rows]
            weights = [x['endWeights'][d] for x, d in zip(records, idx, strict=True)]
            hits[method] = [x['domainHits'][d] for x, d in zip(records, idx, strict=True)]
            probes = sum(x['domainProbes'][d] for x, d in zip(records, idx, strict=True))
            metrics[method] = dict(hits=sum(hits[method]), probes=probes,
                                   weights=[round(mean(col)*100, 6) for col in zip(*weights, strict=True)])
        result[path] = dict(metrics=metrics,
                            change=compare(hits['local'], hits['adaptive'], 20000),
                            vsPooled=compare(hits['local'], hits['pooled'], 20000))
    return result


report = dict(trace=raw['trace'], firstTrace=nets[0]['trace'], options=raw['options'])
for name in raw['panels']:
    group = [n[name] for n in nets]
    result = report[name] = rates(group)
    if name != 'shared':
        result['trust'] = separation(group)
        result['domains'] = trajectories(group)
        for m in methods[1:]:
            assert sum(v['metrics'][m]['hits'] for v in result['domains'].values()) == result['counts'][m]['hits']
main = report['simultaneous']
report['separationPassed'] = all(x[1] > 0 for x in main['trust']['differences'].values())
report['accuracyPassed'] = main['accuracyDelta']['adaptive'][1] >= 0
(root/'score.json').write_text(json.dumps(report, indent=2)+'\n')
print('Separation', report['separationPassed'], 'accuracy', report['accuracyPassed'])
print('Differences in points', main['trust']['differences'])
print('Accuracy vs controls', main['accuracyDelta'])
