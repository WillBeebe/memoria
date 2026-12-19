"""Paired inference with a network, including its failed returns, as a sampling unit."""
import hashlib
import json
import random
import statistics as st
from pathlib import Path

folder = Path('build/efficiency')
data = json.loads((folder / 'audit.json').read_text())
rows = data['rows']
n = len(rows)
assert [r['seed'] for r in rows] == list(range(190000, 190128))
assert data['names'] == ['return', 'stay', 'partial', 'echo', 'quiet']
rng = random.Random(2027)
samples = [[rng.randrange(n) for _ in rows] for _ in range(4000)]


def summary(id, ending):
    group = [r[id][ending] for r in rows]
    m = {k:sum(x[k] for x in group) for k in group[0] if k not in ('delay','withdraw','max')}
    expected = dict(zip(data['names'], [8,0,5,8,1]))[ending]
    assert m['possible'] == expected*n and m['stale'] == (8-expected)*n
    assert m['strict'] <= min(m['direct'],m['apart'])
    assert all(x['stale20'] <= x['staleEver'] <= x['stale'] for x in group)
    p = data['policies'][id]
    cap = p.get('burst', {}).get('peak',p['peers'])
    m['max'] = max(x['max'] for x in group)
    assert m['max'] <= cap
    assert m['tasks'] == n*10000*p['peers'] + m['boosted']*(cap-p['peers'])
    m['mean'] = round(m['tasks']/(10000*n),6)
    m['early'] = round(m['earlyTasks']/(19*n),6)
    m['other'] = round((m['tasks']-m['earlyTasks'])/(9981*n),6)
    m['accuracy'] = round(m['hits']/(800*n),6)
    if expected:
        key = 'withdraw' if ending == 'echo' else 'delay'
        ds = [d for x in group for d in x[key]]
        if key == 'withdraw':
            assert m['direct'] == len(ds) == sum(x[id]['return']['direct'] for x in rows)
        else:
            assert all(len(r[id][ending]['delay']) == len(r['fixed128'][ending]['delay']) for r in rows)
        onset = [1000 if d is None else d-63 for d in ds]
        m[key] = dict(n=len(ds), missed=ds.count(None),
                      median=st.median(onset) if ds else None,
                      confirmed=st.median([1000 if d is None else d for d in ds]) if ds else None)
    return m


def draws(id):
    times = [[1000 if d is None else d-63 for d in r[id]['return']['delay']] for r in rows]
    strict = [r[id]['return']['strict'] for r in rows]
    return [(st.median([d for i in indices for d in times[i]]),
             100*sum(strict[i] for i in indices)/(n*8)) for indices in samples]


def bounds(values):
    ordered = sorted(values)
    return [round(ordered[99],6),round(ordered[3899],6)]


base = draws('fixed128')
out = dict(networks=n, first=rows[0]['trace'], policies=data['policies'],
           trace=hashlib.sha256(''.join(x['trace'] for x in rows).encode()).hexdigest())
for ending in data['names']:
    out[ending] = {id:summary(id,ending) for id in data['policies']}
ref = out['return']['fixed128']
for id,r in out['return'].items():
    paired = draws(id) if id!='fixed128' else base
    r['cost3'] = round(sum(out[e][id]['tasks'] for e in data['names'][:3])/(n*30000),6)
    r['medianGap'] = [r['delay']['median']-ref['delay']['median'],
                      *bounds(a[0]-b[0] for a,b in zip(paired,base))]
    r['strictGap'] = [round(100*(r['strict']-ref['strict'])/(8*n),6),
                      *bounds(a[1]-b[1] for a,b in zip(paired,base))]
    stay, partial = out['stay'][id], out['partial'][id]
    r['safe'] = all(x['staleEver']*20<=x['stale'] for x in (stay,partial))
    r['target'] = r['safe'] and 2*r['strict']>=r['possible'] and r['delay']['median']<=20
    r['near'] = r['medianGap'][2]<=2
    print(id,r['cost3'],r['delay']['median'],r['medianGap'],r['strict'],stay['staleEver'],
          partial['staleEver'],r['target'],r['near'])
(folder/'score.json').write_text(json.dumps(out,indent=2)+'\n')
