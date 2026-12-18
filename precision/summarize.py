"""Report prediction success separately from reading the numeric ordering."""
import hashlib
import json
import math
import statistics
from pathlib import Path
from run import REVS, MLX_REV

HERE = Path(__file__).resolve().parent
BUILD = HERE.parent/'build/precision'
LABELS = json.loads((BUILD/'labels.json').read_text())
NAMES = ['8b-bf16','14b-bf16','8b-4bit']


def read(name, zeros=False):
    raw = (HERE/'results'/(name+('-zeros' if zeros else '')+'.jsonl')).read_text()
    meta,*batches = [json.loads(line) for line in raw.splitlines()]
    source=(BUILD/('zeros.json' if zeros else 'jobs.json')).read_bytes()
    assert meta['inputs']==hashlib.sha256(source).hexdigest()
    small=name=='8b-4bit'
    assert meta['batch']==(8 if small else 32)
    expected={'8b-4bit':'mlx8','8b-bf16':'8B','14b-bf16':'14B'}[name]
    assert meta['model']==expected
    assert meta['revision']==(MLX_REV if small else REVS[expected])
    target=set(i for i in range(256) if i//32 in (0,3,6)) if small else set(range(256 if zeros else len(LABELS)))
    predictions=[{} for _ in range(6)]
    times=[[] for _ in range(6)]
    for batch in batches:
        d=batch['d']
        assert 0<=d<=5 and len(batch['i'])==meta['batch'] and batch['ms']>0
        # Only compare wall-clock times from the game panel, not stress examples.
        if max(batch['i'])<256:
            times[d].append(batch['ms'])
        for i,n,z in zip(batch['i'],batch['n'],batch['z'],strict=True):
            assert i not in predictions[d] and len(z)==3 and all(map(math.isfinite,z))
            scores=[math.exp(v-max(z)) for v in z]
            predictions[d][i] = (z.index(max(z)), n, [s/sum(scores) for s in scores],z.count(max(z))>1)
    for rows in predictions:
        assert set(rows)==target
    return meta,predictions,times


def summarize(rows,ids):
    subset=sorted(ids)
    actual=sum(rows[i][0]==LABELS[i]['actual'] for i in subset)
    leader=sum(rows[i][0]==LABELS[i]['best'] for i in subset)
    loss=statistics.mean(-math.log(rows[i][2][LABELS[i]['actual']]) for i in subset)
    return dict(n=len(subset),correct=actual,leader=leader,loss=round(loss,5),
                meanTokens=round(statistics.mean(rows[i][1] for i in subset),3),
                ties=sum(rows[i][3] for i in subset))


def compare(a,b,ids):
    gains=[0]*16
    for i in ids:
        y=LABELS[i]['actual']
        gains[int(LABELS[i]['room'][-2:])//2]+=int(a[i][0]==y)-int(b[i][0]==y)
    total=sum(gains)
    dist={0:1}
    for x in gains:
        nxt={}
        for k,n in dist.items():
            for sign in [-1,1]:
                nxt[k+sign*x]=nxt.get(k+sign*x,0)+n
        dist=nxt
    return dict(change=total,p=round(sum(n for k,n in dist.items() if abs(k)>=abs(total))/65536,6),
                switches=sum(a[i][0]!=b[i][0] for i in ids))


def report(name):
    meta,pred,times=read(name)
    zeros=None if name=='8b-4bit' else read(name,True)[1]
    game={i for i in pred[0] if i<256}
    records=[]
    for d,rows in enumerate(pred):
        s=summarize(rows,game)
        s.update(digits=d,ms=round(statistics.median(times[d]),3),
                 batches=len(times[d]),vsInteger=compare(rows,pred[0],game))
        if zeros is not None:
            s['subset96']=summarize(rows,[i for i in game if i//32 in (0,3,6)])
            s['padding']=summarize(zeros[d],game)
            s['vsPadding']=compare(rows,zeros[d],game)
            s['stress']=[]
            for needed in range(6):
                group=[i for i in rows if LABELS[i].get('needed')==needed]
                assert len(group)==48
                s['stress'].append(sum(rows[i][0]==LABELS[i]['best'] for i in group))
        records.append(s)
    print(name,'digits / correct / rank / loss / tokens / batch ms / padded / stress')
    for s in records:
        print(*[s[k] for k in ['digits','correct','leader','loss','meanTokens','ms']],
              s.get('padding',{}).get('correct'),s.get('stress',''))
    return dict(meta=meta,rows=records)


def transfer():
    """Score the disjoint student set. Read answer labels only after producing votes."""
    folder=BUILD/'build'
    data=json.loads((folder/'transfer.json').read_text())
    assert hashlib.sha256((folder/(data['digest']+'.json')).read_bytes()).hexdigest()==data['digest']
    library=json.loads((folder/(data['digest']+'.json')).read_text())
    queries=json.loads((HERE.parent/'build/queries.json').read_text())
    tasks=json.loads((folder/'prompts.json').read_text())
    assert all(hashlib.sha256(text.encode()).hexdigest()==key for key,text in tasks)
    def load(path):
        result={}
        for line in path.read_text().splitlines():
            key,n,z=json.loads(line)
            assert key not in result and len(z)==3 and all(map(math.isfinite,z))
            result[key]=(z.index(max(z)),n)
        return result
    student=load(HERE/'results/student.jsonl')
    assert set(student)==set(dict(tasks))
    plain=load(HERE.parent/'results/confirm/logits.jsonl')
    features=json.loads((HERE.parent/'build/features.json').read_text())
    local=read('8b-4bit')[1]
    rows=data['rows']
    ids=[r['i'] for r in rows]
    assert len(set(ids))==len(ids)==42 and all(i in local[0] for i in ids)
    arms={k:{r['i']:student[r[k]] for r in rows} for k in ('large5','large0','peer5','wrong','uniform')}
    arms['bare']={i:plain[features[i]['plain']] for i in ids}
    arms['counts']=local[0]
    arms['counts2']=local[2]
    results={}
    for key,pred in arms.items():
        results[key]=dict(correct=sum(pred[i][0]==LABELS[i]['actual'] for i in ids),
                          rank=sum(pred[i][0]==LABELS[i]['best'] for i in ids),
                          vsTeacher=compare(pred,arms['large5'],ids))
    votes={}
    for name,teacher in library['teachers'].items():
        direct=ties=rank=0
        for i in ids:
            query=queries[i]
            j=3*int(query['prefix'][-2:],3)
            counts=teacher['cells'][query['room']][j:j+3]
            pick=counts.index(max(counts))
            direct+=pick==LABELS[i]['actual']
            rank+=pick==LABELS[i]['best']
            ties+=counts.count(max(counts))>1
        votes[name]=dict(correct=direct,leader=rank,ties=ties)
    print('Student',len(ids),'of',len(local[0]),{k:v['correct'] for k,v in results.items()})
    return dict(digest=data['digest'],covered=len(ids),candidates=len(local[0]),
                oneVote=sum(r['support']==1 for r in rows),distinct=len(tasks),votes=votes,arms=results)


if __name__=='__main__':
    summary={model: report(model) for model in NAMES}
    summary['transfer']=transfer()
    (BUILD/'summary.json').write_text(json.dumps(summary,indent=2)+'\n')
