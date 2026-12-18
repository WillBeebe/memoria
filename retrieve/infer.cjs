'use strict'
// Batch independent requests. Reuse logits only for byte-identical prompt and alphabet pairs.
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const {spawnSync}=require('node:child_process')
const assert=require('node:assert/strict')
const sha=b=>createHash('sha256').update(b).digest('hex')
const load=name=>JSON.parse(fs.readFileSync(name+'.json'))
const save=(name,x)=>fs.writeFileSync(name+'.json',JSON.stringify(x)+'\n')
const chat=s=>'<|im_start|>user\n'+s+'<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n'
const letters='ABCDEFGHIJKLMNOP'
const display=list=>list.map((x,i)=>letters[i]+'. '+x).join('\n')
function model(name,live){
  const file=name+'.jsonl'
  const log=live?[]:fs.readFileSync(file,'utf8').trimEnd().split('\n').map(JSON.parse)
  const seen=new Map()
  let offset=0,calls=0,tokens=0
  function batch(queries){
    const todo=new Map()
    const keys=queries.map(([text,alphabet])=>{
      const key=sha(JSON.stringify([text,alphabet]))
      if(!seen.has(key))todo.set(key,[key,text,alphabet])
      return key
    })
    const jobs=[...todo.values()].sort(([a],[b])=>a<b?-1:1)
    if(live&&jobs.length){
      const input=jobs.map(x=>JSON.stringify(x)+'\n').join('')
      const run=spawnSync('./reader',['Qwen3-8B-Q8_0.gguf','8'],{input,encoding:'utf8',maxBuffer:16*1024*1024})
      if(run.status!==0)throw Error(run.error||run.stderr.slice(-1400))
      const rows=run.stdout.trimEnd().split('\n').map(JSON.parse)
      assert.equal(rows.length,jobs.length)
      log.push(...rows)
    }
    for(const [id,,alphabet] of jobs){
      const [actual,n,scores]=log[offset++]
      assert.equal(actual,id)
      assert(Number.isInteger(n)&&n>0&&n<=256)
      assert(scores.length===alphabet.length&&scores.every(Number.isFinite))
      tokens+=n
      seen.set(id,scores.indexOf(Math.max(...scores)))
    }
    calls+=queries.length
    if(live)console.log(name,calls,'decisions',offset,'unique',tokens,'tokens')
    return keys.map(k=>seen.get(k))
  }
  function finish(){
    assert.equal(offset,log.length)
    if(live)fs.writeFileSync(file,log.map(x=>JSON.stringify(x)+'\n').join(''))
    return {calls,unique:offset,tokens,hash:sha(fs.readFileSync(file))}
  }
  return {batch,finish}
}
module.exports={sha,load,save,chat,letters,display,model}
