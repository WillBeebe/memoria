'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {spawnSync}=require('node:child_process')
const search=require('../runtime/search.cjs')
const {model,load,save,chat,display,sha}=require('./infer.cjs')
const fresh=process.argv.includes('--fresh')
const prompts=fresh?load('fresh'):load('requests').concat(load('extra'))
const {cards,menus}=load('library')
const live=process.argv[2]==='--run',linker=model(fresh?'branches':'links',live)
const file=fresh?'terms.jsonl':'words.jsonl'
const guide='Use only these names.\n'+[0,1,17].map(i=>menus[i].map(row=>row[0]).sort().join(', ')).join('\n')+'\n'
const log=live?[]:fs.readFileSync(file,'utf8').trim().split('\n').map(JSON.parse)
const seen=new Map()
let offset=0
function write(keys){
  const input=keys.map(([key,guided])=>chat((guided?guide:'')+'Identify the animal, fruit and musical instrument, in that order. Use one common English noun for each. Reply with just the three lowercase names separated by commas.\n'+key.join(' / ')))
  const jobs=[...new Set(input)].filter(p=>!seen.has(p)).sort().map(p=>[sha(p),p])
  if(live&&jobs.length){
    const request=jobs.map(x=>JSON.stringify(x)+'\n').join('')
    const run=spawnSync('./decode',['Qwen3-8B-Q8_0.gguf'],{input:request,encoding:'utf8',maxBuffer:16*1024*1024})
    if(run.status!==0)throw Error(run.error||run.stderr.slice(-1300))
    const rows=run.stdout.trimEnd().split('\n').map(JSON.parse)
    assert.equal(rows.length,jobs.length)
    log.push(...rows)
  }
  for(const [id,text] of jobs){
    const [key,n,tokens,answer]=log[offset++]
    assert.equal(key,id)
    assert(n>0&&n<=224&&tokens.length<=20&&tokens.every(Number.isInteger))
    seen.set(text,answer)
  }
  return input.map(p=>seen.get(p))
}
const tasks=(fresh?['clues','guide']:['clues','names']).flatMap(mode=>prompts.map(({goal,...key})=>({
  mode,goal,key,agent:search(),path:[],queries:[],links:[]
})))
for(let j=0;j<3;j++){
  const active=tasks.filter(t=>t.path.length===j)
  const answers=write(active.map(t=>[t.key[t.mode==='names'?'names':'clues'],t.mode==='guide']))
  active.forEach((t,i)=>{
    const text=answers[i]
    t.queries.push(text)
    const fields=text.trim().toLowerCase().replace(/\.$/,'').split(',').map(s=>s.trim())
    if(fields.length!==3)return
    for(const word of fields){
      const item=menus[t.agent.menu()].find(([name])=>name===word)
      if(!item)return
      assert(t.agent.select(item[1])>=0)
    }
    t.path.push(t.agent.card(j))
  })
  console.log('stage',j+1,'requested',active.length,'unique prompts so far',offset)
  if(j===2)break
  const opened=active.filter(t=>t.path.length===j+1)
  const refs=t=>cards[t.path[j]].refs
  const picks=linker.batch(opened.map(t=>[chat(t.goal+' Which other company do you visit next? Answer with its option letter only.\n'+
    display(refs(t).map(r=>'The current company '+r.relation+' this company.'))),'AB']))
  opened.forEach((t,i)=>{
    t.links.push(picks[i])
    t.key=refs(t)[t.agent.link(picks[i])]
  })
}
assert.equal(offset,log.length)
if(live)fs.writeFileSync(file,log.map(x=>JSON.stringify(x)+'\n').join(''))
save(fresh?'guided':'written',{links:linker.finish(),words:sha(fs.readFileSync(file)),unique:offset,
  traces:tasks.map(({mode,path,queries,links})=>({mode,path,queries,links}))})
