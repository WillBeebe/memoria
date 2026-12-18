"""Use the same paired six prompts in each batch. Only synthetic inputs reach this script."""
from pathlib import Path
import argparse
import importlib.metadata
import hashlib
import json
import random
import time

REVS = {"8B":"b968826d9c46dd6066d109eabc6255188de91218","14B":"40c069824f4251a91eefaf281ebe4c544efd3e18"}
DIGEST = "49028c9e2174da4a93e921d852239f136e37db2a9debc0b6ebd090e86d197963"
MLX_REV = "545dc4251c05440727734bcd94334791f6ab0192"


def local(folder):
    from mlx_lm import load
    import mlx.core as mx
    for name,want in [("model.safetensors","f2d29621aab300336ad645567ff38c42aac755513006ef4e8a579cf7ef5256d8"),
                      ("tokenizer.json","aeb13307a71acd8fe81861d94ad54ab689df773318809eed3cbe794b4492dae4")]:
        with (folder/name).open('rb') as f:
            assert hashlib.file_digest(f,'sha256').hexdigest()==want
    net,tok=load(str(folder))
    choices=mx.array(letter_ids(tok))
    def forward(rows):
        lens=[len(r) for r in rows]
        x=mx.array([r+[0]*(max(lens)-len(r)) for r in rows])
        last=net.model(x)[mx.arange(len(rows)),mx.array(lens)-1]
        return net.lm_head(last)[:,choices].astype(mx.float32).tolist()
    return tok,forward,dict(revision=MLX_REV,device=mx.device_info().get("device_name","Apple silicon"),mlx=importlib.metadata.version("mlx"))


def cloud(size):
    import torch
    import transformers
    from transformers import AutoModelForCausalLM, AutoTokenizer
    model_id="Qwen/Qwen3-"+size
    tok=AutoTokenizer.from_pretrained(model_id,revision=REVS[size],local_files_only=True)
    net=AutoModelForCausalLM.from_pretrained(model_id,revision=REVS[size],local_files_only=True,
        dtype=torch.bfloat16,device_map={"":0},use_safetensors=True,attn_implementation="sdpa").eval()
    choices=torch.tensor(letter_ids(tok),device='cuda')
    @torch.inference_mode()
    def forward(rows):
        lens=[len(r) for r in rows]
        x=torch.tensor([r+[0]*(max(lens)-len(r)) for r in rows],device='cuda')
        # Causal attention. Positions after the last real token cannot affect it.
        h=net.model(input_ids=x,use_cache=False).last_hidden_state
        last=h[torch.arange(len(rows),device="cuda"),torch.tensor(lens,device="cuda")-1]
        return net.lm_head(last).index_select(1,choices).float().cpu().tolist()
    return tok,forward,dict(revision=REVS[size],device=torch.cuda.get_device_name(),torch=torch.__version__,
                            transformers=transformers.__version__)


def letter_ids(tok):
    abc=[tok.encode(k,add_special_tokens=False) for k in 'ABC']
    assert all(len(row)==1 for row in abc)
    return [row[0] for row in abc]


def run(args):
    src=args.jobs.read_bytes()
    digest=hashlib.sha256(src).hexdigest()
    assert digest in (DIGEST,"3c7f129edf4f8c37391fa16fb66f93aae6a44086868f046244291d652ece6327")
    jobs=json.loads(src)
    small=args.model=="mlx8"
    if small:
        tok,forward,info=local(args.folder)
        # Three pairs in each of 16 population clusters, fixed before inference.
        indices=[i for i in range(256) if i//32 in (0,3,6)]
        batch=8
    else:
        tok,forward,info=cloud(args.model)
        indices=list(range(len(jobs)))
        batch=32
    def encode(text):
        ids=tok.apply_chat_template([dict(role="user",content=text)],tokenize=True,
                                    add_generation_prompt=True,enable_thinking=False)
        return list(getattr(ids,"input_ids",ids))
    tokens={i:[encode(q) for q in jobs[i]] for i in indices}
    print(args.model,len(tokens),info,flush=True)
    rng=random.Random(172921)
    # Warm every width. Wall clock includes tensor setup, model and reading back three logits.
    for d in range(6):
        forward([tokens[i][d] for i in indices[:batch]])
    order=list(range(0,len(indices),batch))
    rng.shuffle(order)
    with args.output.open('w') as f:
        print(json.dumps(dict(**info,model=args.model,batch=batch,inputs=digest)),file=f,flush=True)
        for step,start in enumerate(order):
            ids=indices[start:start+batch]
            precisions=list(range(6))
            rng.shuffle(precisions)
            for d in precisions:
                rows=[tokens[i][d] for i in ids]
                t0=time.perf_counter()
                z=forward(rows)
                ms=round((time.perf_counter()-t0)*1000,3)
                print(json.dumps(dict(i=ids,d=d,ms=ms,n=list(map(len,rows)),z=z),separators=(',',':')),file=f,flush=True)
            print('batch',step+1,'of',len(order),flush=True)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('model',choices=['mlx8','8B','14B'])
    parser.add_argument('jobs',type=Path)
    parser.add_argument('output',type=Path)
    parser.add_argument('--folder',type=Path)
    run(parser.parse_args())
