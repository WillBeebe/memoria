"""Replay the search with an independent Python priority order and scorer."""
import json
import math
from collections import Counter
from functools import lru_cache
from heapq import nsmallest
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[1]/'retrieve'))
from audit import Log, load, trace, read_arrow, digest

SCALE=10**6
PENALTY=round(math.log(49)*SCALE)
PANEL={'greedy':1,'blank':12,'fixed':12,'three':3,'six':6,'twelve':12,
       'shuffled':12,'lateFixed':12,'lateReopen':12}


def randoms(seed):
    while True:
        seed=(16807*seed)%2147483647
        yield seed/2147483647


def validate():
    library=load('../retrieve/library')
    cards=library['cards']
    index=load('index')
    graph=index['graph']
    axes=index['axes']
    assert len(graph)==4096 and len(axes)==3 and all(len(set(a))==16 for a in axes)
    for d,j in enumerate([0,1,17]):
        for name,k in library['menus'][j]:
            assert axes[d][k]==name
    def address(names):
        return sum(axes[d].index(name)*16**(2-d) for d,name in enumerate(names))
    revised=json.loads(Path('../../retrieve/paraphrase.json').read_bytes())
    lane=randoms(1480261)
    incoming={}
    for i,card in enumerate(graph):
        assert set(card)=={'lane','refs'} and card['lane']==int(next(lane)*8)
        for a,b in zip(card['refs'],cards[i]['refs'],strict=True):
            words=b['names']
            assert a==dict(relation=b['relation'],description=[b['clues'],[revised[w] for w in words]])
            incoming[address(words)]=a['description']
    assert len(incoming)==4096
    old={v for suffix in ('targets','extra-targets','fresh-targets','last-targets')
         for p in load('../retrieve/'+suffix) for v in p}
    targets=load('targets')
    current={k for t in targets for k in t}
    assert len(current)==320 and not current & old
    queries=load('queries')
    assert len(queries)==len(targets)==128
    noise=randoms(1073337)
    errors=0
    for i,(q,t) in enumerate(zip(queries,targets)):
        if i%2:
            assert t[0]==targets[i-1][0] and len(set(t+targets[i-1]))==5
        assert set(q)=={'description','goal','hints'} and q['description']==incoming[t[0]]
        assert q['goal']==load('../retrieve/requests')[i%2]['goal']
        for k,j in zip(t,t[1:]):
            edge,=[r for r in cards[k]['refs'] if r['relation'].startswith('sent' if i%2 else 'received')]
            assert address(edge['names'])==j
        for k,v in zip(t,q['hints'],strict=True):
            offset=0 if int(next(noise)*8) else 1+int(next(noise)*7)
            assert (graph[k]['lane']+offset)%8==v
            errors+=bool(offset)
    # Validate model inputs and recover a distribution over each of the three axes.
    logits=dict(map(json.loads,Path('../../beam/results/scores.jsonl').read_bytes().splitlines()))
    assert len(logits)==96
    tables={}
    for line in Path('fields.in').read_bytes().splitlines():
        h,prompt,words=json.loads(line)
        assert digest(prompt.encode())==h and len(words)==len(logits[h])==16
        assert words in [sorted(a) for a in axes]
        assert all(math.isfinite(x) and x<=0 for x in logits[h])
        clue=prompt.split('Description: ')[1].split('<|im_end|>')[0]
        denom=math.log(sum(math.exp(x) for x in logits[h]))
        tables[clue]={k:math.floor((v-denom)*SCALE+.5) for k,v in zip(words,logits[h])}
    assert len(tables)==96

    @lru_cache(None)
    def rank(key):
        # Keep only the best 24 partial sums, resolving ties by address.
        choices=[(0,0)]
        for names,clue in zip(axes,key,strict=True):
            choices=nsmallest(24,((cost-tables[clue][name],16*idx+k)
                                  for cost,idx in choices for k,name in enumerate(names)))
        return choices
    return graph,queries,targets,rank,errors,cards


