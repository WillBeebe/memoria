'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {validation,dir}=require('./paths.cjs')
const prompt=require('../format.cjs')
const rand=s=>n=>Math.floor(((s=s*16807%2147483647)/2147483647)*n)
const shuffle=(a,r)=>{
  for(let i=a.length-1;i;i--){const j=r(i+1);[a[i],a[j]]=[a[j],a[i]]}
  return a
}
const split=rand(817321)
const [rules,draws,test]=(validation?[613021,290731,52213]:[453313,943057,372707]).map(rand)
const sample=(k,r)=>r(4)?k:(k+1+r(2))%3
const pool=Array.from({length:9},(_,i)=>shuffle(Array.from({length:81},(_,j)=>
  (j*9+i).toString(3).padStart(6,'0').replace(/[012]/g,c=>'ABC'[c])),split))
const chat=s=>'<|im_start|>user\n'+s+'<|im_end|>\n<|im_start|>assistant\n<think>\n\n</think>\n\n'
const authorsRng=validation?rand(562783):split
const rows=[],queries=[],answers=[],train=new Map(),bare=new Map()
for(let room=0;room<32;room++) for(let suffix=0;suffix<9;suffix++){
  const cell=room*9+suffix, mode=rules(3)
  const authors=shuffle(pool[suffix].slice(32),authorsRng).slice(0,16)
  for(const history of authors){
    const counts=[0,0,0]
    for(let k=0;k<12;k++) counts[sample(mode,draws)]++
    const key='t'+rows.length
    train.set(key,chat(prompt(history,counts,5)))
    rows.push({key,cell,history,counts})
  }
  for(let j=0;j<4;j++){
    const history=pool[suffix][(4*Math.floor(room/2)+j)%32],key='b'+history
    bare.set(key,chat('Last six: '+[...history].join(' ')+'. Which symbol has the highest probability of occurring next? Answer with one letter only: A, B or C.'))
    queries.push({cell,history,key})
    answers.push([sample(mode,test),sample((mode+1)%3,test)])
  }
}
const seen=new Set(rows.map(x=>x.history))
assert(queries.every(x=>!seen.has(x.history)))
assert.equal(rows.length,4608)
assert.equal(queries.length,1152)
assert.equal(bare.size,288)
function jobs(entries){
  return [...entries].map(([id,text])=>JSON.stringify([id,text])).join('\n')+'\n'
}
if(require.main===module){
  fs.mkdirSync(dir,{recursive:true})
  for(const [file,text] of Object.entries({'teacher.in':jobs(train),'bare.in':jobs(bare),
    'cases.json':JSON.stringify({rows,queries}),'answers.json':JSON.stringify(answers)}))
    fs.writeFileSync(dir+file,text)
}
module.exports={chat,jobs,rows,queries}
