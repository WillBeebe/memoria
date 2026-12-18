// Produce resolved observations and unlabeled requests in separate files.
// Roles, current forecasts and outcomes stay with the scorer.
'use strict'
const fs=require('node:fs')
const {root,forms,confirm}=require('./config.cjs')
const topics=Object.keys(forms)
const sites=(confirm?'Alder Brook Clark Drift Flint Green Hope Knoll Moon Ridge Spring Vale':'Ash Bay Birch Cove Elm Fern Glen Hill Isle Lake Moss Oak').split(' ')
const ids=['s0','s1','s2','s3']
function rng(seed){
  return n=>{
    seed=(Math.imul(1664525,seed)+1013904223)>>>0
    return Math.floor(seed*n/2**32)
  }
}
function shuffle(list,r){
  const a=list.slice()
  for(let i=a.length-1;i>0;i--){
    const j=r(i+1)
    ;[a[i],a[j]]=[a[j],a[i]]
  }
  return a
}
const past=rng(confirm?901753:620481),future=rng(confirm?370453:807293),layout=rng(confirm?211793:91547)
const history=[],requests=[],held=[]
for(const [world,site] of sites.entries()){
  // Rotate a fresh random assignment in blocks of four balanced networks.
  if(world%4===0)ids.splice(0,4,...shuffle(ids,past))
  const roles=ids.slice()
  ids.push(ids.shift())
  function event(d,r){
    const outcome=r(2)
    const reports={}
    for(const id of roles.slice().sort()){
      const p=roles[d]===id?92:roles[3]===id?74:54
      reports[id]=r(100)<p?outcome:1-outcome
    }
    return {reports,outcome}
  }
  history.push(Object.fromEntries(topics.map((t,d)=>[t,Array.from({length:64},()=>event(d,past))])))
  for(const [d,topic] of topics.entries()){
    const order=shuffle(['s0','s1','s2','s3'],layout)
    const shifts=shuffle([0,1,2,3,0,1,2,3],layout)
    for(const [i,form] of forms[topic].entries()){
      const label=order.map((_,j)=>order[(j+shifts[i])%4])
      requests.push({world,question:form.replace('{site}',site),label,rows:shuffle(topics,layout),offset:1+layout(2)})
      held.push({topic,specialist:roles[d],generalist:roles[3],...event(d,future)})
    }
  }
}
fs.mkdirSync(root,{recursive:true})
for(const [k,v] of Object.entries({history,requests,held}))
  fs.writeFileSync(root+k+'.json',JSON.stringify(v)+'\n')
