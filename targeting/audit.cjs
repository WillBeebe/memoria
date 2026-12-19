// Second implementation from selected grades only. Reads no generated
// policy, training code or production scheduler. Labels enter after ranking.
'use strict'
const assert=require('node:assert/strict')
const {verification}=require('../intrinsic/audit.cjs')
const {scenario,replay}=require('../renewal/audit.cjs')
const pop=Array.from({length:256},(_,n)=>n.toString(2).split('1').length-1)
const values=require('./results/model.json').cells.map(([n,h])=>Math.floor(h*1e6/(n+64)+0.5))
function observer(method,spec,diagnose){
  const base=verification('lifelong')
  const seen=new Int32Array(32),first=new Uint8Array(32),block=new Uint8Array(32)
  const past=new Uint32Array(32),high=new Set(),known=new Set(),support=new Map()
  let live=-1,remaining=0,tries=0,visits=0,active=0
  function pick(t,bits,stamp,ready,leaders,interrupted){
    if(interrupted)live=-1
    // Every possible start is on the eight-tick grid. No bounded trial
    // can cross the next grid point, including a fallback trial.
    const gate=high.size>0&&[...support.values()].reduce((s,v)=>s+v,0)>=spec.gate
    if(gate)active++
    if(live>=0){
      visits++
      return live
    }
    if(!interrupted&&gate&&(t-160)%spec.period===0){
      let best=-1,oldest=-1,value=-1
      const pool=[]
      for(let id=0;id<32;id++){
        const d=id>>2,age=t-stamp[id]
        if(ready[d]>t||age<32||leaders[d]===id%4)continue
        pool.push(id)
        const r=100*first[id]/Math.min(seen[id],64),w=pop[bits[id]]
        const group=high.has(id)?4:known.has(d)?5:(r>=42)+(r>=50)+(r>=63)
        const gap=[64,96,128,192,384].filter(n=>age>=n).length
        const v=values[18*group+6*((w>=3)+(w>=5))+gap]
        if(oldest<0||stamp[id]<stamp[oldest])oldest=id
        if(v>value||v===value&&stamp[id]<stamp[best]){
          best=id
          value=v
        }
      }
      if(value>0&&value>=spec.minimum){
        if(diagnose)diagnose(t,pool,best,oldest,stamp)
        if(method!=='lifelong'){
          live=method==='ageControl'?oldest:best
          remaining=8
          visits++
          tries++
          return live
        }
      }
    }
    // Keep the reference trial state in sync, even when the gate flips
    // between starts. A fallback trial may have visits left.
    if(method==='lifelong'||!gate||interrupted||t%8)return base.pick(t,bits,stamp,ready,leaders,interrupted)
    return -1
  }
  function grade(id,hit,bits){
    base.grade(id,hit,bits)
    const d=id>>2
    past[id]=past[id]*2+hit
    if(++seen[id]<=64)first[id]+=hit
    block[id]+=hit
    if(seen[id]%128===0){
      if(block[id]>=116){high.add(id);known.add(d)}
      if(block[id]>=118&&!support.has(d)){
        let rival=0
        for(let j=4*d;j<4*d+4;j++)if(j!==id)
          rival=Math.max(rival,past[j].toString(2).split('1').length-1)
        support.set(d,Math.min(4,Math.max(-4,rival-22)))
      }
      block[id]=0
    }
    if(id!==live)return
    let firstPlace=4*d
    for(let j=firstPlace+1;j<4*d+4;j++)if(pop[bits[j]]>pop[bits[firstPlace]])firstPlace=j
    if(--remaining===0||!hit||id===firstPlace)live=-1
  }
  function counts(){
    const a=base.counts()
    return {tries:tries+a.tries,visits:visits+a.visits,active}
  }
  return {pick,grade,counts}
}

function diagnostic(events,roles){
  const totals={starts:0,available:0,unseenAvailable:0,picks:0,oldest:0,uniform:0,
    unseenPicks:0,unseenOldest:0,unseenUniform:0}
  // Pure measurement. Never mutate or return a proposed choice.
  function score(t,pool,best,oldest,stamp){
    const last=events.findLastIndex(e=>e.t<=t)
    const active=id=>roles[id]===3&&last>=0&&events[last].state[id>>2]
    const fresh=id=>{
      if(!active(id))return false
      const event=events.findLastIndex(e=>e.t<=t&&e.pair.includes(id>>2))
      return event>0&&t-events[event].t<128&&stamp[id]<events[event].t
    }
    const count=pool.filter(active).length,unseen=pool.filter(fresh).length
    totals.starts++
    totals.available+=Number(count>0)
    totals.unseenAvailable+=Number(unseen>0)
    totals.picks+=Number(active(best))
    totals.oldest+=Number(active(oldest))
    totals.uniform+=count/pool.length
    totals.unseenPicks+=Number(fresh(best))
    totals.unseenOldest+=Number(fresh(oldest))
    totals.unseenUniform+=unseen/pool.length
  }
  return {score,totals}
}

function delays(env,ref,log){
  const rows=[]
  for(const event of env.events.slice(1))for(const d of event.pair)if(event.state[d]){
    const slot=event.slots?.[d]??env.roles.slice(d*4,d*4+4).indexOf(3)
    const chosen=(history,k)=>(history[(event.t+k)*8+d]&3)===slot
    let dropped=true,first=128,adoption=128,visits=0
    for(let k=-32;k<0;k++)if(chosen(ref,k))dropped=false
    for(let k=0;k<128;k++){
      if(chosen(log,k)){
        first=Math.min(first,k)
        visits++
      }
      if(k>=8&&chosen(log,k-8))visits--
      if(k>=7&&visits>=5)adoption=Math.min(adoption,k)
    }
    rows.push([Number(dropped),first,adoption])
  }
  return rows
}
const methods=['alarm','lifelong','ageControl','targeted'],worlds=['silent','abrupt','gradual','stable']
function audit(seed,logs,spec){
  const env=scenario(seed),diag=diagnostic(env.events,env.roles)
  const result={ranking:diag.totals}
  for(const world of worlds){
    const ref=logs[world].alarm
    const scores=result[world]={}
    for(const method of methods){
      const log=logs[world][method]
      assert.equal(log.length,10064*8)
      assert(log.subarray(0,1280).equals(ref.subarray(0,1280)))
      const measure=world==='silent'&&method==='lifelong'?diag.score:null
      const rule=method==='alarm'?null:observer(method,spec,measure)
      const {hits,probes}=replay(env,world,method,log,new Int8Array(9904),rule)
      const counts=rule?rule.counts():{visits:0,tries:0,active:0}
      assert(counts.tries<=counts.visits&&counts.visits<=counts.tries*8&&counts.visits<=probes)
      scores[method]={hits,probes,...counts}
      if(world==='silent')scores[method].cases=delays(env,ref,log)
    }
  }
  return result
}
module.exports={audit,delays,diagnostic,methods,worlds,observer}
