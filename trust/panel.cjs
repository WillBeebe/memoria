'use strict'
// Generate the three disjoint splits independently of any reader decisions.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {rng}=require('../compose/design.cjs')
const get=f=>JSON.parse(fs.readFileSync('build/'+f+'.json'))
fs.mkdirSync('build/trust',{recursive:true})
const save=(file,data)=>fs.writeFileSync('build/trust/'+file+'.json',JSON.stringify(data)+'\n')
const {graph,axes}=get('beam/index')
const {cards}=get('retrieve/library')
const past=get('beam/queries'),previous=get('beam/targets')
const used=new Set(previous.flat().concat(...['targets','extra-targets','fresh-targets','last-targets'].map(n=>get('retrieve/'+n).flat())))
const address=names=>names.reduce((id,w,j)=>16*id+axes[j].indexOf(w),0)
const clues=new Map()
for(const [k,c] of cards.entries())for(const [j,ref] of c.refs.entries())
  clues.set(address(ref.names),graph[k].refs[j].description)
const shuffled=(list,r)=>{
  const a=list.slice()
  for(let i=a.length-1;i>0;i--){const j=r(i+1);[a[i],a[j]]=[a[j],a[i]]}
  return a
}
const order=shuffled(cards.map((_,i)=>i),rng(390476))
const noise=[94137,1737527,591073].map(rng)
function report(path,i){
  const r=noise[i]
  return path.map(id=>(graph[id].lane+(r(8)<[7,6,1][i]?0:1+r(7)))%8)
}
const queries=[],targets=[]
for(const id of order){
  const paths=[0,1].map(d=>{
    const next=i=>address(cards[i].refs.find(r=>r.relation.startsWith(d?'sent':'received')).names)
    return [id,next(id),next(next(id))]
  })
  const group=new Set(paths.flat())
  if(group.size!==5||[...group].some(k=>used.has(k)))continue
  for(const k of group)used.add(k)
  for(const [d,path] of paths.entries()){
    targets.push(path)
    queries.push({description:clues.get(id),goal:past[d].goal,reports:noise.map((_,i)=>report(path,i))})
  }
  if(queries.length===384)break
}
assert.equal(queries.length,384)
for(const [k,split] of ['history','tune','test'].entries()){
  save(split,queries.slice(k*128,(k+1)*128))
  save(split+'-targets',targets.slice(k*128,(k+1)*128))
}
save('previous',past.map((q,i)=>({description:q.description,goal:q.goal,reports:[q.hints,report(previous[i],1),report(previous[i],2)]})))
// Rows in the peer store are unlabelled predictions. Only the separate term
// trainer may inspect the known 24 words and their two labels.
const random=rng(720619)
const known=new Set(axes.flatMap(a=>shuffled(a,random).slice(0,8)))
const learned={},unseen={}
for(const [id,variants] of clues)for(const desc of variants)desc.forEach((clue,j)=>{
  const term=axes[j][id>>(8-4*j)&15]
  ;(known.has(term)?learned:unseen)[clue]=term
})
assert.equal(Object.keys(learned).length,48)
assert.equal(Object.keys(unseen).length,48)
save('known',learned)
save('unseen',unseen)
save('availability',Object.keys(unseen).sort())
