// Replay a cold source decision without any gold labels or current votes.
'use strict'
const {parseArgs}=require('node:util')
const {load}=require('./config.cjs')
const {restore}=require('../trust/bank.cjs')
const {values:v}=parseArgs({options:{confirm:{type:'boolean'},case:{type:'string',default:'1'},
  depth:{type:'string',default:'64'}}})
function main(){
  const n=Number(v.case)-1
  if(!Number.isInteger(n)||n<0||n>=288||!['4','16','64'].includes(v.depth))
    throw Error('Use --case 1..288 and --depth 4|16|64')
  const {world,question,label}=load('requests')[n]
  const {choices}=load('choices')[n]
  const bank=restore(load('banks'+v.depth)[world])
  const topic=choices.topic
  const source=topic?bank.choose(topic,label):null
  const output={question,topic,observationsPerSourceAndTopic:Number(v.depth),
    records:topic?label.map(s=>bank.profile(topic,s)):[],
    selected:source?.source??null,pooled:bank.choose(null,label)?.source??null}
  if(v.depth==='64'){
    output.qwenWholeTable=choices.full
    output.qwenSelectedRow=load('focused')[n].full
  }
  console.log(JSON.stringify(output,null,2))
}
try{main()}catch(e){console.error(e.code==='ENOENT'?'Run make domains first':e.message);process.exitCode=1}
