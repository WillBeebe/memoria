// Inspect the evidence available just before a recorded decision.
'use strict'
const {parseArgs}=require('node:util')
const {adaptive}=require('./bank.cjs')
const {load,topics,ids}=require('./common.cjs')
const {values:v}=parseArgs({options:{network:{type:'string',default:'1'},
  topic:{type:'string',default:'Weather'},phase:{type:'string',default:'rotate'},
  elapsed:{type:'string',default:'8'}}})
function main(){
  const i=Number(v.network)-1,d=topics.indexOf(v.topic),t=Number(v.elapsed)
  if(!Number.isInteger(i)||i<0||i>=12||d<0||!Number.isInteger(t)||t<0||t>=24||
    !['rotate','fail','recover','stable'].includes(v.phase))
    throw Error('Use --network 1..12 --topic Weather|Equipment|Delivery --elapsed 0..23 --phase stable|rotate|fail|recover')
  const {topic}=load('requests')[i][v.phase][t][d]
  const choices=load('selections')[i][v.phase][t][d]
  const b=adaptive(load('start')[i])
  const grades=load('grades')[i]
  const prefix=grades.before.concat(v.phase==='recover'?grades.fail:[],grades[v.phase].slice(0,t))
  for(const [j,tick] of prefix.entries()){
    for(const [n,key] of topics.entries())for(const [k,s] of ids.entries())b.record(key,s,64+j,tick[n][k])
  }
  const evidence=topic?ids.map(s=>({source:s,recent:b.profile(topic,s,16).hits,
    lifetime:b.profile(topic,s,'all').hits})):[]
  console.log(JSON.stringify({phase:v.phase,elapsed:t,question:load('layout')[i][d].questions[t%8].q,
    inferredTopic:topic,recentEvents:16,totalEvents:64+prefix.length,evidence,
    qwenRecent:choices.window,qwenLifetime:choices.lifetime,guard:choices.guard,
    freshLookup:topic?b.choose(topic,ids,16).source:null},null,2))
}
try{main()}catch(e){console.error(e.code==='ENOENT'?'Run make shift first':e.message);process.exitCode=1}
