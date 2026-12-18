// Read-only demo. No path labels, scoring harness or GPU required.
'use strict'
const {parseArgs}=require('node:util')
const {support}=require('./search.cjs')
async function main(){
  const {values:v}=parseArgs({options:{
    root:{type:'string',default:'1'},goal:{type:'string',default:'upstream'},
    width:{type:'string',default:'12'},original:{type:'boolean'},blank:{type:'boolean'},
    fixed:{type:'boolean'},lanes:{type:'string'},late:{type:'boolean'}
  }})
  const choices=['upstream','downstream']
  const root=Number(v.root),width=Number(v.width)
  if(!Number.isInteger(root)||root<1||root>64||!choices.includes(v.goal)||
     !Number.isInteger(width)||width<1||width>12)throw Error('Use --root 1..64 --goal upstream|downstream --width 1..12')
  if(v.lanes!==undefined&&(v.blank||!/^[1-8],[1-8],[1-8]$/.test(v.lanes)))throw Error('Use --blank or --lanes 4,8,4')
  if(!require('node:fs').existsSync('build/beam/index.json'))throw Error('Run make beam once to build the index')
  const {queries,plan}=require('./run.cjs')
  const q=queries[2*(root-1)+choices.indexOf(v.goal)]
  const hints=v.blank?undefined:v.lanes?v.lanes.split(',').map(x=>Number(x)-1):q.hints
  const d=v.original?0:1
  const result=await plan(q,d,hints,{width,delayAll:v.late,backtrack:!v.fixed})
  console.log(JSON.stringify({goal:q.goal,clues:q.description[d],lanes:hints?.map(x=>x+1)??[],
    ...result,alternatives:support(result)},null,2))
}
main().catch(e=>{console.error(e.message);process.exitCode=1})
