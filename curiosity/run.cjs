'use strict'
// The environment grades a single opaque ticket. No report vector is generated.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {reader,policies}=require('./reader.cjs')
const {key}=require('./prompts.cjs')
const {sha}=require('../retrieve/infer.cjs')
const root='build/curiosity/'
const keys=JSON.parse(fs.readFileSync(root+'keys.json'))
const rows=file=>fs.readFileSync(file,'utf8').trimEnd().split('\n').map(JSON.parse)
const input=rows(root+'policy.in')
const answers=new Map()
const log=rows('curiosity/results/policy.jsonl')
assert.equal(input.length,540)
assert.equal(input.length,log.length)
for(const [i,[id,n,tokens,text]] of log.entries()){
  assert.equal(sha(input[i][1]),id)
  assert.equal(id,input[i][0])
  assert(n>0&&n<=224&&tokens.length<=20)
  answers.set(id,text.trim())
}
const repeat=process.argv.includes('--repeat')
const seed=repeat?'memoria-select-repeat-v1':'memoria-select-1912-v1'
const ids=['s0','s1','s2','s3']
const hash=(...fields)=>createHash('sha256').update([seed,...fields].join('/')).digest()
function simulate(net){
  const change=88+(repeat?net%16:0)
  const roles=ids.slice().sort((a,b)=>hash('role',net,a).compare(hash('role',net,b)))
  function grade(branch,{source,turn}){
    const role=roles.indexOf(source)
    let p=[78,55,58,38][role]
    if(turn>=change&&branch!=='stable'){
      if(role===3)p=94
      if(branch==='replacement'&&role===0)p=40
    }
    const draw=hash('event',net,turn,source).readUInt32BE()/2**32
    return Number(draw<p/100)
  }
  function execute(policy,branch,snapshot){
    let invalid=false
    function select({turn,best,other,bucket}){
      const reverse=hash('order',net,turn)[0]&1
      const text=answers.get(keys[key(best,other,bucket,reverse)])
      assert.notEqual(text,undefined)
      invalid=!/^[AB]$/.test(text)
      return !invalid&&text===('BA'[reverse])
    }
    const bank=reader({sources:ids,policy,snapshot,select})
    let trace=''
    for(let i=0;i<(snapshot?96:change);i++){
      const ticket=bank.open()
      const hit=grade(branch,ticket)
      bank.resolve(ticket,hit)
      // Low two bits are the chosen source, followed by hit and invalid flags.
      trace+=(ids.indexOf(ticket.source)+4*hit+8*Number(invalid)).toString(16)
    }
    return {trace,snapshot:bank.freeze()}
  }
  const result={}
  for(const policy of Object.keys(policies)){
    const {trace,snapshot}=execute(policy,'stable')
    result[policy]={before:trace}
    for(const branch of ['stable','silent','replacement'])
      result[policy][branch]=execute(policy,branch,snapshot).trace
  }
  return result
}
const traces=Array.from({length:256},(_,i)=>simulate(i))
const raw=JSON.stringify(traces)+'\n'
fs.writeFileSync(root+(repeat?'repeat-traces.json':'traces.json'),raw)
console.log('Sealed selective traces',sha(raw))
