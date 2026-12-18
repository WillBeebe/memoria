'use strict'
const {load,save,chat,model}=require('./infer.cjs')
const reader=model('reason',process.argv[2]==='--run')
const labels=['123','PQR','XYZ','ABC']
// Match display order across methods for a given query. Independent of cards and votes.
const permutations=[[0,1,2],[0,2,1],[1,0,2],[1,2,0],[2,0,1],[2,1,0]]
const rows=load('turns').flatMap((turns,i)=>{
  const layout=(i%128*89+19)%216
  const order=[0,1,2].map(j=>permutations[Math.floor(layout/6**j)%6])
  const lines=turns.map((turn,j)=>'Stage '+(j+1)+': '+order[j].map(i=>
    labels[j][i]+' -> '+labels[j+1][(i+turn)%3]).join(', '))
  return [0,1,2].map(start=>{
    const x=labels[0][start]
    const prompt=chat('Follow the maps in stage number order.\n'+lines.join('\n')+
      '\nStart at '+x+'. Complete the route. Separate the symbols with arrows.')+x+' -> '
    return {prompt,states:[]}
  })
})
for(const alphabet of labels.slice(1)){
  const choices=reader.batch(rows.map(r=>[r.prompt,alphabet]))
  rows.forEach((r,i)=>{
    r.states.push(choices[i])
    r.prompt+=alphabet[choices[i]]+' -> '
  })
}
save('answers',{run:reader.finish(),states:rows.map(r=>r.states)})
