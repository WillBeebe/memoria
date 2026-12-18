'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {chat,jobs,rows,queries}=require('./panel.cjs')
const {open,snapshot,sha,address}=require('./reader.cjs')
const prompt=require('../format.cjs')
const bank=require('../runtime/votes.cjs')
const {dir,results,validation}=require('./paths.cjs')
const read=name=>fs.readFileSync(dir+name)
const write=(name,data)=>fs.writeFileSync(dir+name,data)
const top=z=>z.indexOf(Math.max(...z))
function readout(name){
  const bytes=fs.readFileSync(results+name+'.jsonl')
  const ids=read(name+'.in').toString().trimEnd().split('\n').map(s=>JSON.parse(s)[0])
  const out=new Map()
  for(const line of bytes.toString().trimEnd().split('\n')){
    const [key,n,z]=JSON.parse(line)
    assert.equal(key,ids[out.size])
    assert(!out.has(key)&&n>0&&n<=128&&z.length===3&&z.every(Number.isFinite))
    out.set(key,z)
  }
  assert.equal(out.size,ids.length)
  return {out,sha256:sha(bytes),input:sha(read(name+'.in'))}
}
function publish(){
  const {out,sha256,input}=readout('teacher')
  const source=sha(input+sha256)
  const g=bank(),versions={}
  let last
  for(let n=1;n<=16;n++){
    for(let cell=0;cell<288;cell++){
      const row=rows[cell*16+n-1]
      assert.equal(address(Math.floor(cell/9),row.history),cell)
      assert.equal(g.add(cell,top(out.get(row.key)),1),1)
      assert.equal(g.support(cell),n)
    }
    if([1,2,4,8,16].includes(n)){
      const file='votes-'+n+'.json',bytes=snapshot(g,source)
      write(file,bytes)
      versions[n]={file,sha256:sha(bytes),bytes:bytes.length}
      last=open(read(file),versions[n].sha256)
    }
  }
  const texts=new Map(),keys=[]
  for(const {cell,history} of queries){
    const {votes}=last.read(Math.floor(cell/9),history,[0,0,0])
    const text=chat(prompt(history,votes).replace('historical frequencies','earlier model vote shares'))
    const id=sha(text).slice(0,16)
    assert(!texts.has(id)||texts.get(id)===text)
    texts.set(id,text)
    keys.push(id)
  }
  write('manifest.json',JSON.stringify({versions,source,sha256,input},null,2)+'\n')
  write('text.in',jobs(texts))
  write('keys.json',JSON.stringify(keys))
  console.log('Frozen teacher votes',out.size,'distinct text prompts',texts.size,'full snapshot',versions[16])
}
if(require.main===module)publish()
module.exports={readout}
