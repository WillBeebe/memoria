// Ask the same 8B about individual terms. Input consists of questions only.
'use strict'
const {load,save,chat,sha}=require('./infer.cjs')
const {cards,menus}=load('library')
const lexicon=Object.fromEntries(cards.flatMap(c=>c.refs.flatMap(r=>r.names.map((k,j)=>[k,r.clues[j]]))))
const revised=require('./paraphrase.json')
const jobs=[]
function ask(j,clue){
  const facet=['animal','fruit','musical instrument'][j]
  const options=menus[[0,1,17][j]].map(r=>r[0]).sort().join(', ')
  const text=chat('Choose the '+facet+' that best matches the description. Reply with just the matching name.\nOptions: '+options+'\nDescription: '+clue)
  return [sha(text),text]
}
for(const [j,k] of [0,1,17].entries()){
  for(const [word] of menus[k]){
    for(const dict of [lexicon,revised]){
      const clue=dict[word]
      if(!clue||clue.split(/\W+/).includes(word))throw Error('invalid clue')
      jobs.push(ask(j,clue))
    }
  }
}
if(require.main===module){
  require('node:fs').writeFileSync('fields.in',jobs.sort(([a],[b])=>a<b?-1:1).map(r=>JSON.stringify(r)+'\n').join(''))
}
module.exports={ask,lexicon,revised}
