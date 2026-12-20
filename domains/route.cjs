'use strict'
// Seal all choices before joining them to any forecast, true topic or outcome.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {restore}=require('../trust/bank.cjs')
const {sha}=require('../retrieve/infer.cjs')
const policy=require('./policy_gen.cjs')
const {load,root,logs}=require('./config.cjs')
const lines=file=>fs.readFileSync(file,'utf8').trimEnd().split('\n').map(JSON.parse)
const jobs=lines(root+'local.in')
const replies=lines(logs+'qwen.jsonl')
assert.equal(jobs.length,replies.length)
const answers=new Map()
for(const [i,[key,text]] of jobs.entries()){
  const [id,length,tokens,raw]=replies[i]
  assert.equal(key,sha(text))
  assert.equal(id,key)
  assert(policy.validResponse(length,tokens.length))
  answers.set(key,raw.trim())
}
assert.equal(answers.size,jobs.length)
const banks=load('banks64').map(s=>restore(s))
const requests=load('requests')
const keys=load('keys')
const decisions=requests.map(({world,label,rows},i)=>{
  const bank=banks[world]
  const choices={}
  for(const [arm,{id,options}] of Object.entries(keys[i])){
    const answer=answers.get(id)
    assert.notEqual(answer,undefined)
    choices[arm]=/^[ABCD]$/.test(answer)?options['ABCD'.indexOf(answer)]??null:null
  }
  // Supply every possible topic to Fari here. Only the scorer knows which is true.
  const byTopic=Object.fromEntries(rows.map(topic=>[topic,bank.choose(topic,label)?.source??null]))
  return {choices,byTopic,global:bank.choose(null,label)?.source??null,
    hybrid:byTopic[choices.topic]??null}
})
const content=JSON.stringify(decisions)+'\n'
fs.writeFileSync(root+'choices.json',content)
console.log('Sealed choices',sha(content))
