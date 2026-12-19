"""Paired network bootstrap. Keep all misses, even when a detector never turned off."""
import hashlib
import json
import random
import statistics as st
from pathlib import Path

folder = Path('build/local')
data = json.loads((folder / 'audit.json').read_text())
rows, policies = data['rows'], data['policies']
n = len(rows)
assert [r['seed'] for r in rows] == list(range(210000, 210128))
targets = {'return': 8, 'stay': 0, 'partial': 5, 'echo': 8, 'quiet': 1, 'isolated': 1, 'apart': 0}
assert data['names'] == list(targets)
rng = random.Random(2027)
samples = [[rng.randrange(n) for _ in rows] for _ in range(4000)]
ticks = 10000*n
main = ['return', 'stay', 'partial']


def summary(id, ending):
    group = [r[id][ending] for r in rows]
    m = {k: sum(x[k] for x in group) for k in group[0] if k not in ('delay', 'withdraw', 'max')}
    expected = targets[ending]
    assert m['possible'] == expected*n and m['stale'] == (8-expected)*n
    assert m['strict'] <= min(m['direct'], m['apart'])
    assert all(x['stale20'] <= x['staleEver'] <= x['stale'] for x in group)
    p = policies[id]
    m['max'] = max(x['max'] for x in group)
    if 'low' in p:
        assert m['max'] <= p['peak']
        assert m['endpoints'] <= 2*m['alerts']
        m['late'] = round(m['lateTasks']/(1000*n), 6)
    else:
        cap = p.get('burst', {}).get('peak', p['peers'])
        assert m['max'] <= cap
        assert m['tasks'] == ticks*p['peers'] + m['boosted']*(cap-p['peers'])
    assert m['all'] <= m['any'] <= ticks and 2*m['any'] <= m['endpoints'] <= 8*m['any']
    assert 2*m['tasks'] <= m['signs'] <= 8*m['tasks']
    m.update(mean=round(m['tasks']/ticks, 6), equiv=round(m['signs']/(8*ticks), 6),
             early=round(m['earlyTasks']/(19*n), 6), earlyEquiv=round(m['earlySigns']/(19*n*8), 6),
             accuracy=round(100*m['hits']/(8*ticks), 6))
    if expected:
        key = 'withdraw' if ending == 'echo' else 'delay'
        ds = [d for x in group for d in x[key]]
        if key == 'withdraw':
            assert m['direct'] == len(ds) == sum(x[id]['return']['direct'] for x in rows)
        else:
            assert all(len(r[id][ending][key]) == len(r['fixed128'][ending][key]) for r in rows)
        onset = [1000 if d is None else d-63 for d in ds]
        m[key] = dict(n=len(ds), missed=ds.count(None),
                      median=st.median(onset) if ds else None,
                      confirmed=st.median([1000 if d is None else d for d in ds]) if ds else None)
    return m


def draws(id, ending):
    times = [[1000 if d is None else d-63 for d in r[id][ending]['delay']] for r in rows]
    return [st.median([d for i in indices for d in times[i]]) for indices in samples]


out = dict(networks=n, first=rows[0]['trace'], policies=policies,
           trace=hashlib.sha256(''.join(x['trace'] for x in rows).encode()).hexdigest())
for ending in targets:
    out[ending] = {id: summary(id, ending) for id in policies}
for ending in ('return', 'quiet', 'isolated'):
    paired = {id: draws(id, ending) for id in policies}
    for id, s in out[ending].items():
        s['gap'] = {}
        for ref in ('global', 'fixed128'):
            diff = sorted(a-b for a, b in zip(paired[id], paired[ref]))
            s['gap'][ref] = [s['delay']['median']-out[ending][ref]['delay']['median'], diff[99], diff[3899]]

print('policy   tasks  equivalents   median full/quiet/isolated   strict   stale stay/partial/quiet   safe   target')
for id, r in out['return'].items():
    q, solo = out['quiet'][id], out['isolated'][id]
    controls = [out[e][id] for e in ('stay', 'partial', 'quiet')]
    pooled = {k: sum(out[e][id][k] for e in main) for k in ('tasks', 'signs', 'any', 'all', 'endpoints')}
    if 'low' in policies[id]:
        pooled['late'] = round(sum(out[e][id]['lateTasks'] for e in main)/(3000*n), 6)
    pooled.update(cost=round(pooled['tasks']/(3*ticks), 6), equiv=round(pooled['signs']/(24*ticks), 6))
    r['pooled'] = pooled
    r['safe'] = all(x['staleEver']*20 <= x['stale'] for x in controls)
    r['target'] = (r['safe'] and pooled['tasks'] < 16*3*ticks and
                   all(2*x['strict'] >= x['possible'] and x['delay']['median'] <= 17 for x in (r, q)))
    print(id, pooled['cost'], pooled['equiv'], [x['delay']['median'] for x in (r, q, solo)],
          [x['strict'] for x in (r, q, solo)], [x['staleEver'] for x in controls], r['safe'], r['target'])
(folder/'score.json').write_text(json.dumps(out, indent=2)+'\n')
