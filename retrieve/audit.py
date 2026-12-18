"""Independently reconstruct directory choices, directed paths and arrow traces."""
from collections import Counter
from hashlib import sha256
from itertools import permutations
import json
from pathlib import Path

if not __debug__:
    raise RuntimeError('Run with assertions enabled')


def load(name):
    return json.loads(Path(name+'.json').read_bytes())


def digest(data):
    return sha256(data).hexdigest()


def chat(question):
    return f'<|im_start|>user\n{question}<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n'


def options(lines):
    return '\n'.join(f'{chr(65+i)}. {line}' for i,line in enumerate(lines))


class Log:
    def __init__(self,name,meta):
        data=Path(name+'.jsonl').read_bytes()
        assert digest(data)==meta['hash']
        self.rows={}
        self.used=Counter()
        self.calls=meta['calls']
        tokens=0
        for raw in data.splitlines():
            key,n,z=json.loads(raw)
            assert key not in self.rows
            self.rows[key]=z
            tokens+=n
        assert len(self.rows)==meta['unique'] and tokens==meta['tokens']

    def decision(self,text,alphabet):
        raw=json.dumps([text,alphabet],separators=(',',':')).encode()
        key=digest(raw)
        self.used[key]+=1
        z=self.rows[key]
        assert len(z)==len(alphabet)
        return z.index(max(z))

    def check(self):
        assert set(self.rows)==set(self.used) and sum(self.used.values())==self.calls


def trace(turns,start):
    path=[]
    for t in turns:
        start=(start+t)%3
        path.append(start)
    return path


