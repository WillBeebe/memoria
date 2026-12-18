"""Reconstruct the single-field condition from the saved raw model words."""
import json
from pathlib import Path
from collections import Counter
from audit import load, chat, digest, options, Log, trace, read_arrow


def run():
    catalog=load('library')
    cards=catalog['cards']
    axes=[dict(catalog['menus'][j]) for j in (0,1,17)]
    original={k:v for card in cards for r in card['refs'] for k,v in zip(r['names'],r['clues'])}
    alternate=json.loads(Path('../../retrieve/paraphrase.json').read_text())
    assert set(original)==set(alternate) and len(set(original.values())|set(alternate.values()))==96
    raw=Path('fields.jsonl').read_bytes()
    words={key:answer.strip().lower().removesuffix('.') for key,n,tokens,answer in map(json.loads,raw.splitlines())}
    assert len(words)==len(raw.splitlines())==96
    prompts=dict(map(json.loads,Path('fields.in').read_bytes().splitlines()))
    assert set(prompts)==set(words)
    def ask(j,clue):
        label=['animal','fruit','musical instrument'][j]
        names=', '.join(sorted(axes[j]))
        text=chat(f'Choose the {label} that best matches the description. Reply with just the matching name.\nOptions: {names}\nDescription: {clue}')
        key=digest(text.encode())
        assert prompts[key]==text
        return words[key]
    summary={'words':digest(raw),'inputs':digest(Path('fields.in').read_bytes())}
    for name,vocab in [('original',original),('alternate',alternate)]:
        mistakes={}
        for j,axis in enumerate(axes):
            for w in axis:
                a=ask(j,vocab[w])
                if a!=w:
                    mistakes[w]=a
        summary[name]={'correct':48-len(mistakes),'errors':mistakes}
    old={x for file in ['targets','extra-targets','fresh-targets'] for path in load(file) for x in path}
    new={x for path in load('last-targets') for x in path}
    assert len(new)==320 and not old & new
    links=Log('branches',load('guided')['links'])
    answers=load('field-final')
    reason=Log('states',answers['run'])
    maps=load('field-maps')
    rows=load('resolved')
    assert len(rows)==384 and len(maps)==640 and len(answers['states'])==1920
    def key(terms):
        return sum(axis[w]*16**(2-j) for j,(axis,w) in enumerate(zip(axes,terms,strict=True)))
    def payload(path):
        return [cards[i]['turn'] for i in path]
    hits=[]
    for block,name in enumerate(['fresh','last','reworded','freshOracle','lastOracle']):
        panel='fresh' if block in (0,3) else 'last'
        targets=load(panel+'-targets')
        vocab=alternate if block==2 else original
        counts=Counter()
        exact=[]
        prefix=[0]*3
        for i,q in enumerate(load(panel)):
            target=targets[i]
            assert q['goal']==load('requests')[i%2]['goal']
            assert target[0]==key(q['names'])
            for src,dest in zip(target,target[1:]):
                r,=[r for r in cards[src]['refs'] if r['relation'].startswith('sent' if i%2 else 'received')]
                assert key(r['names'])==dest
            if i%2:
                assert len(set(targets[i-1]+target))==5 and targets[i-1][0]==target[0]
            at=block*128+i
            if block<3:
                current=q
                path,queries,picks=[],[],[]
                for hop in range(3):
                    terms=[ask(j,vocab[word]) for j,word in enumerate(current['names'])]
                    queries.append(terms)
                    if not all(w in axis for w,axis in zip(terms,axes)):
                        break
                    path.append(key(terms))
                    if hop==2:
                        break
                    refs=cards[path[-1]]['refs']
                    text=chat(q['goal']+' Which other company do you visit next? Answer with its option letter only.\n'+options('The current company '+r['relation']+' this company.' for r in refs))
                    pick=links.decision(text,'AB')
                    current=refs[pick]
                    picks.append(pick)
                    counts['linkCorrect']+=current['relation'].startswith('sent' if i%2 else 'received')
                    counts['linkCalls']+=1
                assert rows[at]==dict(path=path,queries=queries,choices=picks)
            else:
                path=target
            hit=path==target
            exact.append(hit)
            for k in range(3):
                prefix[k]+=path[:k+1]==target[:k+1]
            counts['oppositePaths']+=path==targets[i^1]
            counts['shiftedPaths']+=path==targets[(i+2)%128]
            if len(path)<3:
                assert maps[at] is None and answers['states'][3*at:3*at+3]==[None]*3
                continue
            assert maps[at]==payload(path)
            counts['completed']+=1
            every=True
            for start,steps in read_arrow(i,at,maps[at],answers,reason):
                intended=trace(payload(target),start)
                counts['followsOpened']+=steps==trace(maps[at],start)
                counts['endpoint']+=steps[-1]==intended[-1]
                counts['luckyEndpoint']+=not hit and steps[-1]==intended[-1]
                counts['joint']+=hit and steps==intended
                every &= steps==intended
            counts['jointAllStarts']+=hit and every
        assert len(exact)==128
        hits.append(exact)
        summary[name]=dict(exact=sum(exact),prefix=prefix,pairs=sum(a and b for a,b in zip(exact[::2],exact[1::2])),**counts)
        print(name,prefix,'pairs',summary[name]['pairs'],'joint',counts['joint'],'endpoint',counts['endpoint'])
    reason.check()
    assert set(links.used)==set(links.rows)
    summary['correctBothPhrasings']=sum(a and b for a,b in zip(hits[1],hits[2]))
    summary['run']=answers['run']
    summary['hashes']={f:digest(Path(f+'.json').read_bytes()) for f in ['last','last-targets','resolved','field-maps','field-final']}
    Path('field-score.json').write_text(json.dumps(summary,sort_keys=True,indent=2)+'\n')


if __name__=='__main__':
    run()
