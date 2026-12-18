'use strict'
// Only public requests, field distributions, direction logits and the index are needed here.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {chat,sha,display}=require('../retrieve/infer.cjs')
const {candidates,search}=require('./search.cjs')
const read=f=>fs.readFileSync(f,'utf8')
const rows=f=>read(f).trimEnd().split('\n').map(JSON.parse)
const {graph,axes}=JSON.parse(read('build/beam/index.json'))
const queries=JSON.parse(read('build/beam/queries.json'))
const labels=['animal','fruit','musical instrument']
const directions=new Map(rows('retrieve/results/branches.jsonl').map(([id,,z])=>[id,z.indexOf(Math.max(...z))]))
const raw=new Map(rows('beam/results/scores.jsonl'))
const table=new Map(),cache=new Map()
assert.equal(raw.size,96)
for(const [id,text,words] of rows('build/beam/fields.in')){
  const axis=labels.findIndex(w=>text.includes('Choose the '+w+' that'))
  assert.deepEqual(words,axes[axis].slice().sort())
  const clue=text.match(/Description: (.*?)<\|im_end\|>/)[1]
  const scores=raw.get(id)
  assert.equal(scores.length,16)
  table.set(clue,axes[axis].map(w=>scores[words.indexOf(w)]))
}
assert.equal(table.size,96)
function rank(clues){
  const key=clues.join('|')
  if(!cache.has(key))cache.set(key,candidates(clues.map(c=>table.get(c))))
  return cache.get(key)
}
function plan(q,d,hints,options){
  const next=record=>{
    const text=chat(q.goal+' Which other company do you visit next? Answer with its option letter only.\n'+
      display(record.refs.map(r=>'The current company '+r.relation+' this company.')))
    const choice=directions.get(sha(JSON.stringify([text,'AB'])))
    return record.refs[choice].description[d]
  }
  return search({first:q.description[d],open:async id=>graph[id],rank,next,hints,...options})
}
const modes={
  greedy:{width:1,backtrack:false},
  blank:{width:12,receipt:'none'},
  fixed:{width:12,backtrack:false},
  three:{width:3},six:{width:6},twelve:{width:12},
  shuffled:{width:12,receipt:'shift'},
  lateFixed:{width:12,delayAll:true,backtrack:false},
  lateReopen:{width:12,delayAll:true}
}
async function run(){
  const results={}
  for(const [d,name] of ['original','reworded'].entries()){
    results[name]={}
    for(const [method,{receipt,...options}] of Object.entries(modes)){
      const out=[]
      for(const [i,q] of queries.entries()){
        const hints=receipt==='none'?undefined:queries[receipt==='shift'?(i+2)%queries.length:i].hints
        out.push(await plan(q,d,hints,options))
      }
      results[name][method]=out
    }
  }
  const bytes=JSON.stringify(results)+'\n'
  fs.writeFileSync('build/beam/search.json',bytes)
  console.log('Sealed blind searches',sha(bytes))
}
module.exports={plan,queries}
if(require.main===module)run().catch(e=>{console.error(e);process.exitCode=1})
