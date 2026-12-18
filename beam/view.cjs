// Render a self-contained replay without client-side scripts or remote resources.
'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {execFileSync}=require('node:child_process')
const {support}=require('./search.cjs')
const read=f=>fs.readFileSync(f,'utf8')
const dir='build/beam/'
const load=f=>JSON.parse(read(dir+f+'.json'))
const {axes,graph}=load('index'),queries=load('queries'),targets=load('targets')
const group=load('search').reworded,summary=load('summary').reworded
const name=id=>axes.map((a,j)=>a[(id>>(8-4*j))&15]).join(' · ')
const equal=(a,b)=>a.every((x,i)=>x===b[i])
const ids=path=>path.map(i=>'#'+i).join(' → ')
const escaped=s=>s.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;')
let correct=0,recovered=0,rollbacks=0
const blocks=queries.map((q,i)=>{
  const target=targets[i],result=group.twelve[i],greedy=group.greedy[i],short=group.three[i]
  const hit=equal(result.path,target),gain=hit&&!equal(greedy.path,target)
  const comeback=equal(short.path,target)&&!equal(short.waves[2].leader,target)
  correct+=+hit
  recovered+=+gain
  rollbacks+=+comeback
  const rows=support(result)
  assert.equal(rows.length,12)
  assert.deepEqual(rows[0].path,result.path)
  const body=rows.map(({path,share},j)=>{
    const cells=path.map((id,k)=>{
      const lane=graph[id].lane
      return '<span>'+escaped(name(id))+'<em class="'+(lane===q.hints[k]?'b':'a')+'">#'+id+' · lane '+(lane+1)+(lane===q.hints[k]?' ✓':' ×')+'</em></span>'
    })
    return '<div class="path'+(j===0?' chosen':'')+'">'+cells.join('')+'<small>'+(j===0?'Selected · ':'')+(share<0.0005?'&lt;0.1':(share*100).toFixed(1))+'%'+(equal(path,target)?'<em class="b">Correct path</em>':'')+'</small></div>'
  })
  const badge=gain?'Recovered':hit?'Both correct':'Missed'
  const label=String(1+(i>>1)).padStart(2,'0')+' &nbsp; '+(i%2?'Downstream':'Upstream')
  const extra=comeback?'<p class="c">With three paths, the first choice was '+ids(short.waves[2].leader)+'. Reopening saved branches recovered '+ids(short.path)+' in '+short.waves.length+' rounds.</p>':''
  return {gain,comeback,html:'<details class="'+(gain?'gain':'same')+'"><summary>'+label+' &nbsp; · &nbsp; '+escaped(name(target[0]))+' &nbsp; <span class="'+(hit?'b':'a')+'">'+badge+'</span></summary><p>'+escaped(q.description[1].join(' / '))+'</p><div class="plan">One path &nbsp; '+ids(greedy.path)+'<br>With receipts &nbsp; '+ids(result.path)+'<br>Intended &nbsp; '+ids(target)+'<br>Reported lanes &nbsp; '+q.hints.map(x=>x+1).join(' → ')+'</div>'+extra+body.join('')+'</details>'}
})
assert.deepEqual([correct,recovered,rollbacks],[summary.twelve.exact,summary.twelve.rescued,summary.three.reopenHelp])
const first=blocks.find(x=>x.gain&&x.comeback)||blocks.find(x=>x.gain)
const list=[first,...blocks.filter(x=>x!==first)].map(x=>x===first?x.html.replace('<details ','<details open '):x.html)
const metrics=[['greedy','One path'],['blank','Twelve alone'],['twelve','With receipts']].map(([k,label])=>'<div class="card"><b class="b">'+summary[k].exact+'/128</b><small>'+label+'</small></div>').join('')
fs.writeFileSync(dir+'skin.fari',read('theme.fari').replace(/end\s*$/,'')+read('beam/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',dir+'skin.fari'],{encoding:'utf8'})
const html='<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Twelve paths</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA &nbsp; / &nbsp; SEARCH</div><small>4,096 cards · Qwen3 8B</small></header><h1>Which path survives?</h1><p>Compare twelve contenders for each search. The reader follows three records through a shipment network. A simulated receipt reports a lane at each stop. A mismatch reduces support for that path.</p><div class="metrics">'+metrics+'</div><p>These are the reworded queries. Each row shows one path, with the selected path first. Amber marks a lane mismatch. Percentages show relative support within the twelve finalists. They are uncalibrated.</p><input type="checkbox" id="reroute"> <label for="reroute">Only show the '+recovered+' searches recovered from a wrong first choice</label><div class="cases">'+list.join('')+'</div></main></html>'
fs.writeFileSync('build/Twelve.html',html)
console.log('Verified',blocks.length*12,'finalists and',rollbacks,'three-path recoveries.')
