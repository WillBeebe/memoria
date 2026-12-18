'use strict'
const assert=require('node:assert/strict')
const search=require('../runtime/search.cjs')
const {load,save,chat,letters,display,model}=require('./infer.cjs')
const {menus,cards}=load('library'),requests=load('requests')
assert.equal(menus.length,273)
assert.equal(cards.length,4096)
const reader=model('find',process.argv[2]==='--run')
const tasks=['clues','names','reverse'].flatMap(mode=>requests.map(({goal,...key})=>({
  mode,goal,key,agent:search(),actions:[],path:[]
})))
const facets=['animal','fruit','musical instrument']
function order(t,options){return t.mode==='reverse'?options.slice().reverse():options}
function pick(ask,apply){
  const answers=reader.batch(tasks.map(ask))
  tasks.forEach((t,i)=>{
    const index=answers[i]
    t.actions.push(index)
    apply(t,index)
  })
}
for(let hop=0;hop<3;hop++){
  for(const [j,facet] of facets.entries()){
    const menu=t=>order(t,menus[t.agent.menu()])
    pick(t=>{
      const clues=t.key[t.mode==='names'?'names':'clues'].join(' / ')
      return [chat('Find the archive record described by these three clues:\n'+clues+
        '\nSelect the '+facet+' that matches. Answer with its option letter only.\n'+display(menu(t).map(x=>x[0]))),letters]
    },(t,index)=>assert(t.agent.select(menu(t)[index][1])>=0))
  }
  for(const t of tasks)t.path.push(t.agent.card(hop))
  if(hop===2)break
  const links=t=>order(t,cards[t.agent.card(hop)].refs)
  pick(t=>[chat(t.goal+' Which other company do you visit next? Answer with its option letter only.\n'+
    display(links(t).map(r=>'The current company '+r.relation+' this company.'))),'AB'],
    (t,index)=>{t.key=links(t)[t.agent.link(index)]})
}
save('paths',{run:reader.finish(),traces:tasks.map(({mode,actions,path})=>({mode,actions,path}))})
