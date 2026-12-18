"""Verify greedy searches without the Fari runtime or the JavaScript parser."""
from collections import Counter
from pathlib import Path
import json
from audit import chat, digest, load, Log, options, trace, read_arrow


def check(fresh=False):
    library=load('library')
    cards=library['cards']
    words=[dict(library['menus'][i]) for i in (0,1,17)]
    def address(key):
        a,b,c=(words[d][word] for d,word in enumerate(key))
        return 256*a+16*b+c
    requests=load('requests')+load('extra')
    targets=load('targets')+load('extra-targets')
    if fresh:
        old={x for path in targets for x in path}
        requests,targets=load('fresh'),load('fresh-targets')
        assert len(requests)==len(targets)==128
    assert len(requests)==len(targets)==(128 if fresh else 256)
    if not fresh:
        old={x for path in targets[:128] for x in path}
    new={x for path in (targets if fresh else targets[128:]) for x in path}
    assert not old & new and len(new)==320
    dictionary={word:clue for c in cards for r in c['refs'] for word,clue in zip(r['names'],r['clues'])}
    def inbound(ref):
        return ref['relation']=='received a shipment from'
    for i,q in enumerate(requests):
        assert [dictionary[w] for w in q['names']]==q['clues']
        assert q['goal']==load('requests')[i%2]['goal']
        path=[address(q['names'])]
        for _ in range(2):
            ref,=[r for r in cards[path[-1]]['refs'] if inbound(r)==(i%2==0)]
            path.append(address(ref['names']))
        assert path==targets[i]
        if i%2:
            assert targets[i-1][0]==path[0] and len(set(path+targets[i-1]))==5

    data=load('guided' if fresh else 'written')
    raw=Path('terms.jsonl' if fresh else 'words.jsonl').read_bytes()
    assert digest(raw)==data['words']
    outputs={key:answer for key,n,tokens,answer in map(json.loads,raw.splitlines())}
    assert len(outputs)==len(raw.splitlines())==data['unique']
    links=Log('branches' if fresh else 'links',data['links'])
    seen=set()
    n=len(targets)
    assert len(data['traces'])==n*2
    guide='Use only these names.\n'+'\n'.join(', '.join(sorted(axis)) for axis in words)+'\n'
    for j,row in enumerate(data['traces']):
        question=requests[j%n]
        mode='clues' if j<n else ('guide' if fresh else 'names')
        field='names' if mode=='names' else 'clues'
        assert mode==row['mode']
        ref=question
        path,queries,picks=[],[],[]
        for hop in range(3):
            prompt=chat((guide if mode=='guide' else '')+'Identify the animal, fruit and musical instrument, in that order. Use one common English noun for each. Reply with just the three lowercase names separated by commas.\n'+' / '.join(ref[field]))
            key=digest(prompt.encode())
            seen.add(key)
            answer=outputs[key]
            queries.append(answer)
            terms=[v.strip() for v in answer.strip().lower().removesuffix('.').split(',')]
            if len(terms)!=3 or any(x not in words[k] for k,x in enumerate(terms)):
                break
            path.append(address(terms))
            if hop==2:
                break
            refs=cards[path[-1]]['refs']
            message=chat(question['goal']+' Which other company do you visit next? Answer with its option letter only.\n'+options('The current company '+r['relation']+' this company.' for r in refs))
            pick=links.decision(message,'AB')
            picks.append(pick)
            ref=refs[pick]
        assert (path,queries,picks)==(row['path'],row['queries'],row['links'])
    assert set(outputs)==seen
    links.check()
    print('Verified all generated queries, exact matches, link decisions and withheld keys.')


    turns=load('guided-maps' if fresh else 'maps')
    answers=load('guided-final' if fresh else 'final')
    reason=Log('combine' if fresh else 'compose',answers['run'])
    paths=[v['path'] for v in data['traces']]+targets
    assert len(turns)==len(paths)==3*n and len(answers['states'])==9*n
    summary={'links':data['links'],'uniqueQueries':data['unique'],'words':data['words'],'reason':answers['run']}
    def payload(path):
        return [cards[k]['turn'] for k in path]
    for base in range(0,3*n,128):
        group=base//n
        mode=['clues','guide' if fresh else 'names','oracle'][group]
        panel=('fresh' if fresh else 'extra' if base%n else 'original')+'_'+mode
        exact=[]
        counts=Counter()
        prefix=[0]*3
        for j in range(base,base+128):
            path=paths[j]
            target=targets[j%n]
            hit=path==target
            exact.append(hit)
            for k in range(3):
                prefix[k]+=path[:k+1]==target[:k+1]
            counts['oppositePaths']+=path==targets[(j%n)^1]
            counts['shiftedPaths']+=path==targets[(j+2)%n]
            if group<2:
                row=data['traces'][j]
                counts['queries']+=len(row['queries'])
                for x,pick in enumerate(row['links']):
                    counts['linkCalls']+=1
                    counts['linkCorrect']+=inbound(cards[path[x]]['refs'][pick])==(j%2==0)
            if len(path)!=3:
                assert turns[j] is None and answers['states'][3*j:3*j+3]==[None]*3
                continue
            counts['completed']+=1
            assert turns[j]==payload(path)
            every=True
            for start,steps in read_arrow(j%128,j,turns[j],answers,reason):
                gold=trace(payload(target),start)
                visible=trace(payload(path),start)
                counts['followsOpened']+=steps==visible
                counts['endpoint']+=steps[-1]==gold[-1]
                counts['luckyEndpoint']+=not hit and steps[-1]==gold[-1]
                counts['allStates']+=steps==gold
                counts['joint']+=hit and steps==gold
                counts['rightPathEndpoint']+=hit and steps[-1]==gold[-1]
                counts['lookupOnOpened']+=visible[-1]==gold[-1]
                every &= steps==gold
            counts['jointAllStarts']+=hit and every
        summary[panel]=dict(prefix=prefix,exact=sum(exact),pairs=sum(a and b for a,b in zip(exact[::2],exact[1::2])),**counts)
        print(panel, prefix,'pairs',summary[panel]['pairs'],'completed',counts['completed'],'endpoint',counts['endpoint'],'joint',counts['joint'])
    reason.check()
    files=['fresh','fresh-targets','guided','guided-maps','guided-final'] if fresh else ['extra','extra-targets','written','maps','final']
    summary['hashes']={f:digest(Path(f+'.json').read_bytes()) for f in files}
    Path('guide-score.json' if fresh else 'query-score.json').write_text(json.dumps(summary,sort_keys=True,indent=2)+'\n')


if __name__=='__main__':
    import sys
    check('--fresh' in sys.argv)
