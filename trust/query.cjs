'use strict'
// Inspect a recorded query without loading target addresses or score files.
const {parseArgs}=require('node:util')
const {existsSync}=require('node:fs')
const {restore}=require('./bank.cjs')
async function main(){
  const {values:v}=parseArgs({options:{
    reader:{type:'string',default:'qwen'},root:{type:'string',default:'1'},original:{type:'boolean'},
    downstream:{type:'boolean'},mode:{type:'string',default:'one'}
  }})
  if(!existsSync('build/trust/ledger.json'))throw Error('Run make trust to build the index and ledger.')
  const {read,readers,vocabulary,peer,makeReader,evidence}=require('./reader.cjs')
  const r=v.reader,m=v.mode,n=Number(v.root)
  if(!readers.includes(r)||!Number.isInteger(n)||n<1||n>64||!['alone','fixed','one','three','shared','half'].includes(m))
    throw Error('Use --reader qwen|deepseek --root 1..64 --mode alone|fixed|one|three|shared|half')
  const b=restore(read('trust/ledger'))
  const q=read('trust/test')[(n-1)*2+Number(!!v.downstream)],d=v.original?0:1
  const table=vocabulary(r,b,m,new Set(read('trust/availability')))
  const reports=evidence(b,r,m,q.reports)
  const path=await makeReader(r,table)(q,d,reports)
  console.log(JSON.stringify({reader:r,mode:m,goal:q.goal,clues:q.description[d],reports,
    peerApproved:b.prefer(r,peer(r)),path},null,2))
}
main().catch(e=>{console.error(e.message);process.exitCode=1})