def read_arrow(i,index,opened,answers,reason):
    symbols=['123','PQR','XYZ','ABC']
    orders=list(permutations(range(3)))
    layout=(i*89+19)%216
    lines=[]
    for j,t in enumerate(opened):
        perm=orders[layout//(6**j)%6]
        pairs=[symbols[j][x]+' -> '+symbols[j+1][(x+t)%3] for x in perm]
        lines.append('Stage '+str(j+1)+': '+', '.join(pairs))
    for start in range(3):
        x=symbols[0][start]
        text=chat('Follow the maps in stage number order.\n'+'\n'.join(lines)+
                  f'\nStart at {x}. Complete the route. Separate the symbols with arrows.')+x+' -> '
        steps=[]
        for alphabet in symbols[1:]:
            v=reason.decision(text,alphabet)
            steps.append(v)
            text+=alphabet[v]+' -> '
        assert steps==answers['states'][3*index+start]
        yield start,steps


def audit():
    library,queries,targets=map(load,('library','requests','targets'))
    cards,menus=library['cards'],library['menus']
    assert len(cards)==4096 and len(menus)==273 and len(queries)==len(targets)==128
    axes=(0,1,17)
    vocab=[dict((w,i) for w,i in menus[p]) for p in axes]
    for j,menu in enumerate(menus):
        d=int(j>=1)+int(j>=17)
        assert sorted(i for _,i in menu)==list(range(16)) and all(vocab[d][w]==i for w,i in menu)
    def address(key):
        return sum(vocab[j][w]*16**(2-j) for j,w in enumerate(key['names']))
    relations=['received a shipment from','sent a shipment to']
    for card in cards:
        assert sorted(r['relation'] for r in card['refs'])==relations
    codes={}
    for key in queries+[r for c in cards for r in c['refs']]:
        for word,clue in zip(key['names'],key['clues'],strict=True):
            assert codes.setdefault(word,clue)==clue and word not in clue.split()
    assert len(codes)==len(set(codes.values()))==48
    roots=set()
    for i,q in enumerate(queries):
        assert ('downstream' in q['goal'])==bool(i%2)
        expected=[address(q)]
        for _ in range(2):
            refs=cards[expected[-1]]['refs']
            expected.append(address(next(r for r in refs if r['relation']==relations[i%2])))
        assert expected==targets[i]
        if i%2:
            assert queries[i-1]['names']==q['names']
            assert len(set(targets[i-1]+expected))==5
            roots.add(expected[0])
    assert len(roots)==64
    paths=load('paths')
    find=Log('find',paths['run'])
    results={}
    assert len(paths['traces'])==384
    for i,row in enumerate(paths['traces']):
        q=queries[i%128]
        mode=row['mode']
        assert mode==['clues','names','reverse'][i//128]
        current=q
        stages=[]
        actions=[]
        local=[]
        def ordered(items):
            return items[::-1] if mode=='reverse' else items
        for stage in range(3):
            pos=0
            for d,facet in enumerate(['animal','fruit','musical instrument']):
                menu=ordered(menus[pos+axes[d]])
                clue=' / '.join(current['names' if mode=='names' else 'clues'])
                text=chat(f'Find the archive record described by these three clues:\n{clue}\nSelect the {facet} that matches. Answer with its option letter only.\n'+options(w for w,_ in menu))
                index=find.decision(text,'ABCDEFGHIJKLMNOP')
                actions.append(index)
                word,value=menu[index]
                local.append(word==current['names'][d])
                pos=pos*16+value
            stages.append(pos)
            if stage<2:
                links=ordered(cards[pos]['refs'])
                text=chat(q['goal']+' Which other company do you visit next? Answer with its option letter only.\n'+options('The current company '+r['relation']+' this company.' for r in links))
                index=find.decision(text,'AB')
                actions.append(index)
                current=links[index]
                local.append(current['relation']==relations[i%2])
        assert actions==row['actions'] and stages==row['path']
        assert all(local)==(stages==targets[i%128])
        results.setdefault(mode,[]).append((stages,local))
    find.check()
    if not Path('answers.json').exists():
        raise RuntimeError('Missing model answers')
    answers=load('answers')
    reason=Log('reason',answers['run'])
    turns=load('turns')
    assert len(turns)==512 and len(answers['states'])==1536
    results['oracle']=[(t,[]) for t in targets]
    summary={'search':paths['run'],'reason':answers['run']}
    for group,(mode,rows) in enumerate(results.items()):
        exact=[path==target for (path,_),target in zip(rows,targets,strict=True)]
        count=Counter()
        for i,(path,local) in enumerate(rows):
            index=128*group+i
            intended=[cards[x]['turn'] for x in targets[i]]
            opened=[cards[x]['turn'] for x in path]
            assert turns[index]==opened
            all_starts=True
            for start,steps in read_arrow(i,index,opened,answers,reason):
                gold=trace(intended,start)
                visible=trace(opened,start)
                count['followsOpened']+=steps==visible
                count['endpoint']+=steps[-1]==gold[-1]
                count['luckyEndpoint']+=not exact[i] and steps[-1]==gold[-1]
                count['allStates']+=steps==gold
                count['joint']+=exact[i] and steps==gold
                count['rightPathEndpoint']+=exact[i] and steps[-1]==gold[-1]
                count['lookupOnOpened']+=visible[-1]==gold[-1]
                count['alwaysA']+=gold[-1]==0
                for name,other in [('opposite',i^1),('shifted',(i+2)%128)]:
                    count[name+'Endpoint']+=answers['states'][3*(128*group+other)+start][-1]==gold[-1]
                all_starts &= steps==gold
            count['jointAllStarts']+=exact[i] and all_starts
        panel=dict(exact=sum(exact),pairs=sum(a and b for a,b in zip(exact[::2],exact[1::2])),
                   prefix=[sum(path[:j]==t[:j] for (path,_),t in zip(rows,targets)) for j in (1,2,3)],
                   local=[sum(v) for v in zip(*(r[1] for r in rows))],
                   firstMiss=[sum(all(v[:j]) and not v[j] for _,v in rows) for j in range(len(rows[0][1]))],
                   shiftedPaths=sum(r[0]==targets[(i+2)%128] for i,r in enumerate(rows)),
                   oppositePaths=sum(r[0]==targets[i^1] for i,r in enumerate(rows)),**count)
        assert sum(panel['firstMiss'])+panel['exact']==128 and count['alwaysA']==128
        summary[mode]=panel
        print(mode,'exact',panel['exact'],'/128, pairs',panel['pairs'],'/64, endpoint',count['endpoint'],'/384, joint',count['joint'],'/384')
    reason.check()
    summary['sameAfterReversal']=sum(a[0]==b[0] for a,b in zip(results['clues'],results['reverse']))
    summary['correctBothOrders']=sum(a[0]==b[0]==t for a,b,t in zip(results['clues'],results['reverse'],targets))
    summary['hashes']={f:digest(Path(f+'.json').read_bytes()) for f in ('library','requests','targets','turns','paths','answers')}
    Path('score.json').write_text(json.dumps(summary,indent=2,sort_keys=True)+'\n')


if __name__=='__main__':
    audit()
