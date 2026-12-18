"""Rebuild vote banks and score the handoff independently of the JS/Fari implementation."""
from collections import Counter
from pathlib import Path
import hashlib
import json
import math
import sys

if not __debug__:
    raise RuntimeError("assertions required")
validation='--validation' in sys.argv
panel='validation' if validation else ''
build=Path('build/handoff')/panel
results=Path('handoff/results')/panel
load=lambda name: json.loads((build/name).read_text())
digest=lambda p: hashlib.sha256(p.read_bytes()).hexdigest()
top=lambda a: max(range(3),key=a.__getitem__)
cases=load('cases.json')
q=cases['queries']
rows=cases['rows']
manifest=load('manifest.json')
score=load('score.json')


def read(name):
    return [json.loads(s) for s in (results/(name+'.jsonl')).read_text().splitlines()]


def panel_checks():
    assert len(rows)==4608 and len(q)==1152
    assert {r['history'] for r in rows}.isdisjoint(r['history'] for r in q)
    for sample,n in [(rows,16),(q,4)]:
        assert Counter(x['cell'] for x in sample)=={c:n for c in range(288)}
        assert len({(x['cell'],x['history']) for x in sample})==len(sample)
        for x in sample:
            a,b=x['history'][-2:]
            assert 3*'ABC'.index(a)+'ABC'.index(b)==x['cell']%9
    for i,r in enumerate(q):
        paired=q[i+36 if (i//36)%2==0 else i-36]
        assert paired['history']==r['history'] and paired['cell']//9==r['cell']//9^1
    for name in ['teacher','bare']:
        meta=manifest if name=='teacher' else score['bare']
        assert digest(build/(name+'.in'))==meta['input']
        assert digest(results/(name+'.jsonl'))==meta.get('sha256',meta.get('output'))
    votes=read('teacher')
    assert len(votes)==4608
    for i,r in enumerate(rows):
        assert r['key']==votes[i][0] and sum(r['counts'])==12
    for n,v in manifest['versions'].items():
        assert digest(build/v['file'])==v['sha256']
        bank=load(v['file'])
        assert bank['kind']=='memoria-qwen3-votes-v1' and bank['source']==manifest['source']
        expected=[[0]*3 for _ in range(288)]
        for i,(_,_,z) in enumerate(votes):
            if i%16<int(n):
                expected[rows[i]['cell']][top(z)]+=1
        assert expected==bank['counts']
    print('Verified disjoint histories, paired rooms, 4,608 forecasts and all five snapshots.')


def measure():
    raw={key:z for key,_,z in read('bare')}
    answers=load('answers.json')
    assert len(answers)==len(q)==1152
    def check(name,logs):
        actual=score['methods'][name]
        assert len(logs)==len(q)
        a=b=loss=ties=0
        for z,(y,shift) in zip(logs,answers):
            k=top(z)
            a+=k==y
            b+=k==shift
            ties+=z.count(z[k])>1
            loss+=math.log(sum(math.exp(x-z[k]) for x in z))+z[k]-z[y]
        assert actual==dict(correct=a,shift=b,ties=ties,loss=round(loss/len(q),6)),(name,actual,a,b,loss)
    check('bare',[raw[r['key']] for r in q])
    if not validation:
        texts={key:z for key,_,z in read('text')}
        check('text',[texts[k] for k in load('keys.json')])
    for n,version in manifest['versions'].items():
        v=load(version['file'])['counts']
        logs={key:[] for key in ('numeric','swap','teacher','observed','soft','mismatch')}
        for r in q:
            i=r['cell']
            other=(i//9^1)*9+i%9
            z=raw[r['key']]
            for key,j,t in [('numeric',i,1),('swap',other,1),('soft',i,8),('mismatch',other,8)]:
                logs[key].append([a/t+math.log(b+1) for a,b in zip(z,v[j])])
            logs['teacher'].append([math.log(b+1) for b in v[i]])
            observed=rows[i*16:i*16+int(n)]
            logs['observed'].append([math.log(1+sum(x['counts'][k] for x in observed)) for k in range(3)])
        for key,log in logs.items():
            check(key+n,log)
    print('Independent log-space scoring matches all numeric, wrong-room and direct baselines.')


def isolation():
    for name,unit in [('teacher','unit'),('bare','solo')]:
        batches=read(name)
        if validation:
            lanes=read(name+'-lanes')
            assert len(lanes)==64
            for i in range(8):
                a,b=lanes[i*8+i],batches[i]
                assert a[:2]==b[:2]
                assert all(abs(x-y)<1e-4 for x,y in zip(a[2],b[2]))
        else:
            single=read(unit)
            assert len(single)==16
            for a,b in zip(single,batches):
                assert a[:2]==b[:2] and top(a[2])==top(b[2])
    print('Sequence checks passed.')

if __name__=='__main__':
    checks={f.__name__: f for f in (panel_checks,measure,isolation)}
    names=[x for x in sys.argv[1:] if x not in ('--all','--validation')]
    for name in (names or checks):
        checks[name]()
