'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {open,sha,proposal}=require('./reader.cjs')
const {readout}=require('./build.cjs')
const {dir,results,validation}=require('./paths.cjs')
const read=file=>fs.readFileSync(dir+file)
const load=file=>JSON.parse(read(file))
const {rows,queries}=load('cases.json')
const {versions}=load('manifest.json')
const bare=readout('bare'),text=validation?null:readout('text'),keys=load('keys.json')
const top=p=>p.indexOf(Math.max(...p))
const sum=a=>a.reduce((x,y)=>x+y,0)
const normalize=p=>p.map(x=>x/sum(p))
const smooth=v=>normalize(v.map(n=>n+1))
const scale=v=>Number(v.toFixed(6))
const predictions={bare:[]}
if(text)predictions.text=[]
const totalTokens={bare:0,text:0}
const tokens=name=>new Map(fs.readFileSync(results+name+'.jsonl','utf8').trim().split('\n').map(s=>JSON.parse(s)))
const lengths={bare:tokens('bare'),text:text&&tokens('text')}
for(const [i,q] of queries.entries()){
  predictions.bare.push(normalize(proposal(bare.out.get(q.key))))
  if(text) predictions.text.push(normalize(proposal(text.out.get(keys[i]))))
  totalTokens.bare+=lengths.bare.get(q.key)
  if(text) totalTokens.text+=lengths.text.get(keys[i])
}
for(const [n,{file,sha256}] of Object.entries(versions)){
  const bank=open(read(file),sha256)
  const direct=[],wrong=[],plurality=[],observed=[],tempered=[],mismatch=[]
  for(const {cell,history,key} of queries){
    const room=Math.floor(cell/9), logits=bare.out.get(key)
    const {votes,probabilities}=bank.read(room,history,logits)
    assert.equal(sum(votes),Number(n))
    direct.push(probabilities)
    tempered.push(bank.read(room,history,logits,8).probabilities)
    mismatch.push(bank.read(room^1,history,logits,8).probabilities)
    wrong.push(bank.read(room^1,history,logits).probabilities)
    plurality.push(smooth(votes))
    const counts=[0,0,0]
    for(let j=0;j<Number(n);j++)rows[cell*16+j].counts.forEach((v,k)=>counts[k]+=v)
    observed.push(smooth(counts))
  }
  Object.assign(predictions,{['soft'+n]:tempered,['mismatch'+n]:mismatch,['numeric'+n]:direct,['swap'+n]:wrong,['teacher'+n]:plurality,['observed'+n]:observed})
}
// No outcome file enters any of the stages above.
const answers=load('answers.json')
const rowsOut={}
for(const [name,ps] of Object.entries(predictions)){
  assert.equal(ps.length,1152)
  let correct=0,shift=0,ties=0,loss=0
  for(const [i,p] of ps.entries()){
    assert(Math.abs(sum(p)-1)<1e-10&&p.every(x=>x>=0&&x<=1))
    const k=top(p)
    correct+=Number(k===answers[i][0])
    shift+=Number(k===answers[i][1])
    ties+=Number(p.filter(x=>x===p[k]).length>1)
    loss-=Math.log(p[answers[i][0]])
  }
  rowsOut[name]={correct,shift,ties,loss:scale(loss/ps.length)}
}
function compare(first,second){
  const gains=Array(16).fill(0)
  let changes=0,won=0,lost=0
  for(const [i,q] of queries.entries()){
    const a=top(predictions[first][i]),b=top(predictions[second][i]),y=answers[i][0]
    changes+=Number(a!==b)
    won+=Number(a===y&&b!==y)
    lost+=Number(a!==y&&b===y)
    gains[Math.floor(q.cell/18)]+=Number(a===y)-Number(b===y)
  }
  let extremes=0
  for(let mask=0;mask<65536;mask++){
    const shifted=sum(gains.map((v,i)=>mask&(1<<i)?v:-v))
    if(Math.abs(shifted)>=Math.abs(sum(gains)))extremes++
  }
  return {changes,won,lost,delta:sum(gains),pairGains:gains,pTwoSided:extremes/65536}
}
const vs={},calibrated={}
for(const name of ['bare','text','swap16','teacher16','observed16'])if(predictions[name]){
  vs[name]=compare('numeric16',name)
  calibrated[name]=compare('soft16',name)
}
calibrated.mismatch16=compare('soft16','mismatch16')
const temperatures={}
if(!validation){
  for(const t of [1,2,4,8,16,32]){
    const v=versions[16],g=open(read(v.file),v.sha256)
    let correct=0,changed=0
    for(const [i,{cell,history,key}] of queries.entries()){
      const r=g.read(Math.floor(cell/9),history,bare.out.get(key),t)
      correct+=Number(top(r.probabilities)===answers[i][0])
      changed+=Number(top(r.probabilities)!==top(r.votes))
    }
    temperatures[t]={correct,changed}
  }
}
const digest=name=>({input:name.input,output:name.sha256})
const result={n:answers.length,bank:sha(read('manifest.json')),cases:sha(read('cases.json')),answers:sha(read('answers.json')),
  bare:digest(bare),text:text&&digest(text),totalTokens,temperatures,methods:rowsOut,numeric16Vs:vs,soft16Vs:calibrated}
fs.writeFileSync(dir+'score.json',JSON.stringify(result,null,2)+'\n')
console.log('numeric handoff',rowsOut.numeric16,'bare',rowsOut.bare,'teacher',rowsOut.teacher16)
