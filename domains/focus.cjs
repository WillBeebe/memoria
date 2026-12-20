// Exploratory second pass. Keep just the row identified by Qwen itself.
'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {sha}=require('../retrieve/infer.cjs')
const {restore}=require('../trust/bank.cjs')
const policy=require('./policy_gen.cjs')
const {root,load}=require('./config.cjs')
const prior=load('choices'),keys=load('keys'),requests=load('requests')
const prompts=new Map(fs.readFileSync(root+'local.in','utf8').trim().split('\n').map(JSON.parse))
const banks=[policy.focusWindow(false),policy.focusWindow(true)].map(n=>load('banks'+n).map(s=>restore(s)))
const jobs=new Map()
const index=prior.map(({choices:{topic}},i)=>{
  const {world,rows,label}=requests[i]
  assert(rows.includes(topic))
  const [four,sixteen]=banks.map(b=>b[world].choose(topic,label).source)
  const result={four,sixteen}
  for(const arm of ['full','renamed']){
    const {id,options}=keys[i][arm]
    const lines=prompts.get(id).split('\n')
    const keep=lines.filter(line=>!rows.some(t=>t!==topic&&line.startsWith(t+': ')))
    assert.equal(keep.length,lines.length-2)
    const question=keep.join('\n')
    const key=sha(question)
    jobs.set(key,question)
    result[arm]={key,options}
  }
  return result
})
const text=[...jobs].sort(([a],[b])=>a<b?-1:1).map(t=>JSON.stringify(t)+'\n').join('')
fs.writeFileSync(root+'focus.in',text)
fs.writeFileSync(root+'focus-keys.json',JSON.stringify(index)+'\n')
console.log(jobs.size,'single row prompts',sha(text))
