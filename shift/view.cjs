'use strict'
// Offline dashboard with native phase selection and Fari styles.
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const {load}=require('./common.cjs')
const file='build/shift/skin.fari'
const read=name=>fs.readFileSync(name,'utf8')
fs.writeFileSync(file,read('theme.fari').replace(/end\s*$/,'')+read('shift/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const {phases}=load('score')
const labels={window:'Qwen · 16',lifetime:'Qwen · all',guard:'Guard · 8',w4:'Fari · 4',w8:'Fari · 8',w16:'Fari · 16',
  w32:'Fari · 32',frozen:'Frozen',all:'Fari · all',supplied:'Given topic'}
const colors={window:['b','#85e4d3'],lifetime:['c','#ccafff'],guard:['a','#ffcc79']}
const row=(name,values,style='')=>'<div class="score '+style+'"><span>'+name+'</span>'+values.map(x=>'<b>'+x+'</b>').join('')+'</div>'
function chart(results){
  const x=t=>65+t*27,y=n=>210-5.5*n
  const key=Object.keys(colors).map(k=>'<strong class="'+colors[k][0]+'">● '+labels[k]+'</strong>').join('')
  const grid=[0,9,18,27,36].map(n=>'<path d="M65 '+y(n)+'h621" stroke="#ffffff23"/><text x="50" y="'+(y(n)+6)+'" text-anchor="end">'+n+'</text>').join('')
  const tick=[0,4,8,12,16,20,23].map(t=>'<text x="'+x(t)+'" y="240" text-anchor="middle">'+t+'</text>').join('')
  const lines=Object.keys(colors).reverse().map(k=>{
    const values=results[k].bestAt
    return '<polyline fill="none" stroke="'+colors[k][1]+'" stroke-width="4" points="'+
      values.map((n,i)=>x(i)+','+y(n)).join(' ')+'"/>'+values.map((n,i)=>
        '<circle fill="'+colors[k][1]+'" cx="'+x(i)+'" cy="'+y(n)+'" r="4"><title>'+labels[k]+' · '+i+' resolved · '+n+'/36 correct sources</title></circle>').join('')
  }).join('')
  return '<div class="key">'+key+'</div><svg viewBox="0 0 710 255" role="img" aria-label="Streams choosing the best source by resolved outcomes" fill="#bec8cd" font-size="20">'+grid+tick+lines+'</svg>'
}
const info={
  rotate:['Specialties rotate','A different contributor becomes the 92% specialist. The old one falls to 54%.'],
  fail:['Specialists become unreliable','The experts drop from 92% to 20%. The 74% generalist is now the best source.'],
  recover:['Specialists recover','After 24 events at 20%, the original experts return to 92%. Their recent failures remain in memory.']
}
function phase(k){
  const results=phases[k]
  const scores=Object.entries(labels).map(([key,label])=>{
    const r=results[key]
    return row(label,[r.delay.median??'—',r.delay.reached+'/36',r.correct+'/864'],colors[key]?.[0])
  }).join('')
  const kept=Object.entries(labels).map(([key,title])=>{
    const r=results[key]
    return row(title,[r.delay.reached,r.lostAgain,r.finalThree],colors[key]?.[0])
  }).join('')
  return '<section class="phase '+k+'"><div class="card"><h2>'+info[k][0]+'</h2><p>'+info[k][1]+'</p>'+
    chart(results)+'<p>Vertical axis · streams choosing the best source, out of 36<br>Horizontal axis · outcomes resolved since the change</p>'+
    row('Method',['Median lag','Reached','Forecasts'])+scores+
    '<p>Lag counts resolved outcomes by the third consecutive choice of the best source. A dash means fewer than half reached it. The final column counts correct forecasts over 24 decisions per stream.</p></div>'+
    '<details><summary>Did the change last?</summary><p>All counts are streams out of 36. Reached means three correct source choices in a row. Left counts streams that later picked a different source at least once. Final three counts streams that ended with three correct choices.</p>'+
    row('Method',['Reached','Left','Final three'])+kept+'</details></section>'
}
const stable=Object.entries(labels).map(([k,title])=>{
  const s=phases.stable[k]
  return row(title,[s.anyWrong+'/36',s.sustainedWrong+'/36',s.correct+'/864'],colors[k]?.[0])
}).join('')
const controls=Object.keys(info).map((k,i)=>'<input type="radio" name="phase" id="'+k+'" '+(i?'':'checked')+'><label for="'+k+'">'+['Rotation','Outage','Recovery'][i]+'</label>').join('')
fs.writeFileSync('build/Shift.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Dynamic expertise</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA / TRUST</div><span>12 networks · 3 topics</span></header><h1>When expertise changes</h1><p>Qwen3 8B selects a topic. Then Qwen or Fari chooses a forecaster from historical scores. Each decision happens before the next outcome is known.</p>'+controls+Object.keys(info).map(phase).join('')+
  '<details open><summary>What if nothing changes?</summary><p>Any miss means the reader picked a wrong source at least once. False redirects require three successive choices of the same wrong source.</p>'+row('Stable stream',['Any miss','False redirects','Forecasts'])+stable+'</details>'+
  '<details><summary>How to read the methods</summary><p>Numbers show recent events per topic. “All” uses every resolved event. The guard needs a two-win lead over the last eight to replace the incumbent. Frozen keeps the source rankings from before the change. Given topic supplies the true topic to a 16-event Fari lookup.</p></details>'+
  '<small>Local model responses with simulated contributors. All four forecasts are graded after every event. A successful streak can later reverse.</small></main></html>')
