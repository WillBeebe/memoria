'use strict'
// Environment setup. Only queries, the public graph and rankings go to search.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {rng}=require('../compose/design.cjs')
const read=file=>JSON.parse(fs.readFileSync('build/retrieve/'+file+'.json'))
const write=(name,data)=>fs.writeFileSync('build/beam/'+name+'.json',JSON.stringify(data)+'\n')
const {cards,menus}=read('library')
const lexicon=Object.fromEntries(cards.flatMap(c=>c.refs.flatMap(r=>r.names.map((k,j)=>[k,r.clues[j]]))))
const other=require('../retrieve/paraphrase.json')
const axes=[0,1,17].map(i=>menus[i].slice().sort((a,b)=>a[1]-b[1]).map(x=>x[0]))
const address=key=>key.reduce((n,w,j)=>16*n+axes[j].indexOf(w),0)
const describe=names=>[lexicon,other].map(dict=>names.map(k=>dict[k]))
const keys=axes[0].flatMap(a=>axes[1].flatMap(b=>axes[2].map(c=>[a,b,c])))
const lane=rng(1480261),noise=rng(1073337),select=rng(927119)
const graph=cards.map(c=>({lane:lane(8),refs:c.refs.map(r=>({relation:r.relation,description:describe(r.names)}))}))
const used=new Set(['targets','extra-targets','fresh-targets','last-targets'].flatMap(n=>read(n).flat()))
const order=keys.map((_,i)=>i)
for(let i=4095;i>0;i--){const j=select(i+1);[order[j],order[i]]=[order[i],order[j]]}
const queries=[],targets=[]
const goals=read('requests').slice(0,2).map(q=>q.goal)
for(const id of order){
  const paths=goals.map((_,d)=>{
    const next=i=>address(cards[i].refs.find(r=>r.relation.startsWith(d?'sent':'received')).names)
    return [id,next(id),next(next(id))]
  })
  const union=new Set(paths.flat())
  if(union.size!==5||[...union].some(k=>used.has(k)))continue
  for(const k of union)used.add(k)
  for(const [d,path] of paths.entries()){
    const hints=path.map(k=>(graph[k].lane+(noise(8)?0:1+noise(7)))%8)
    targets.push(path)
    queries.push({description:describe(keys[id]),goal:goals[d],hints})
  }
  if(queries.length===128)break
}
assert.equal(targets.length,128)
write('index',{graph,axes})
write('queries',queries)
write('targets',targets)
