'use strict'
const {load,save}=require('./infer.cjs')
const {rng}=require('../compose/design.cjs')
const {cards,menus}=load('library')
const last=process.argv.includes('--last')
const fresh=last||process.argv.includes('--fresh')
const original=load('targets').concat(fresh?load('extra-targets'):[])
if(last)original.push(...load('fresh-targets'))
const used=new Set(original.flat())
const ids=Array.from(cards.keys()),r=rng(last?512983:fresh?655313:829035)
for(let i=ids.length-1;i;i--){const j=r(i+1);[ids[i],ids[j]]=[ids[j],ids[i]]}
const fields=[0,1,17].map(j=>Object.fromEntries(menus[j]))
const address=names=>names.reduce((n,key,j)=>n*16+fields[j][key],0)
const keys=new Map(cards.flatMap(c=>c.refs.map(({names,clues})=>[address(names),{names,clues}])))
const requests=[],targets=[],prior=load('requests')
for(const i of ids){
  const paths=[0,1].map(g=>{
    const next=x=>address(cards[x].refs.find(t=>t.relation.startsWith(g?'sent':'received')).names)
    return [i,next(i),next(next(i))]
  })
  const overlap=new Set(paths.flat())
  if(overlap.size!==5||[...overlap].some(x=>used.has(x)))continue
  for(const x of overlap)used.add(x)
  paths.forEach((p,j)=>{
    targets.push(p)
    requests.push({...keys.get(i),goal:prior[j].goal})
  })
  if(targets.length===128)break
}
require('node:assert/strict').equal(targets.length,128)
const name=last?'last':fresh?'fresh':'extra'
save(name,requests)
save(name+'-targets',targets)
