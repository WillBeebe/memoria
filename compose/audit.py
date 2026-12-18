"""Check the actual model inputs, table provenance, balance and intervention scores."""
from collections import Counter
from hashlib import sha256
from itertools import product
import json
import math
from pathlib import Path
import re
import sys

if not __debug__:
    raise RuntimeError('assertions required')
D=Path(__file__).resolve().parents[1]/'build/compose'
letters=['123','PQR','XYZ','ABC']
states=range(3)


def load(name):
    return json.loads((D/name).read_text())


def sha(name):
    return sha256((D/name).read_bytes()).hexdigest()


def rows(name):
    return [json.loads(x) for x in (D/name).read_text().splitlines()]


def teacher():
    manifest=load('manifest.json')
    assert sha('teacher.in')==manifest['input']
    assert sha('teacher.jsonl')==manifest['output']
    data=rows('teacher.in')
    assert len(data)==3456
    counts=[[[0,0,0] for _ in range(288)] for _ in states]
    for j,((id1,prompt),(id2,n,z)) in enumerate(zip(data,rows('teacher.jsonl'),strict=True)):
        assert id1==id2==f't{j}'
        assert prompt.count('<|im_start|>user')==1 and prompt.count('%')==3
        assert re.search(r'Last six: [ABC]( [ABC]){5}[.]',prompt)
        assert not any(word in prompt for word in ['Stage','Start at',' -> ','unknown','route','map:'])
        assert len(z)==3 and all(math.isfinite(x) for x in z)
        block,rem=divmod(j//8,27)
        stage,pos=divmod(rem,9)
        counts[stage][9*block+pos][z.index(max(z))]+=1
    saved=[]
    for j,meta in enumerate(manifest['snapshots']):
        assert sha(meta['file'])==meta['digest']
        doc=load(meta['file'])
        assert doc['counts']==counts[j] and doc['kind']=='memoria-qwen3-votes-v1'
        saved.append([[a.index(max(a)) for a in counts[j][b*9:(b+1)*9]] for b in range(16)])
    print('Verified every one-step teacher input and recovered all three snapshots from raw votes.')
    return saved


def crossed():
    saved=teacher()
    truth=load('truth.json')
    idx=load('index.json')
    items=rows('student.in')
    prompts=dict(items)
    assert len(prompts)==len(items)
    assert all(sha256(q.encode()).hexdigest()[:20]==k for k,q in items)
    assert len(idx['local'])==432
    for i,key in enumerate(idx['local']):
        stage=i//9%3
        text=prompts[key]
        assert text.count(' -> ')==3 and 'Stage' not in text
        assert f'Input: {letters[stage][i%3]}.' in text
        pairs=re.findall(r'(\w) -> (\w)',text)
        assert sorted(x for x,_ in pairs)==sorted(letters[stage])
        for src,dst in pairs:
            pos=(i%9//3)*3+letters[stage].index(src)
            assert dst=='ABC'[saved[stage][i//27][pos]]
    for h in (2,3):
        cases=[r for r in idx['cases'] if r['h']==h]
        assert len(cases)==16*3**(h+1)
        seen=set()
        hidden={}
        for q in cases:
            b,x=q['b'],q['start']
            combo=tuple(q['choices'])
            key=(b,x,combo)
            assert key not in seen
            seen.add(key)
            text=prompts[q['full']]
            assert text.count(' -> ')==3*h and f'Start at {letters[3-h][x]}.' in text
            stages=[line for line in text.splitlines() if line.startswith('Stage ')]
            assert len(stages)==h
            assert prompts[q['reverse']]==text.replace('\n'.join(stages),'\n'.join(reversed(stages)))
            for j,(line,v) in enumerate(zip(stages,combo,strict=True)):
                stage=3-h+j
                pairs=re.findall(r'(\w) -> (\w)',line)
                assert sorted(src for src,_ in pairs)==sorted(letters[stage])
                for src,dst in pairs:
                    i=letters[stage].index(src)
                    assert dst==letters[stage+1][saved[stage][b][3*v+i]]
                assert prompts[q['omit'][j]]==text.replace(line,f'Stage {j+1}: unknown')
                x=truth[b*27+stage*9+v*3+x]
            for k in q['omit']+[q['bare']]:
                hidden.setdefault(k,Counter())[x]+=1
        assert seen==set(product(range(16),states,product(states,repeat=h)))
        assert all(c[0]==c[1]==c[2] for c in hidden.values())
        print('Depth',h,'all cases covered. Every incomplete prompt has exactly balanced labels.')


def check_metrics():
    score=load('score.json')
    assert all(sha(name)==digest for name,digest in score['hashes'].items())
    cases=load('index.json')['cases']
    ys=load('paths.json')
    logits={k:z.index(max(z)) for k,_,z in rows('student.jsonl')}
    for h in (2,3):
        panel=score['panels'][str(h)]
        for name in ['full','reverse','bare',*[f'omit{i}' for i in range(h)]]:
            count=0
            for q,y in zip(cases,ys,strict=True):
                if q['h']!=h:
                    continue
                key=q['omit'][int(name[-1])] if name.startswith('omit') else q[name]
                count+=logits[key]==y[0]
            assert count==panel['readouts'][name]['correct']
            if name.startswith('omit') or name=='bare':
                assert count*3==panel['n']
    print('Independent exact rescoring of single-pass predictions and omissions passed.')


def check_states():
    # Reconstruct every state prefix without consulting the actual route.
    forward={}
    for key,question in rows('student.in'):
        if 'order.\nStage 1:' in question and 'unknown' not in question:
            forward[key]=question.split('. Where do you end')[0]
    score=load('score.json')
    cases=load('index.json')['cases']
    for fmt in ['step','arrow']:
        trails={k:[] for k in forward}
        for stage in range(3):
            inputs=rows(f'{fmt}{stage+1}.in')
            outputs=rows(f'{fmt}{stage+1}.jsonl')
            pending=[(k,t) for k,t in forward.items() if stage<2 or 'Stage 3:' in t]
            for (k,s),(uid,text,alphabet),(rid,n,z) in zip(pending,inputs,outputs,strict=True):
                assert uid==rid==sha256(text.encode()).hexdigest()[:20] and len(z)==3
                assert all(math.isfinite(x) for x in z)
                h=3 if 'Stage 3:' in s else 2
                valid=['PQR','XYZ','ABC'][-h:]
                assert alphabet==valid[stage]
                assert text.startswith(s+'. ') and text.count('<|im_start|>assistant')==1
                partial=text.split('</think>\n\n')[-1]
                trace=[valid[j][x] for j,x in enumerate(trails[k])]
                if fmt=='step':
                    expected=''.join(f'Stage {j+1}:\n{v}\n' for j,v in enumerate(trace))+f'Stage {stage+1}:\n'
                else:
                    expected=' -> '.join([s[-1],*trace,''])
                assert partial==expected
                trails[k].append(z.index(max(z)))
        for h in (2,3):
            success=sum(trails[q['full']][-1]==y[0] for q,y in zip(cases,load('paths.json'),strict=True) if q['h']==h)
            assert success==score['panels'][str(h)]['readouts']['sequence' if fmt=='step' else 'arrow']['correct']
    print('Every intermediate input carried only the model’s previous predictions.')


if __name__=='__main__':
    checks={'teacher':teacher,'crossed':crossed,'metrics':check_metrics,'states':check_states}
    for check in sys.argv[1:] or ['crossed','metrics','states']:
        checks[check]()