def replay(result,mode,i,language,graph,queries,rank):
    q=queries[i]
    hints=queries[(i+2)%128]['hints'] if mode=='shuffled' else q['hints']
    if mode=='blank':
        hints=[]
    agenda={}
    finals=[]
    serial=0
    def push(prefix,cost,key):
        nonlocal serial
        for more,child in rank(tuple(key)):
            agenda[serial]=(prefix+(child,),cost+more)
            serial+=1
    def debt(path,n):
        return PENALTY*sum(graph[k]['lane']!=v for k,v in zip(path,hints[:n]))
    push((),0,q['description'][language])
    limit=3 if mode in ('fixed','greedy','lateFixed') else 6
    waves=[]
    for step in range(limit):
        shown=0 if step<2 or (step==2 and mode.startswith('late')) else 1 if step==2 else 3
        order=sorted((cost+debt(p[:-1],shown),seq) for seq,(p,cost) in agenda.items()
                     if step>=3 or len(p)==step+1)
        batch=[seq for cost,seq in order[:PANEL[mode]] if not finals or cost<=finals[0][0]]
        if not batch:
            break
        opened=[]
        for seq in batch:
            p,cost=agenda.pop(seq)
            opened.append(list(p))
            if len(p)==3:
                finals.append((cost+debt(p,3),seq,list(p)))
            else:
                # All four binary decisions must implement the intended direction.
                refs=graph[p[-1]]['refs']
                ref,=[r for r in refs if r['relation'].startswith('sent' if i%2 else 'received')]
                push(p,cost,ref['description'][language])
        finals.sort()
        waves.append(dict(opened=opened,leader=finals[0][2] if finals else None))
    assert waves==result['waves'] and finals[0][2]==result['path']
    assert sum(len(w['opened']) for w in waves)==result['reads']
    assert [dict(path=p,score=-cost/SCALE) for cost,_,p in finals]==result['alternatives']
    remaining=min(cost+debt(p[:-1],3) for p,cost in agenda.values())
    assert result['unresolved']==(remaining<=finals[0][0])
    gap=min([remaining]+[v[0] for v in finals[1:]])-finals[0][0]
    assert result['margin']==gap/SCALE and result['score']==-finals[0][0]/SCALE


def main():
    graph,queries,targets,rank,errors,cards=validate()
    search=load('search')
    maps=load('beam-maps')
    answers=load('beam-final')
    assert len(maps)==1152 and len(answers['states'])==3456
    log=Log('arrows',answers['run'])
    summary=dict(laneErrors=errors,reason=answers['run'])
    def states(rows,b):
        c=Counter()
        for i,row in enumerate(rows):
            j=128*b+i
            turns=[cards[x]['turn'] for x in row['path']]
            assert turns==maps[j]
            for start,steps in read_arrow(i,j,turns,answers,log):
                target=trace([cards[x]['turn'] for x in targets[i]],start)
                c['endpoint']+=steps[-1]==target[-1]
                c['followsOpened']+=steps==trace(turns,start)
                c['joint']+=row['path']==targets[i] and steps==target
        return dict(c)
    for d,name in enumerate(('original','reworded')):
        group=search[name]
        summary[name]={}
        assert set(group)==set(PANEL)
        for mode,rows in group.items():
            assert len(rows)==128
            c=Counter()
            exact=[]
            for i,(item,t) in enumerate(zip(rows,targets)):
                replay(item,mode,i,d,graph,queries,rank)
                hit=item['path']==t
                exact.append(hit)
                c['coverage']+=any(v['path']==t for v in item['alternatives'])
                c['reads']+=item['reads']
                c['unresolved']+=item['unresolved']
                c['gapAbove2']+=item['margin']>=2
                c['rightAbove2']+=item['margin']>=2 and hit
                c['reopened']+=len(item['waves'])>3
                old=item['waves'][2]['leader']
                c['replaced']+=old!=item['path']
                c['reopenHelp']+=hit and old!=t
                c['reopenHarm']+=not hit and old==t
                baseline=group['greedy'][i]['path']==t
                c['rescued']+=hit and not baseline
                c['harmed']+=not hit and baseline
            c['exact']=sum(exact)
            c['pairs']=sum(a and b for a,b in zip(exact[::2],exact[1::2]))
            methods=['greedy','blank','fixed','twelve']
            if mode in methods:
                c.update(states(rows,4*d+methods.index(mode)))
            summary[name][mode]=dict(c)
            print(name,mode,c['exact'],'exact,',c['coverage'],'covered,',c['reopenHelp'],'recovered after rollback')
    summary['oracle']=states([dict(path=t) for t in targets],8)
    log.check()
    summary['hashes']={f:digest(Path(f).read_bytes()) for f in ('queries.json','index.json','targets.json','fields.in',
        '../../beam/results/scores.jsonl','search.json','beam-maps.json','beam-final.json')}
    Path('summary.json').write_text(json.dumps(summary,sort_keys=True,indent=2)+'\n')


if __name__=='__main__':
    main()
