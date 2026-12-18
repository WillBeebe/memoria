"""Score unseen three-stage combinations from the exact prompts, independent of Fari."""
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path
import re
from score import posteriors, lines, digest


def signature(text):
    # Compare functions and starts, ignoring presentation order and source identifiers.
    return (tuple(sorted(re.findall(r'(\w) -> (\w)',text))),re.search('Start at (.)',text)[1])


def verify():
    merge=Path.cwd().name=='merge'
    assert merge or Path.cwd().name=='holdout'

    cases={r['key']:r for r in json.loads(Path('cases.json').read_text())}
    prior={text for _,text in lines('../student.in')}
    if merge:
        prior.update(text for _,text in lines('../holdout/student.in'))
    old={signature(t) for t in prior if 'unknown' not in t and 'Stage 3:' in t}
    assert len(old)==648
    current=set()
    robust=defaultdict(list)
    seen=set()
    predictions=posteriors('arrow')
    assert len(cases)==len(predictions)==648
    gold=json.loads(Path('../truth.json').read_text())
    bank=[json.loads(Path(f'../stage-{s+1}.json').read_text())['counts'] for s in range(3)]
    by_block=[0]*8
    states=[0,0,0]
    all_right=agree=0
    target=Counter()
    for key,text in lines('student.in'):
        assert text not in prior and hashlib.sha256(text.encode()).hexdigest()[:20]==key
        current.add(signature(text))
        row=cases[key]
        b=row['b']
        assert b in range(8) and row['start'] in range(3)
        assert len(row['variants'])==3 and set(row['variants'])<={0,1,2}
        seen.add((b,row['start'],*row['variants']))
        assert row['sources']==[b,(b+5)%16,(b+10)%16]
        first=row['first']
        if merge:
            assert first[0]==b<first[1]<first[2]<16
            assert len(set(first+row['sources'][1:]))==5
        else:
            assert first==[b,b,b]
        route=[]
        x=int(re.search('Start at ([123])',text)[1])-1
        assert x==row['start']
        y=x
        for s,v in enumerate(row['variants']):
            src=row['sources'][s]
            labels=['123','PQR','XYZ','ABC']
            pairs=re.findall(r'(\w) -> (\w)',text.splitlines()[2+s])
            assert len(pairs)==3 and len(dict(pairs))==3
            assert len({r for _,r in pairs})==(2 if merge and s==0 else 3)
            for left,right in pairs:
                idx=labels[s].index(left)
                block=first[idx] if s==0 else src
                counts=bank[s][block*9+3*v+idx]
                assert labels[s+1].index(right)==counts.index(max(counts))
            x=labels[s+1].index(dict(pairs)[labels[s][x]])
            y=gold[(first[y] if s==0 else src)*27+s*9+v*3+y]
            route.append(x)
            states[s]+=predictions[key][s]==x
        target[y]+=1
        robust[signature(text)].append(route==predictions[key])
        all_right+=route==predictions[key]
        agree+=x==y
        by_block[b]+=predictions[key][-1]==y
    assert len(seen)==648
    assert target=={0:216,1:216,2:216}
    assert current.isdisjoint(old) if merge else current.issubset(old)
    result=dict(uniqueIgnoringOrder=len(current),alsoSeenIgnoringOrder=len(current & old),
                correctInAllLayouts=sum(all(v) for v in robust.values()),
                n=len(cases),correct=sum(by_block),byBlock=by_block,states=states,
                allCorrect=all_right,lookup=agree,hashes={f:digest(f) for f in
                ['student.in','arrow1.jsonl','arrow2.jsonl','arrow3.jsonl']})
    Path('score.json').write_text(json.dumps(result,indent=2)+'\n')
    print(Path.cwd().name,sum(by_block),'correct,',all_right,'complete, by block',by_block)


if __name__=='__main__':
    verify()
