'use strict'
// Offline, native HTML disclosures. All model text is escaped.
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const assert=require('node:assert/strict')
const root='build/retrieve/'
const get=file=>fs.readFileSync(file,'utf8')
const read=file=>JSON.parse(get(root+file+'.json'))
const {cards,menus}=read('library')
const targets=read('last-targets'),traces=read('resolved'),{states}=read('field-final')
const scores=read('field-score')
const revised=require('./paraphrase.json')
const lexicon=Object.fromEntries(cards.flatMap(c=>c.refs.flatMap(r=>r.names.map((k,j)=>[k,r.clues[j]]))))
const esc=s=>s.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;')
const axes=[0,1,17].map(k=>menus[k].slice().sort((a,b)=>a[1]-b[1]).map(r=>r[0]))
const terms=id=>axes.map((row,j)=>row[(id>>(8-4*j))&15])
const name=id=>terms(id).join(' · ')
const hit=[0,0],joint=[0,0]
function compare(i,arm){
  const idx=(arm+1)*128+i
  const q=traces[idx],reference=targets[i]
  const ok=q.path.every((id,j)=>id===reference[j])&&q.path.length===3
  hit[arm]+=Number(ok)
  const tiles=q.queries.map((words,j)=>{
    const want=j?cards[q.path[j-1]].refs[q.choices[j-1]].names:terms(reference[0])
    const clue=want.map(w=>(arm?revised:lexicon)[w]).join(' / ')
    const given=words.map((word,d)=>'<span class="'+(word===want[d]?'b':'a')+'">'+esc(word)+'</span>').join(' · ')
    return '<div class="card"><small>0'+(j+1)+' &nbsp; / &nbsp; '+(reference[j]===q.path[j]?'On route':'Off route')+'</small><strong>'+given+'</strong><small>'+esc(clue)+'</small></div>'
  })
  const outputs=[0,1,2].map(s=>{
    let x=s
    const a=states[3*idx+s]
    const correct=reference.map(id=>x=(x+cards[id].turn)%3)
    const all=a&&a.every((v,j)=>v===correct[j])
    if(all&&ok)joint[arm]++
    const show=seq=>seq?[s+1,...seq.map((v,j)=>['PQR','XYZ','ABC'][j][v])].join(' → '):'No result'
    return '<span class="'+(all&&ok?'b':'a')+'">'+show(a)+'</span>'
  })
  return {ok,html:'<article><b>'+(arm?'Reworded':'Original')+'</b> &nbsp; <small>'+(ok?'All records found':'Missed a record')+'</small><div class="chain">'+tiles.join('')+'</div><div class="trail">'+outputs.join('')+'</div></article>'}
}
let first=true
const cases=targets.map((path,i)=>{
  const a=compare(i,0),b=compare(i,1)
  const opened=first&&!a.ok&&b.ok
  if(opened)first=false
  const label=a.ok===b.ok?(b.ok?'Both found it':'Both missed'):(b.ok?'Reworded only':'Original only')
  return '<details class="'+(a.ok===b.ok?'same':'changed')+'"'+(opened?' open':'')+'><summary><span class="'+(a.ok===b.ok?'c':'b')+'">'+label+'</span>'+String(1+(i>>1)).padStart(2,'0')+' · '+(i%2?'Downstream':'Upstream')+' · '+name(path[0])+'</summary><small>Intended records &nbsp; '+path.map(name).join(' &nbsp; → &nbsp; ')+'</small>'+a.html+b.html+'</details>'
})
assert.deepEqual(hit,[scores.last.exact,scores.reworded.exact])
assert.deepEqual(joint,[scores.last.joint,scores.reworded.joint])
fs.writeFileSync(root+'skin.fari',get('theme.fari').replace(/end\s*$/,'')+get('retrieve/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',root+'skin.fari'],{encoding:'utf8'})
const metrics=[[hit[0]+'/128','Original paths'],[hit[1]+'/128','Reworded paths'],[joint[1]+'/384','Reworded paths and states']].map(([v,caption])=>'<div class="card"><b class="b">'+v+'</b><small>'+caption+'</small></div>').join('')
fs.writeFileSync('build/Retrieve.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Retrieval</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA &nbsp; / &nbsp; RETRIEVAL</div><small>Qwen3 8B · 4,096 cards</small></header><h1>Can it find the right three?</h1><p>Replay both directions from 64 starting cards. The reader names an animal, a fruit and an instrument to open each card. A wrong word changes which clues it sees next.</p><div class="metrics">'+metrics+'</div><p>Expand a search to compare the two phrasings. Amber words missed the current clue. The three chains below each row show what the model predicted from starts 1, 2 and 3. Green chains require every card and state to be correct.</p><input type="checkbox" id="changed"> <label for="changed">Only show searches where rewording changed retrieval success</label><div class="cases">'+cases.join('')+'</div></main></html>')
console.log('Verified 128 paired retrieval displays and 768 state traces.')
