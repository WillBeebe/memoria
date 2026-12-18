"""Rescore sealed reader choices and verify both route and intermediate labels."""
from collections import Counter
from hashlib import sha256
from itertools import product
import json
from pathlib import Path
import re

if not __debug__:
    raise RuntimeError('Assertions are required')


def load(name):
    return json.loads(Path(name+'.json').read_text())


def lines(file):
    return list(map(json.loads,Path(file).read_bytes().splitlines()))


def sha(file):
    return sha256(Path(file).read_bytes()).hexdigest()


def tidy(s):
    return s.strip().lower().removesuffix('.')


def solve(turns,start):
    states=[]
    for x in turns:
        start=(start+x)%3
        states.append(start)
    return states


cards=load('../retrieve/library')['cards']
labels={w:c for card in cards for ref in card['refs'] for w,c in zip(ref['names'],ref['clues'])}
alternate=load('../../retrieve/paraphrase')
vocab={v:k for panel in (labels,alternate) for k,v in panel.items()}
assert len(vocab)==96
targets=load('../beam/targets')
assert len(targets)==128
keys=load('keys')
assert Counter(q['kind'] for q in keys)==dict(single=96,rank=96,direction=4,arrow=81)
assert len({q['id'] for q in keys})==277
assert sha('plain.in')=='f94265ce599940ab477d2ee6a64f07f4b4ee6743720eeb051c4188ecbc12a795'
assert sha('local.in')=='4e3acccff46712adc5c6686bec8d1c033493d4167b392e0d732b2c485d28ce45'
folder='../../flash/results/'
more=lines(folder+'extended.jsonl')
assert [x[0] for x in more]==[x[0] for x in lines(folder+'qwen.jsonl') if len(x[2])==20]
long={x[0]:x[3] for x in more}
assert len(long)==28
assert all(len(row[2])<=256 for row in more)
letters=['PQR','XYZ','ABC']
results={}
paired={}


