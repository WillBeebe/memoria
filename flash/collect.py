"""Optional collection from Ada. Send only the frozen synthetic questions."""
from concurrent.futures import ThreadPoolExecutor
from hashlib import sha256
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.request

MODEL='tencent/deepseek/deepseek-flash'
ENDPOINT='https://ada.containerlabs.io/v1/chat/completions'


def ask(row):
    key,text=row
    payload=dict(model=MODEL,messages=[dict(role='user',content=text)],temperature=0,
                 thinking={'type':'disabled'},max_tokens=20)
    req=urllib.request.Request(ENDPOINT,data=json.dumps(payload).encode(),headers={
        'Authorization':'Bearer '+os.environ['ADA_API_KEY'],'Content-Type':'application/json'})
    for attempt in range(4):
        try:
            with urllib.request.urlopen(req,timeout=45) as response:
                doc=json.load(response)
            break
        except urllib.error.HTTPError as exc:
            if exc.code not in (429,500,502,503,504) or attempt==3:
                raise RuntimeError(f'Ada returned HTTP {exc.code}') from None
            delay=exc.headers.get('Retry-After','')
            time.sleep(max(3*2**attempt,int(delay) if delay.isdecimal() else 0))
        except (urllib.error.URLError,TimeoutError):
            if attempt==3:
                raise
            time.sleep(3*2**attempt)
    usage=doc['usage']
    if doc.get('model')!=MODEL or usage.get('provider')!='tencent':
        raise ValueError('Unexpected model or provider')
    choice=doc['choices'][0]
    text=choice['message'].get('content') or ''
    record={k:usage.get(k) for k in ['prompt_tokens','completion_tokens','cost_usd','cost_written_off_usd']}
    record['reasoning_tokens']=(usage.get('completion_tokens_details') or {}).get('reasoning_tokens',0)
    return [key,MODEL,choice['finish_reason'],text,record]


def main():
    raw=Path('plain.in').read_bytes()
    if sha256(raw).hexdigest()!='f94265ce599940ab477d2ee6a64f07f4b4ee6743720eeb051c4188ecbc12a795':
        raise ValueError('Expected frozen input')
    jobs=list(map(json.loads,raw.splitlines()))
    path=Path('deepseek.jsonl')
    previous=[json.loads(line)[0] for line in path.read_text().splitlines()] if path.exists() else []
    if previous!=[id for id,_ in jobs[:len(previous)]]:
        raise ValueError('Inconsistent partial file')
    with path.open('a') as out, ThreadPoolExecutor(max_workers=4) as pool:
        for i in range(len(previous),len(jobs),8):
            for row in pool.map(ask,jobs[i:i+8]):
                print(json.dumps(row,separators=(',',':')),file=out,flush=True)
            if i%40==0 or i+8>=len(jobs):
                print('Completed',min(len(jobs),i+8),flush=True)


if __name__=='__main__':
    main()
