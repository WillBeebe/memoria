'use strict'
// Run both readers with identical ordinal weights. No targets available here.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {search,candidates}=require('../beam/search.cjs')
const {sha}=require('../retrieve/infer.cjs')
const json=name=>JSON.parse(fs.readFileSync('build/'+name+'.json'))
const {graph,axes}=json('beam/index')
const queries=json('beam/queries')
const jobs=json('flash/keys')
const modes={
  single:{single:true,width:1,backtrack:false},
  first:{width:1,backtrack:false},
  blank:{receipt:'blank'},
  shifted:{receipt:'shifted'},
  twelve:{}
}
const tidy=s=>s.trim().toLowerCase().replace(/\.$/,'')
async function compare(name,extended){
  const data=fs.readFileSync('flash/results/'+name+'.jsonl','utf8')
  const rows=data.trimEnd().split('\n').map(JSON.parse)
  assert.equal(rows.length,277)
  const longer=extended&&name==='qwen'?new Map(fs.readFileSync('flash/results/extended.jsonl','utf8').trim().split('\n').map(line=>{
    const [id,,,value]=JSON.parse(line)
    return [id,value]
  })):new Map()
  const word=new Map(),direction=new Map(),routes=new Map()
  for(const [i,{id,kind,text,key}] of jobs.entries()){
    const [hash,model,,raw]=rows[i]
    const answer=longer.get(id)??raw
    assert.equal(id,hash)
    assert.equal(hash,sha(text))
    if(name==='deepseek')assert.equal(model,'tencent/deepseek/deepseek-flash')
    if(kind==='arrow'){
      const chain=extended?Array.from(answer.matchAll(/\b[123]\s*(?:->|→)\s*[PQR]\s*(?:->|→)\s*[XYZ]\s*(?:->|→)\s*[ABC]\b/g))
        .map(m=>m[0]).find(s=>s[0]===String(key[3]+1)):undefined
      const path=(chain??answer).trim().split(/\s*(?:->|→)\s*/)
      const valid=path.length===4&&path[0]===String(key[3]+1)&&
        path.slice(1).every((v,j)=>v.length===1&&['PQR','XYZ','ABC'][j].includes(v))
      routes.set(key.join(),valid?path.slice(1).map((v,j)=>['PQR','XYZ','ABC'][j].indexOf(v)):null)
    }else if(kind==='direction'){
      const head=extended?tidy(answer).match(/^[ab]\b/)?.[0]:undefined
      direction.set(key.join('|'),['a','b'].indexOf(head??tidy(answer)))
    }else{
      const words=kind==='single'?[tidy(answer)]:tidy(answer).split(',').slice(0,3).map(x=>x.trim())
      word.set(kind+'|'+key,words)
    }
  }
  assert.equal(word.size,192)
  assert.equal(direction.size,4)
  assert.equal(routes.size,81)
  const panels={},cache=new Map()
  for(const [d,label] of ['original','reworded'].entries()){
    panels[label]={}
    for(const [mode,{single,receipt,...options}] of Object.entries(modes)){
      const results=[]
      const rank=key=>{
        if(!key)return []
        const type=single?'single':'rank',id=type+'|'+key.join('|')
        if(cache.has(id))return cache.get(id)
        const values=key.map((clue,k)=>{
          const terms=word.get(type+'|'+clue)
          return axes[k].map(w=>{
            const pos=terms.indexOf(w)
            return pos<0?-1000:Math.log([16,4,1][pos])
          })
        })
        // Every valid combination costs at most 3*ln(21), far from the sentinel.
        const choices=values.some(a=>a.every(x=>x===-1000))?[]:
          candidates(values).filter(v=>v.cost> -100_000_000)
        cache.set(id,choices)
        return choices
      }
      for(const [i,q] of queries.entries()){
        const next=({refs})=>refs[direction.get(q.goal+'|'+refs[0].relation)]?.description[d]
        const hints=receipt==='blank'?undefined:queries[receipt==='shifted'?(i+2)%128:i].hints
        try{
          const r=await search({first:q.description[d],rank,open:async id=>graph[id],next,hints,...options})
          results.push({path:r.path,alternatives:r.alternatives.map(x=>x.path),reads:r.reads})
        }catch(e){
          if(e.message!=='no complete path')throw e
          results.push({path:null,alternatives:[],reads:null})
        }
      }
      panels[label][mode]=results
    }
  }
  const output={digest:sha(data),panels,routes:Object.fromEntries(routes)}
  fs.writeFileSync('build/flash/'+name+(extended?'-extended':'')+'.json',JSON.stringify(output)+'\n')
  console.log('Sealed',name,output.digest)
}
async function main(){
  for(const name of ['qwen','deepseek'])for(const extended of [false,true])await compare(name,extended)
}
main().catch(e=>{console.error(e);process.exitCode=1})
