'use strict'
// Bounded best-first search. A read can be asynchronous. Rank ties use insertion
// order, so response time never supplies information to the scorer.
const assert=require('node:assert/strict')
const frontier=require('../runtime/frontier.cjs')
const SCALE=1_000_000
const empty=[-1,-1,-1]
const validLane=n=>Number.isInteger(n)&&n>=0&&n<8

// Factorized log probabilities. A best-first walk through the Cartesian product
// needs only the neighbors of its k winners. The complete table need not be read.
function candidates(scores,k=24){
  assert(scores.length===3&&Number.isInteger(k)&&k>=1&&k<=4096)
  const axes=scores.map(a=>{
    assert(a.length===16&&a.every(Number.isFinite))
    const best=Math.max(...a)
    const norm=best+Math.log(a.reduce((sum,v)=>sum+Math.exp(v-best),0))
    return a.map((v,i)=>({v:Math.round((v-norm)*SCALE),i})).sort((a,b)=>b.v-a.v||a.i-b.i)
  })
  const queue=[],seen=new Set(),result=[]
  function add(pos){
    const key=pos.join(',')
    if(seen.has(key))return
    seen.add(key)
    const terms=pos.map((p,j)=>axes[j][p])
    queue.push({pos,id:terms.reduce((n,t)=>16*n+t.i,0),cost:terms.reduce((s,t)=>s+t.v,0)})
  }
  add([0,0,0])
  while(result.length<k){
    queue.sort((a,b)=>a.cost-b.cost||b.id-a.id)
    const {pos,id,cost}=queue.pop()
    result.push({id,cost})
    for(let j=0;j<3;j++)if(pos[j]<15){
      const next=pos.slice()
      next[j]++
      add(next)
    }
  }
  return result
}

async function search({first,rank,open,next,hints=empty,reports,width=12,backtrack=true,delayAll=false,accuracy=7/8}){
  const f=frontier()
  assert(Number.isInteger(width)&&width>=1&&width<=12)
  assert(f.begin(width)===1&&hints.length===3&&hints.every(v=>v===-1||validLane(v)))
  assert(Number.isFinite(accuracy)&&accuracy>=1/8&&accuracy<1)
  const sources=reports??[{id:'default',hints,accuracy}]
  assert(Array.isArray(sources)&&sources.length<=128&&(!reports||hints===empty),'choose reports or hints')
  assert.equal(new Set(sources.map(s=>s.id)).size,sources.length,'duplicate contributor')
  const weights=sources.map(s=>{
    assert(typeof s.id==='string'&&s.id.length>0&&Array.isArray(s.hints)&&s.hints.length===3&&s.hints.every(v=>v===-1||validLane(v)))
    const p=s.accuracy, strength=s.strength??1
    assert(Number.isFinite(p)&&p>=0&&p<1&&Number.isFinite(strength)&&strength>=0&&strength<=1)
    const penalty=p<=1/8?0:Math.round(SCALE*strength*Math.log(7*p/(1-p)))
    return {hints:s.hints.slice(),penalty}
  }).filter(s=>s.penalty>0&&s.hints.some(v=>v!==-1))
  const pending=new Map(),finished=[],waves=[]
  let serial=0
  function extend(parent,key){
    const ids=new Set()
    for(const {id,cost} of rank(key)){
      assert(Number.isInteger(id)&&id>=0&&id<4096&&!ids.has(id))
      assert(Number.isSafeInteger(cost)&&cost<=0)
      ids.add(id)
      const item={seq:serial++,ids:parent.ids.concat(id),lanes:parent.lanes,prior:parent.prior+cost}
      pending.set(item.seq,item)
    }
  }
  function bound(item,depth){
    let value=item.prior
    if(depth)for(const {hints,penalty} of weights){
      value=f.bound(value,item.lanes[0]??-1,item.lanes[1]??-1,item.lanes[2]??-1,
        hints[0],depth>1?hints[1]:-1,depth>2?hints[2]:-1,penalty)
    }
    return value
  }
  function select(items,evidence,cutoff){
    f.begin(width)
    for(const item of items){
      const value=bound(item,evidence)
      if(value>=cutoff)f.offer(item.seq,value)
    }
    const batch=[]
    for(let i=0;i<width&&f.pick(i)>=0;i++)batch.push(pending.get(f.pick(i)))
    return batch
  }
  extend({ids:[],lanes:[],prior:0},first)
  let evidence=0
  for(let wave=0;wave<(backtrack?6:3);wave++){
    const eligible=wave<3?[...pending.values()].filter(p=>p.ids.length===wave+1):pending.values()
    const batch=select(eligible,evidence,finished[0]?.score??-Infinity)
    if(!batch.length)break
    const reads=await Promise.all(batch.map(item=>open(item.ids.at(-1))))
    for(const [i,item] of batch.entries()){
      pending.delete(item.seq)
      const record=reads[i]
      assert(validLane(record.lane))
      item.lanes=item.lanes.concat(record.lane)
      if(item.ids.length===3){
        item.score=bound(item,3)
        finished.push(item)
      }else extend(item,next(record))
    }
    finished.sort((a,b)=>b.score-a.score||a.seq-b.seq)
    if(wave===1&&!delayAll)evidence=1
    if(wave>=2)evidence=3
    waves.push({opened:batch.map(t=>t.ids),leader:finished[0]?.ids??null})
  }
  if(!finished.length)throw Error('no complete path')
  const [winner,runner]=finished
  // This bound only covers the retained candidate lists. It says nothing about
  // the rest of the 4096 keys or the calibration of the model.
  let unseen=-Infinity
  for(const item of pending.values())unseen=Math.max(unseen,bound(item,3))
  const gap=winner.score-Math.max(runner?.score??-Infinity,unseen)
  return {path:winner.ids,score:winner.score/SCALE,margin:Number.isFinite(gap)?gap/SCALE:null,
    unresolved:unseen>=winner.score,waves,reads:waves.reduce((n,w)=>n+w.opened.length,0),
    alternatives:finished.map(t=>({path:t.ids,score:t.score/SCALE}))}
}
// Relative support among completed paths only. This excludes pending and
// truncated branches and is not an estimate of real-world correctness.
function support(result){
  const weights=result.alternatives.map(p=>Math.exp(p.score-result.score))
  const total=weights.reduce((a,b)=>a+b,0)
  return result.alternatives.map((p,i)=>({...p,share:weights[i]/total}))
}
module.exports={search,candidates,support}
