'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const prompt=require('../format.cjs')
const {sha}=require('../handoff/reader.cjs')
const dir='build/compose/',results='compose/results/'
const save=(name,bytes)=>fs.writeFileSync(dir+name,bytes)
const load=name=>JSON.parse(fs.readFileSync(dir+name))
const encode=rows=>rows.map(row=>JSON.stringify(row)+'\n').join('')
const chat=s=>'<|im_start|>user\n'+s+'<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n'
const rng=seed=>n=>Math.floor((seed=seed*16807%2147483647)*n/2147483647)
const states=[0,1,2]
function shuffle(r){
  const a=states.slice()
  for(let i=2;i;i--){const j=r(i+1);[a[i],a[j]]=[a[j],a[i]]}
  return a
}
const draw=(r,k)=>r(4)?k:(k+1+r(2))%3
const cell=(block,stage,variant,input)=>((block*3+stage)*3+variant)*3+input
const top=z=>z.indexOf(Math.max(...z))
function outputs(name){
  const raw=fs.readFileSync(results+name+'.jsonl')
  const jobs=fs.readFileSync(dir+name+'.in')
  const inputs=jobs.toString().trimEnd().split('\n').map(JSON.parse)
  const rows=raw.toString().trimEnd().split('\n').map(JSON.parse)
  assert.equal(inputs.length,rows.length)
  const keys=new Set()
  for(const [i,[key,n,z]] of rows.entries()){
    assert(key===inputs[i][0]&&!keys.has(key))
    keys.add(key)
    assert(Number.isInteger(n)&&n>0&&n<=128&&Array.isArray(z)&&z.length===3&&z.every(Number.isFinite))
  }
  return {rows,input:sha(jobs),output:sha(raw)}
}
function generate(){
  const rules=rng(449153),order=rng(718321),events=rng(513599),prefix=rng(361831)
  const truth=[],orders=[],jobs=[]
  for(let b=0;b<16;b++) for(const stage of states){
    const perm=shuffle(rules),offset=shuffle(rules)
    orders.push(shuffle(order))
    for(const v of states)for(const i of states){
      const at=cell(b,stage,v,i),target=(perm[i]+offset[v])%3
      assert.equal(at,truth.length)
      truth.push(target)
      for(let j=0;j<8;j++){
        const counts=[0,0,0]
        for(let t=0;t<12;t++)counts[draw(events,target)]++
        const history=Array.from({length:6},()=> 'ABC'[prefix(3)]).join('')
        jobs.push(['t'+jobs.length,chat(prompt(history,counts,5))])
      }
    }
  }
  assert.equal(jobs.length,3456)
  fs.mkdirSync(dir,{recursive:true})
  save('teacher.in',encode(jobs))
  save('truth.json',JSON.stringify(truth))
  save('orders.json',JSON.stringify(orders))
}
if(require.main===module)generate()
module.exports={dir,results,save,load,encode,chat,rng,states,draw,cell,top,outputs}
