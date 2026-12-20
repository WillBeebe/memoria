'use strict'
// Blind search adapter. No target IDs or labels are inputs to this module.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {promote}=require('./bank.cjs')
const policy=require('./policy_gen.cjs')
const {search,candidates}=require('../beam/search.cjs')
const read=name=>JSON.parse(fs.readFileSync('build/'+name+'.json'))
const save=(name,x)=>fs.writeFileSync('build/trust/'+name+'.json',JSON.stringify(x)+'\n')
const {graph,axes}=read('beam/index')
const jobs=read('flash/keys')
const readers=['qwen','deepseek'],sources=['north','west','east']
const levels=[0,.25,.5,1],labels=['original','reworded']
const peer=name=>readers.find(x=>x!==name)
function load(name){
  const rows=fs.readFileSync('flash/results/'+name+'.jsonl','utf8').trim().split('\n').map(JSON.parse)
  const terms=new Map(),links=new Map()
  for(const [i,{kind,key,id}] of jobs.entries()){
    const [hash,,,raw]=rows[i]
    assert.equal(hash,id)
    const answer=raw.trim().toLowerCase().replace(/\.$/,'')
    if(kind==='rank')terms.set(key,answer.split(',').slice(0,3).map(s=>s.trim()))
    if(kind==='direction')links.set(key.join('|'),['a','b'].indexOf(answer.match(/^[ab]\b/)?.[0]??answer))
  }
  assert.equal(terms.size,96)
  assert.equal(links.size,4)
  return {terms,links}
}
const answers=Object.fromEntries(readers.map(r=>[r,load(r)]))
const consultMode={alone:policy.Alone,unconditional:policy.Unconditional,half:policy.Half,shared:policy.Shared}
function vocabulary(reader,bank,mode,available){
  const other=peer(reader)
  const allow=bank.prefer(reader,other)
  const modeVal=consultMode[mode]
  const table=new Map()
  for(const [cue,own] of answers[reader].terms){
    const vote=answers[other].terms.get(cue)[0]
    table.set(cue,policy.consultPeer(modeVal,allow,available.has(cue))?promote(own,vote):own)
  }
  return table
}
function makeReader(reader,terms){
  const cache=new Map()
  function rank(key){
    const id=JSON.stringify(key)
    if(cache.has(id))return cache.get(id)
    const scores=key.map((cue,k)=>axes[k].map(w=>{
      const pos=terms.get(cue).indexOf(w)
      return pos<0?-1000:Math.log([16,4,1][pos])
    }))
    const choices=candidates(scores).filter(v=>v.cost> -100_000_000)
    cache.set(id,choices)
    return choices
  }
  return async (q,d,reports)=>{
    const next=({refs})=>refs[answers[reader].links.get(q.goal+'|'+refs[0].relation)].description[d]
    return (await search({first:q.description[d],rank,open:async id=>graph[id],next,reports})).path
  }
}
function evidence(bank,reader,mode,values,override){
  if(mode==='fixed')return [{id:sources[0],hints:values[0],accuracy:7/8}]
  if(mode==='uniform')return sources.map((id,i)=>({id,hints:values[i],accuracy:7/8}))
  // Post-hoc diagnostic arms hold one part of the frozen rule constant.
  const diagnostic=/^(sourceOnly|readerOnly)(One|Three)$/.exec(mode)
  if(!diagnostic&&!['one','three','reversed'].includes(mode))return []
  const group=diagnostic?diagnostic[2].toLowerCase():mode==='one'?'one':'three'
  const observations=sources.slice(0,group==='one'?1:3).map((id,i)=>({id,hints:values[i]}))
  const reports=bank.reports(reader,group,observations)
  if(mode==='reversed')reports.forEach((s,i)=>{s.accuracy=bank.lane(sources[2-i])})
  if(diagnostic?.[1]==='sourceOnly')for(const s of reports)s.strength=1
  if(diagnostic?.[1]==='readerOnly')for(const s of reports)s.accuracy=7/8
  if(override!==undefined)for(const s of reports)s.strength=override
  return reports
}
module.exports={read,save,graph,readers,sources,levels,labels,peer,answers,vocabulary,makeReader,evidence}
