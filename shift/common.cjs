'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {sha,chat}=require('../retrieve/infer.cjs')
const forms=require('../domains/questions.json')
const topics=Object.keys(forms)
const sites='Alder Brook Cedar Dunlin Ember Field Glen Heath Iron Jasper Kelvin Lynx'.split(' ')
const ids=['s0','s1','s2','s3']
const load=k=>JSON.parse(fs.readFileSync('build/shift/'+k+'.json'))
function save(k,v){
  fs.mkdirSync('build/shift',{recursive:true})
  fs.writeFileSync('build/shift/'+k+'.json',JSON.stringify(v)+'\n')
}
function random(seed){
  return n=>{
    seed=(Math.imul(seed,1664525)+1013904223)>>>0
    return Math.floor(seed*n/2**32)
  }
}
function shuffle(a,r){
  const b=a.slice()
  for(let i=b.length-1;i>0;i--){
    const j=r(i+1)
    ;[b[i],b[j]]=[b[j],b[i]]
  }
  return b
}
function batch(name){
  const jobs=new Map()
  return {
    add(text,options){
      const prompt=chat(text),id=sha(prompt)
      jobs.set(id,prompt)
      return {id,options}
    },
    publish(){
      const input=[...jobs].sort(([a],[b])=>a<b?-1:1).map(row=>JSON.stringify(row)+'\n').join('')
      fs.writeFileSync('build/shift/'+name+'.in',input)
      console.log(name,jobs.size,sha(input))
    }
  }
}
function replies(name){
  const lines=f=>fs.readFileSync(f,'utf8').trimEnd().split('\n').map(JSON.parse)
  const input=lines('build/shift/'+name+'.in')
  const log=lines('shift/results/'+name+'.jsonl')
  assert.equal(log.length,input.length)
  const answers=new Map()
  for(const [i,[id,n,tokens,raw]] of log.entries()){
    assert.equal(input[i][0],id)
    assert.equal(sha(input[i][1]),id)
    assert(n>0&&n<=224&&tokens.length<=20)
    answers.set(id,raw.trim())
  }
  return ({id,options})=>{
    const a=answers.get(id)
    assert.notEqual(a,undefined)
    return /^[ABCD]$/.test(a)?options['ABCD'.indexOf(a)]??null:null
  }
}
module.exports={load,save,forms,topics,ids,sites,random,shuffle,batch,replies}
