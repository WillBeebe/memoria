'use strict'
// The private answer file stays on the scoring host.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {sha}=require('../handoff/reader.cjs')
const {rng,top}=require('../compose/design.cjs')
const vocabulary=[
  {tiger:'striped big cat',elephant:'tusked giant with a trunk',owl:'nocturnal bird that hoots',frog:'pond dweller that croaks',shark:'ocean predator with rows of teeth',penguin:'flightless bird in a tuxedo',camel:'desert animal with humps',giraffe:'very tall spotted browser with a long neck',rabbit:'long eared hopper that likes carrots',bee:'insect that makes honey',horse:'animal ridden by a jockey',dolphin:'marine mammal known for echolocation',panda:'black and white bamboo eater',spider:'eight legged web spinner',sheep:'woolly farm animal that bleats',snail:'slow mollusk with a spiral shell'},
  {apple:'fruit used to make cider',banana:'long curved yellow fruit',cherry:'small red fruit served atop a sundae',lemon:'sour yellow citrus',grape:'fruit dried into raisins',pineapple:'spiky tropical fruit with a leafy crown',peach:'fuzzy stone fruit',kiwi:'brown fuzzy fruit with green flesh',watermelon:'large green striped fruit with red flesh',blueberry:'tiny indigo fruit often in muffins',avocado:'creamy fruit used in guacamole',coconut:'hard tropical shell with white flesh and liquid',strawberry:'red heart shaped fruit with seeds outside',pear:'bell shaped orchard fruit',orange:'citrus fruit named after its color',olive:'small fruit pressed for Mediterranean cooking oil'},
  {piano:'keyboard with hammers striking strings',violin:'small bowed instrument held under the chin',trumpet:'bright brass horn with three valves',flute:'silver wind instrument held sideways',drum:'skin stretched over a cylinder and struck',guitar:'six strings with frets and a sound hole',harp:'tall triangular frame of plucked strings',accordion:'squeezed bellows with keys',harmonica:'pocket mouth organ',saxophone:'curved brass body with a single reed',trombone:'brass instrument with a long slide',cello:'bowed strings held between the knees',tuba:'lowest large brass horn',bagpipes:'Scottish wind instrument with drones and an air sack',xylophone:'wooden bars struck by mallets',banjo:'round body with strings used in bluegrass'}
]
const words=vocabulary.map(Object.keys)
for(const [j,list] of words.entries()){
  assert.equal(list.length,16)
  for(const clue of Object.values(vocabulary[j]))
    assert(!clue.toLowerCase().split(/\W+/).some(w=>list.includes(w)))
}
const source=fs.readFileSync('handoff/results/validation/teacher.jsonl')
assert.equal(sha(source),'5cda33534b6c5c18742b38bfc2681ad43de7206728af48f0f02163188e01923e')
const votes=source.toString().trim().split('\n').slice(0,4096).map((line,i)=>{
  const [id,,z]=JSON.parse(line)
  assert.equal(id,'t'+i)
  return top(z)
})
const range=n=>Array.from({length:n},(_,i)=>i)
function shuffled(a,r){
  for(let i=a.length-1;i;i--){const j=r(i+1);[a[j],a[i]]=[a[i],a[j]]}
  return a
}
const order=rng(628931),links=rng(844319),side=rng(337129)
const menus=range(273).map(i=>shuffled(range(16),order).map(value=>[words[i===0?0:i<17?1:2][value],value]))
const ids=range(4096),supply=shuffled(ids.slice(),links),receive=shuffled(ids.slice(),links)
const payloads=shuffled(ids.slice(),rng(518279))
function label(id){
  const keys=words.map((list,j)=>list[id>>(8-4*j)&15])
  return {names:keys,clues:keys.map((word,j)=>vocabulary[j][word])}
}
const cards=ids.map(i=>{
  const refs=[['received a shipment from',supply[i]],['sent a shipment to',receive[i]]]
  if(side(2))refs.reverse()
  return {refs:refs.map(([relation,id])=>({relation,...label(id)})),turn:votes[payloads[i]]}
})
const requests=[],targets=[]
for(const start of shuffled(ids.slice(),rng(78347))){
  const paths=[supply,receive].map(next=>[start,next[start],next[next[start]]])
  if(new Set(paths.flat()).size!==5)continue
  for(const [g,path] of paths.entries()){
    requests.push({...label(start),goal:g?'Trace the goods downstream toward the customer.':'Trace the goods upstream toward the producer.'})
    targets.push(path)
  }
  if(requests.length===128)break
}
assert.equal(requests.length,128)
fs.mkdirSync('build/retrieve',{recursive:true})
for(const [key,data] of Object.entries({library:{menus,cards},requests,targets})){
  const bytes=JSON.stringify(data)+'\n'
  fs.writeFileSync('build/retrieve/'+key+'.json',bytes)
  console.log(key,Buffer.byteLength(bytes),sha(bytes))
}
