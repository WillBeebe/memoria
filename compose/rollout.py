"""Greedy, constrained state outputs. Uses no path lookup, answer key or teacher labels."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys


def digest(s):
    return hashlib.sha256(s.encode()).hexdigest()[:20]


def requests(arrows=False):
    rows=[]
    for line in Path('student.in').read_text().splitlines():
        key,text=json.loads(line)
        if not text.startswith('<|im_start|>user\nFollow') or 'unknown' in text or 'order.\nStage 1:' not in text:
            continue
        hops=3 if 'Stage 3:' in text else 2
        start,tail=text.split('. Where do you end after stage ')
        assert tail.startswith(str(hops)+'?')
        prompt=start+'. Give the output of each stage in order, one symbol per stage.<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\nStage 1:\n'
        if arrows:
            symbol=start[-1]
            prompt=start+'. Complete the route. Separate the symbols with arrows.<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n'+symbol+' -> '
        rows.append([key,prompt,['PQR','XYZ','ABC'][-hops:]])
    return rows


def run(execute,arrows=False):
    pending=requests(arrows)
    prefix='arrow' if arrows else 'step'
    for stage in range(1,4):
        path=Path(prefix+str(stage))
        queries=[[digest(prompt),prompt,choices[0]] for _,prompt,choices in pending]
        path.with_suffix('.in').write_text(''.join(json.dumps(q,separators=(',',':'))+'\n' for q in queries))
        if execute:
            with path.with_suffix('.in').open() as inputs,path.with_suffix('.jsonl').open('w') as outputs:
                subprocess.run(['./reader','Qwen3-8B-Q8_0.gguf','8'],stdin=inputs,stdout=outputs,check=True)
        results=path.with_suffix('.jsonl').read_text().splitlines()
        following=[]
        for (key,prompt,choices),query,result in zip(pending,queries,results,strict=True):
            rid,n,z=json.loads(result)
            assert rid==query[0] and 0<n<=128 and len(z)==3
            if len(choices)>1:
                symbol=choices[0][z.index(max(z))]
                separator=' -> ' if arrows else '\nStage '+str(stage+1)+':\n'
                following.append([key,prompt+symbol+separator,choices[1:]])
        pending=following
    assert not pending


if __name__=='__main__':
    if sys.argv[1:] not in (['--run'],['--replay'],['--run','--arrows'],['--replay','--arrows']):
        raise SystemExit('choose --run or --replay')
    run(sys.argv[1]=='--run','--arrows' in sys.argv)
