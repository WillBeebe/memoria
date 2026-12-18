'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {sha,chat,display}=require('../retrieve/infer.cjs')
const questions=[]
function put(kind,key,text){
  const id=sha(text)
  questions.push({kind,key,text,id})
}
for(const line of fs.readFileSync('build/beam/fields.in','utf8').trim().split('\n')){
  const [,full]=JSON.parse(line)
  const text=full.split('<|im_start|>user\n')[1].split('<|im_end|>')[0]
  assert.equal(chat(text),full)
  const clue=text.split('Description: ')[1]
  put('single',clue,text)
  put('rank',clue,text.replace('Reply with just the matching name.',
    'Rank the three most likely options, best first. Reply with just three distinct names separated by commas.'))
}
const queries=JSON.parse(fs.readFileSync('build/beam/queries.json'))
for(const {goal} of queries.slice(0,2)){
  for(const first of [0,1]){
    const links=['received a shipment from','sent a shipment to']
    if(first)links.reverse()
    put('direction',[goal,links[0]],goal+' Which other company do you visit next? Answer with its option letter only.\n'+
      display(links.map(s=>'The current company '+s+' this company.')))
  }
}
const labels=['123','PQR','XYZ','ABC']
for(let k=0;k<27;k++){
  const turns=[k%3,Math.floor(k/3)%3,Math.floor(k/9)]
  const lines=[[1,2,0],[0,2,1],[2,0,1]].map((order,j)=>'Stage '+(j+1)+': '+
    order.map(i=>labels[j][i]+' -> '+labels[j+1][(i+turns[j])%3]).join(', '))
  for(let s=0;s<3;s++){
    put('arrow',[...turns,s],'Follow the maps in stage number order.\n'+lines.join('\n')+
      '\nStart at '+(s+1)+'. Reply with just the complete four-symbol route including the start. Separate the symbols with ->.')
  }
}
assert.equal(new Set(questions.map(q=>q.id)).size,277)
questions.sort((a,b)=>a.id<b.id?-1:1)
fs.mkdirSync('build/flash',{recursive:true})
for(const [name,rows] of Object.entries({plain:questions.map(q=>[q.id,q.text]),local:questions.map(q=>[q.id,chat(q.text)])})){
  fs.writeFileSync('build/flash/'+name+'.in',rows.map(r=>JSON.stringify(r)+'\n').join(''))
}
fs.writeFileSync('build/flash/keys.json',JSON.stringify(questions)+'\n')
