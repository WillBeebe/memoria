// Offline cache of unconstrained model queries. Each lookup uses only the prompt hash.
'use strict'
const {load,save,sha,chat,display}=require('./infer.cjs')
const {ask,lexicon,revised}=require('./fields.cjs')
const assert=require('node:assert/strict')
const fs=require('node:fs')
const machine=require('../runtime/search.cjs')
const {cards,menus}=load('library')
const read=f=>fs.readFileSync(f+'.jsonl','utf8').trim().split('\n').map(JSON.parse)
const responses=new Map(read('fields').map(([id,,,text])=>[id,text]))
const links=new Map(read('branches').map(([id,,z])=>[id,z.indexOf(Math.max(...z))]))
const cleanup=s=>s.trim().toLowerCase().replace(/\.$/,'')
function lookup(j,clue){
  const [id]=ask(j,clue)
  return cleanup(responses.get(id))
}
function follow({goal,clues},catalog){
  const g=machine(),path=[],queries=[],choices=[]
  for(let j=0;j<3;j++){
    const terms=clues.map((c,index)=>lookup(index,c))
    queries.push(terms)
    for(const term of terms){
      const entry=menus[g.menu()].find(([word])=>word===term)
      if(!entry)return {path,queries,choices}
      assert(g.select(entry[1])>=0)
    }
    path.push(g.card(j))
    if(j===2)break
    const refs=catalog[path[j]]
    const prompt=chat(goal+' Which other company do you visit next? Answer with its option letter only.\n'+
      display(refs.map(r=>'The current company '+r.relation+' this company.')))
    const pick=links.get(sha(JSON.stringify([prompt,'AB'])))
    choices.push(pick)
    clues=refs[g.link(pick)].clues
  }
  return {path,queries,choices}
}
function trials(panel,dict){
  // Render each reference before searching. Identifiers and raw keys stay out of follow().
  const card=r=>({relation:r.relation,goal:r.goal,clues:r.names.map(w=>dict[w])})
  const catalog=cards.map(c=>c.refs.map(card))
  return load(panel).map(q=>follow(card(q),catalog))
}
const traces=[...trials('fresh',lexicon),...trials('last',lexicon),...trials('last',revised)]
save('resolved',traces)
const paths=traces.map(t=>t.path).concat(load('fresh-targets'),load('last-targets'))
save('field-maps',paths.map(path=>path.length===3?path.map(i=>cards[i].turn):null))
