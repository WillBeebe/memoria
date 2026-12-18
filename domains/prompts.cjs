// No event forecasts, gold domains or outcomes in this process.
'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {restore}=require('../trust/bank.cjs')
const {sha,chat}=require('../retrieve/infer.cjs')
const requests=require('../build/domains/requests.json')
const topics=Object.keys(require('./questions.json'))
const banks=Object.fromEntries([4,16,64].map(n=>[n,require('../build/domains/banks'+n+'.json').map(s=>restore(s))]))
const jobs=new Map()
const keys=requests.map(({world,question,label,rows,offset})=>{
  const record={}
  function add(arm,text,options){
    const prompt=chat(text)
    const id=sha(prompt)
    assert(!jobs.has(id)||jobs.get(id)===prompt)
    jobs.set(id,prompt)
    record[arm]={id,options}
  }
  for(const [arm,n] of Object.entries({full:64,pooled:64,rotated:64,renamed:64,four:4,sixteen:16})){
    const bank=banks[n][world]
    const labels=arm==='renamed'?label.slice(1).concat(label[0]):label
    const names=arm==='pooled'?[null]:rows
    const table=names.map(topic=>{
      const actual=arm==='rotated'?topics[(topics.indexOf(topic)+offset)%3]:topic
      const cols=labels.map((source,j)=>'ABCD'[j]+'='+bank.profile(actual,source).hits)
      return (topic??'Overall')+': '+cols.join(', ')
    }).join('\n')
    add(arm,'Which forecaster should we consult for this question?\n'+question+
      '\nPast correct predictions out of '+(arm==='pooled'?3*n:n)+' per forecaster per row:\n'+table+
      '\nChoose the forecaster with the best record for the relevant topic. Reply with one letter only: A, B, C or D.',labels)
  }
  add('topic','Which topic is this question primarily asking about?\n'+question+'\n'+
    rows.map((t,i)=>'ABC'[i]+'. '+t).join('\n')+'\nReply with one letter only: A, B or C.',rows)
  return record
})
const lines=[...jobs].sort(([a],[b])=>a<b?-1:1).map(row=>JSON.stringify(row)+'\n').join('')
fs.writeFileSync('build/domains/local.in',lines)
fs.writeFileSync('build/domains/keys.json',JSON.stringify(keys)+'\n')
console.log(jobs.size,'isolated prompts',sha(lines))