def score(name,extended):
    tag=name+('-extended' if extended else '')
    data=load(tag)
    file=folder+name+'.jsonl'
    assert sha(file)==data['digest']
    raw=lines(file)
    metrics=Counter()
    direction={}
    ranked={}
    routes={}
    for job,row in zip(keys,raw,strict=True):
        k,kind=job['key'],job['kind']
        assert job['id']==row[0]==sha256(job['text'].encode()).hexdigest()
        answer=long.get(row[0],row[3]) if extended and name=='qwen' else row[3]
        if name=='deepseek':
            assert row[1]=='tencent/deepseek/deepseek-flash' and row[2]=='stop'
            assert row[4]['reasoning_tokens']==0
        if kind=='direction':
            label=tidy(answer)
            if extended and re.match(r'^[ab]\b',label):
                label=label[0]
            option=(['received','sent'] if k[1].startswith('received') else ['sent','received'])
            picked=option[ord(label)-97] if label in ('a','b') else None
            direction[tuple(k)]=picked
            metrics['directions']+=picked==('received' if 'upstream' in k[0] else 'sent')
            metrics['validDirections']+=picked is not None
        elif kind=='arrow':
            pattern=r'\b'+str(k[-1]+1)+r'\s*(?:->|→)\s*([PQR])\s*(?:->|→)\s*([XYZ])\s*(?:->|→)\s*([ABC])\b'
            m=(re.search if extended else re.fullmatch)(pattern,answer.strip())
            value=[w.index(v) for w,v in zip(letters,m.groups())] if m else None
            assert value==data['routes'][','.join(map(str,k))]
            routes[tuple(k)]=value
            metrics['validArrow']+=m is not None
            metrics['correctArrow']+=value==solve(k[:-1],k[-1])
        else:
            choices=[tidy(answer)] if kind=='single' else [s.strip() for s in tidy(answer).split(',')[:3]]
            ranked[kind,k]=choices
            metrics[kind+'Top1']+=vocab[k]==choices[0]
            metrics[kind+'Any']+=vocab[k] in choices
            allowed=job['text'].split('Options: ')[1].split('\n')[0].split(', ')
            metrics[kind+'Complete']+=len(set(choices))==(1 if kind=='single' else 3) and all(t in allowed for t in choices)
    assert len(routes)==81
    results[tag]={'isolated':dict(metrics),'digest':data['digest'],'sealed':sha(tag+'.json')}
    queries=load('../beam/queries')
    graph=load('../beam/index')['graph']
    noise=[sum(graph[k]['lane']!=z for k,z in zip(path,q['hints'],strict=True))
           for path,q in zip(targets,queries,strict=True)]
    assert sum(noise)==43
    oracle=sum(routes[tuple(cards[x]['turn'] for x in t)+(s,)]==solve([cards[x]['turn'] for x in t],s) for t in targets for s in range(3))
    results[tag]['oracle']=oracle
    for d,panel in enumerate(['original','reworded']):
        results[tag][panel]={}
        for mode,rows in data['panels'][panel].items():
            counts=Counter()
            exact=[]
            joint=[]
            for i,(row,t) in enumerate(zip(rows,targets,strict=True)):
                path=row['path']
                paths=row['alternatives']
                assert (path is None and not paths) or path==paths[0]
                assert len({tuple(p) for p in paths})==len(paths)
                # Every opened finalist must be reachable through the model's own
                # terms, link decisions and observed references. No oracle repair.
                for p in paths:
                    assert len(p)==3
                    clues=queries[i]['description'][d]
                    for j,idx in enumerate(p):
                        assert 0<=idx<4096
                        for a,clue in enumerate(clues):
                            options=load_axes[a]
                            term=options[(idx>>(8-4*a))&15]
                            assert term in ranked['single' if mode=='single' else 'rank',clue]
                        if j<2:
                            refs=cards[idx]['refs']
                            pick=direction[queries[i]['goal'],refs[0]['relation']]
                            assert pick is not None
                            ref,=[r for r in refs if r['relation'].startswith(pick)]
                            clues=[(alternate if d else labels)[w] for w in ref['names']]
                hit=path==t
                exact.append(hit)
                counts['exact']+=hit
                counts['clean']+=noise[i]==0
                counts['cleanHits']+=noise[i]==0 and hit
                counts['missOneBad']+=noise[i]==1 and not hit
                counts['missTwoBad']+=noise[i]==2 and not hit
                if mode=='twelve':
                    without=data['panels'][panel]['blank'][i]['path']==t
                    counts['recovered']+=hit and not without
                    counts['lost']+=not hit and without
                counts['covered']+=t in paths
                counts['completed']+=path is not None
                for s in range(3):
                    guess=routes[tuple(cards[x]['turn'] for x in path)+(s,)] if path else None
                    expected=solve([cards[x]['turn'] for x in t],s)
                    joint.append(hit and guess==expected)
                    counts['joint']+=joint[-1]
                    counts['endpoint']+=guess is not None and guess[-1]==expected[-1]
                    counts['valid']+=guess is not None
            counts['pairs']=sum(a and b for a,b in zip(exact[::2],exact[1::2]))
            results[tag][panel][mode]=dict(counts)
            if mode=='twelve':
                paired[tag,panel]=(exact,joint)
    print(tag,dict(metrics),'oracle',oracle)
    for panel in ['original','reworded']:
        print(panel,[(m,r['exact'],r['joint']) for m,r in results[tag][panel].items()])


load_axes=load('../beam/index')['axes']
for model in ('qwen','deepseek'):
    for extended in (False,True):
        score(model,extended)
for suffix,panel in product(['','-extended'],['original','reworded']):
    for j,label in enumerate(['paths','joint']):
        a,b=(paired[s+suffix,panel][j] for s in ['qwen','deepseek'])
        results[panel+suffix+'-'+label]=dict(both=sum(x and y for x,y in zip(a,b)),
            qwenOnly=sum(x and not y for x,y in zip(a,b)),flashOnly=sum(y and not x for x,y in zip(a,b)),
            neither=sum(not x and not y for x,y in zip(a,b)))
results['extendedDigest']=sha(folder+'extended.jsonl')
Path('score.json').write_text(json.dumps(results,sort_keys=True,indent=2)+'\n')
