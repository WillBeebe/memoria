"""Score the sealed student outputs and check the independent Fari routes."""
from collections import Counter, defaultdict
from pathlib import Path
import hashlib
import json
from random import Random
from statistics import mean
from rollout import requests

if not __debug__:
    raise RuntimeError('verification requires assertions')

def load(name):
    return json.loads(Path(name+'.json').read_text())


def lines(name):
    return [json.loads(s) for s in Path(name).read_text().splitlines()]


def digest(name):
    return hashlib.sha256(Path(name).read_bytes()).hexdigest()


def top(z):
    return z.index(max(z))


def index(b,s,v,x):
    return ((b*3+s)*3+v)*3+x


def posteriors(prefix):
    pending=requests(prefix=='arrow')
    outputs=defaultdict(list)
    for j in range(1,4):
        current=[]
        rows=lines(f'{prefix}{j}.jsonl')
        for (key,_,letters),(_,_,z) in zip(pending,rows,strict=True):
            outputs[key].append(top(z))
            if len(letters)>1:
                current.append((key,None,letters[1:]))
        pending=current
    assert not pending
    return outputs


def interval(values):
    # Equal-sized blocks. Resample whole blocks to keep crossed queries together.
    r=Random(23563)
    assert len(values)==16
    boot=sorted(sum(r.choices(values,k=16))/16 for _ in range(10000))
    return [round(100*boot[i],2) for i in (249,9749)]


def describe(rows,name):
    guesses=[r[name] for r in rows]
    wins=[int(g==r['target']) for g,r in zip(guesses,rows)]
    blocks=[mean(w for w,r in zip(wins,rows) if r['b']==b) for b in range(16)]
    return {'correct':sum(wins),'byBlock':[round(x,6) for x in blocks],
            'block95':interval(blocks),'storedMatch':sum(g==r['lookup'] for g,r in zip(guesses,rows)),
            'eventCorrect':sum(g==r['event'] for g,r in zip(guesses,rows))}


def cycles(rows,stage,method):
    groups=defaultdict(list)
    for r in rows:
        combo=r['choices']
        key=(r['b'],r['start'],*combo[:stage],*combo[stage+1:])
        groups[key].append((r[method],r['target']))
    assert all(sorted(y for _,y in g)==[0,1,2] for g in groups.values())
    return dict(groups=len(groups),allCorrect=sum(all(a==b for a,b in g) for g in groups.values()),
                allDifferent=sum(len({a for a,_ in g})==3 for g in groups.values()))


def score():
    index_data=load('index')
    truth=load('truth')
    seq=posteriors('step')
    arrow=posteriors('arrow')
    student=lines('student.jsonl')
    predicted={key:top(z) for key,_,z in student}
    stored=[None]*432
    ties=0
    for stage in range(3):
        bank=load('stage-'+str(stage+1))
        for b in range(16):
            for v in range(3):
                for i in range(3):
                    votes=bank['counts'][9*b+3*v+i]
                    assert sum(votes)==8
                    stored[index(b,stage,v,i)]=top(votes)
                    ties+=votes.count(max(votes))>1
    local=[predicted[key] for key in index_data['local']]
    out={'hashes':{f:digest(f) for f in ['teacher.in','teacher.jsonl','student.in','student.jsonl',
         'step1.in','step1.jsonl','step2.in','step2.jsonl','step3.in','step3.jsonl',
         'arrow1.in','arrow1.jsonl','arrow2.in','arrow2.jsonl','arrow3.in','arrow3.jsonl','index.json','truth.json','paths.json']},
         'nEdges':len(stored),'ties':ties,'learned':sum(x==y for x,y in zip(stored,truth)),
         'oneStepRead':sum(x==y for x,y in zip(stored,local)),
         'oneStepCorrect':sum(x==y for x,y in zip(local,truth)),
         'uniqueStudentPrompts':len(predicted),'panels':{}}
    assert len(seq)==len({q['full'] for q in index_data['cases']})
    trace=[]
    for h in (2,3):
        rows=[]
        redacted=defaultdict(Counter)
        for q,(goal,lookup,controller,event) in zip(index_data['cases'],load('paths'),strict=True):
            if q['h']!=h:
                continue
            # Independent route composition using fixed row indices, with the same student input.
            def path(bank):
                trail=[]
                x=q['start']
                for j,v in enumerate(q['choices']):
                    x=bank[index(q['b'],3-h+j,v,x)]
                    trail.append(x)
                return trail
            visible=path(stored)
            assert (goal,lookup,controller)==(path(truth)[-1],visible[-1],path(local)[-1])
            reported=seq[q['full']]
            arrows=arrow[q['full']]
            assert len(reported)==len(arrows)==h
            row=dict(q,target=goal,lookup=lookup,controller=controller,event=event,sequence=reported[-1],
                     trail=reported,arrows=arrows,arrow=arrows[-1],visible=visible)
            for name in ('bare','full','reverse'):
                row[name]=predicted[q[name]]
            for j,key in enumerate(q['omit']):
                row['omit'+str(j)]=predicted[key]
                redacted[key][goal]+=1
            redacted[q['bare']][goal]+=1
            trace.append([row[k] for k in ('full','sequence','arrow','controller','lookup')])
            rows.append(row)
        assert len(rows)==16*3**(h+1)
        assert all(c[0]==c[1]==c[2] for c in redacted.values())
        methods=['bare',*['omit'+str(j) for j in range(h)],'full','reverse','sequence','arrow','controller','lookup']
        panel={'n':len(rows),'firstTokenCounts':[sum(r['full']==k for r in rows) for k in range(3)],'readouts':{name:describe(rows,name) for name in methods},
               'arrowsAllCorrect':sum(r['arrows']==r['visible'] for r in rows),
               'arrowStateMatches':[sum(r['arrows'][j]==r['visible'][j] for r in rows) for j in range(h)],
               'allStatesCorrect':sum(r['trail']==r['visible'] for r in rows),
               'stateMatches':[sum(r['trail'][j]==r['visible'][j] for r in rows) for j in range(h)],
               'cycles':{m:[cycles(rows,j,m) for j in range(h)] for m in ['full','sequence','arrow','controller','lookup']}}
        out['panels'][h]=panel
        print(h,'hops',len(rows),{k:r['correct'] for k,r in panel['readouts'].items()})
    Path('trace.json').write_text(json.dumps(trace))
    Path('score.json').write_text(json.dumps(out,indent=2)+'\n')


if __name__=='__main__':
    score()
