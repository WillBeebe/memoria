'use strict'
// Teacher forecasts stay in a separate namespace. Never publish them as outcomes.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const bank=require('../runtime/collective.cjs')
const {sha}=require('../memory.cjs')
const prompt=require('../format.cjs')
const scoring=require('./scoring_gen.cjs')
const queries=require('../build/queries.json')
const out='build/precision/build/'
fs.mkdirSync(out,{recursive:true})
const student=i=>scoring.isGamePanel(i)&&scoring.isStudentCluster(Math.floor(i/32))
const reserved=new Set(queries.filter((_,i)=>student(i)).map(q=>q.prefix))
assert.equal(reserved.size,48)
function teach(model,digits){
  const logs=fs.readFileSync('precision/results/'+model+'-bf16.jsonl','utf8').trim().split('\n').map(JSON.parse)
  const meta=logs.shift()
  assert.equal(meta.inputs,sha(fs.readFileSync('build/precision/jobs.json')))
  const rooms={},seen=new Set()
  for(const {d,i,z} of logs) if(d===digits) i.forEach((index,j)=>{
    if(index>=queries.length||student(index)) return
    const {prefix,room}=queries[index]
    assert(!reserved.has(prefix)&&!seen.has(index))
    seen.add(index)
    const g=rooms[room]??=bank()
    const pick=z[j].indexOf(Math.max(...z[j]))
    assert.equal(g.learn(+prefix[4],+prefix[5],pick),1)
  })
  assert.equal(seen.size,160)
  const cells={}
  for(const [room,g] of Object.entries(rooms)){
    g.freeze()
    cells[room]=Array.from({length:27},(_,k)=>g.cell(k))
    assert.equal(cells[room].reduce((a,b)=>a+b),5)
  }
  return {revision:meta.revision,digits,cells}
}
const library={kind:'forecast-votes-v1',teachers:{
  large5:teach('14b',5),large0:teach('14b',0),peer5:teach('8b',5)
}}
const source=JSON.stringify(library)+'\n'
const path=out+sha(source)+'.json'
fs.writeFileSync(path,source)
const snapshot=fs.readFileSync(path)
assert.equal(sha(snapshot),sha(source))
const {teachers}=JSON.parse(snapshot)
function votes(teacher,i){
  const {prefix,room}=queries[i]
  const base=parseInt(prefix.slice(-2),3)*3
  return teachers[teacher].cells[room].slice(base,base+3)
}
const jobs=new Map(),rows=[]
for(const [i,{prefix}] of queries.entries()) if(student(i)){
  assert.equal(queries[i^1].prefix,prefix)
  const counts=votes('large5',i)
  const support=counts.reduce((a,b)=>a+b)
  if(!support) continue
  const history=[...prefix].map(n=>'ABC'[n]).join('')
  function job(v){
    const text=prompt(history,v,0).replace('historical frequencies','earlier model vote shares')
    const key=sha(text)
    jobs.set(key,text)
    return key
  }
  rows.push({i,support,large5:job(counts),wrong:job(votes('large5',i^1)),
    large0:job(votes('large0',i)),peer5:job(votes('peer5',i)),uniform:job([1,1,1])})
}
assert.equal(rows.length,42)
fs.writeFileSync(out+'prompts.json',JSON.stringify([...jobs])+'\n')
fs.writeFileSync(out+'transfer.json',JSON.stringify({digest:sha(source),rows})+'\n')
console.log(rows.length,'covered decisions,',jobs.size,'distinct student prompts, library',sha(source))
