"""Aggregate paired results at the network level, including failed returns."""
import hashlib
import json
import math
import statistics as st
import sys
from pathlib import Path

folder = Path('build/recall')
follow = '--veto' in sys.argv
start, size = (170000,128) if follow else (160000,256)
data = json.loads((folder / ('veto-audit.json' if follow else 'audit.json')).read_text())
rows = data['rows']
assert [r['seed'] for r in rows] == list(range(start,start+size))
assert data['endings'] == ['return','stay','partial','echo']


def interval(xs):
    mean = st.mean(xs)
    half = 1.96 * st.stdev(xs) / math.sqrt(len(xs))
    return [round(x, 6) for x in [mean, mean - half, mean + half]]


def lag(ds):
    if not ds:
        return None
    assert all(d is None or 64 <= d <= 1000 for d in ds)
    onset = [1000 if d is None else d-63 for d in ds]
    confirm = [1000 if d is None else d for d in ds]
    return dict(n=len(ds), missed=ds.count(None), onset=st.median(onset),
                meanOnset=round(st.mean(onset), 3), confirmed=st.median(confirm))


def summarize(ending, method):
    group = [row[ending][method] for row in rows]
    result = {k:sum(r[k] for r in group) for k in group[0] if k not in ('delay','withdraw')}
    expected = dict(stay=0, partial=5, echo=8, **{'return':8})[ending]
    assert result['possible'] == expected*size and result['stale'] == (8-expected)*size
    if ending == 'echo':
        result['withdraw'] = lag([d for r in group for d in r['withdraw']])
        assert result['direct'] == sum(row['return'][method]['direct'] for row in rows)
        assert result['direct'] == sum(len(r['withdraw']) for r in group)
    elif expected:
        result['delay'] = lag([d for r in group for d in r['delay']])
        assert all(len(row[ending][method]['delay']) == len(row[ending]['original']['delay']) for row in rows)
        result['strictCI'] = interval([100*r['strict']/expected for r in group])
        assert result['strict'] <= min(result['direct'], result['apart'])
    comparisons = ['original']
    if method.startswith('memory'):
        comparisons.append(method.replace('memory','any'))
    if method == 'veto':
        comparisons.extend(['add','fresh'])
    for ref in comparisons:
        pairs = [(row[ending][method],row[ending][ref]) for row in rows]
        delta = result['vs'+ref] = {}
        for key,n in [('hits',80000), ('afterHits',8000), ('unrelatedOn',None)]:
            delta[key] = interval([100*(a[key]-b[key])/(n or a['unrelated']) for a,b in pairs])
        if expected and ending != 'echo':
            delta['strict'] = interval([100*(a['strict']-b['strict'])/expected for a,b in pairs])
        if expected < 8:
            if follow:
                delta['staleEver'] = interval([100*(a['staleEver']-b['staleEver'])/(8-expected) for a,b in pairs])
            delta['staleRounds'] = interval([100*(a['staleRounds']-b['staleRounds'])/(1000*a['stale'])
                                             for a,b in pairs])
    return result


report = dict(first=rows[0]['trace'], networks=len(rows), methods=data['methods'],
              trace=hashlib.sha256(''.join(r['trace'] for r in rows).encode()).hexdigest())
for ending in data['endings']:
    report[ending] = {m:summarize(ending,m) for m in data['methods']}

for m, r in report['return'].items():
    controls = [report[e][m] for e in ('stay','partial')]
    r['passed'] = (2*r['strict'] >= r['possible'] and
                   all(20*x['stale20'] <= x['stale'] and
                       20*x['staleRounds'] <= 1000*x['stale'] for x in controls))
    if follow:
        r['passed'] = r['passed'] and all(20*x['staleEver'] <= x['stale'] for x in controls)
    print(m, r['direct'], r['strict'], r['delay'], r['passed'])
(folder / ('veto.json' if follow else 'score.json')).write_text(json.dumps(report,indent=2)+'\n')
