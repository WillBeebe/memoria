// Native radio groups select a matched environment and collection schedule.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=f=>fs.readFileSync(f,'utf8')
const file='build/curiosity/skin.fari'
fs.writeFileSync(file,read('theme.fari').replace(/end\s*$/,'')+read('curiosity/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const arms={greedy:'Greedy',noAge:'Qwen · no age',qwen:'Qwen · age',revisit8:'One visit / 8',trial8:'Trial / 8',trial16:'Trial / 16',refresh8:'Long trial / 8'}
const env={silent:['A weak source quietly improves','Its chance of being right jumps from 38% to 94%. The incumbent stays at 78%.'],
  replacement:['The incumbent also declines','The weak source improves to 94% and the incumbent falls to 40%.'],
  stable:['Nothing changed','The weak source stays at 38%. Adopting it is a false alarm. Compare the forecast cost of checking in.']}
const colors={greedy:['c','#ccafff'],qwen:['a','#ffcc79'],trial8:['b','#85e4d3']}
function chart(results){
  const entries=Object.entries(colors)
  const legend=entries.map(([k,[c]])=>'<span class="'+c+'">● '+arms[k]+'</span>').join('')
  const x=i=>75+54*i,y=p=>218-1.95*p
  const grid=[0,25,50,75,100].map(n=>'<text x="65" y="'+(y(n)+6)+'" text-anchor="end">'+n+'%</text><path stroke="#ffffff26" d="M75 '+y(n)+'h594"/>').join('')
  const axis=[0,2,4,6,8,10,11].map(j=>'<text x="'+x(j)+'" y="248" text-anchor="middle">'+(8*j+8)+'</text>').join('')
  const lines=entries.map(([k,[,color]])=>{
    const pts=results[k].trajectory.map((n,i)=>[x(i),y(n*100/2048)])
    return '<polyline stroke="'+color+'" stroke-width="4" fill="none" points="'+pts.map(p=>p.join()).join(' ')+'"/>'+
      pts.map(([a,b],i)=>'<circle cx="'+a+'" cy="'+b+'" r="5" fill="'+color+'"><title>'+arms[k]+', rounds '+(i*8+1)+'–'+(i*8+8)+', '+(results[k].trajectory[i]*100/2048).toFixed(1)+'%</title></circle>').join('')
  }).join('')
  return '<div class="legend">'+legend+'</div><svg class="plot" role="img" aria-label="Share of consultations going to the previously weak source by eight-round interval" fill="#bec8cd" viewBox="0 0 710 262" font-size="20">'+grid+axis+lines+'</svg>'
}
const row=(name,values,c='')=>'<div class="grid '+c+'"><span>'+name+'</span>'+values.map(v=>'<b>'+v+'</b>').join('')+'</div>'
function panel(set,branch,results){
  const rows=Object.entries(arms).map(([k,label])=>{
    const a=results[k]
    return row(label,[a.adoption.reached+'/256',a.adoption.median??'—',(100*a.hits/24576).toFixed(1)+'%'],colors[k]?.[0])
  }).join('')
  const kept=Object.entries(arms).map(([k,label])=>{
    const a=results[k]
    return row(label,[a.first.reached,a.end,a.preferred],colors[k]?.[0])
  }).join('')
  return '<section class="panel '+set+' '+branch+'"><div class="card"><h2>'+env[branch][0]+'</h2><p>'+env[branch][1]+'</p>'+
    chart(results)+'<p>Share of consultations going to the previously weak source. Each point covers eight decisions, ending at the round shown.</p>'+
    row('Policy',['Adopted','Lag','Accuracy'])+rows+
    '<p>Adoption takes five choices in eight rounds. Lag counts prior decisions at the median, with a dash if fewer than half adopted. Accuracy covers every forecast over 96 rounds.</p></div>'+
    '<details><summary>Which policies kept using the source?</summary><p>Each count is out of 256 networks. Tried means at least one consultation. Kept means five of the last eight. Preferred also requires the source to have led the recent scores on at least five of those choices.</p>'+
    row('Policy',['Tried','Kept','Preferred'])+kept+'</details></section>'
}
const panels=['first','repeat'].map((set,i)=>{
  const {branches}=JSON.parse(read('build/curiosity/'+(i?'repeat':'score')+'.json'))
  return Object.keys(env).map(b=>panel(set,b,branches[b])).join('')
}).join('')
const radios=(group,options)=>Object.entries(options).map(([k,v],i)=>'<input type="radio" name="'+group+'" id="'+k+'" '+(i?'':'checked')+'><label for="'+k+'">'+v+'</label>').join('')
fs.writeFileSync('build/Curiosity.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Selective feedback</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA / CURIOSITY</div><span>One grade per round</span></header><h1>Who deserves another try?</h1><p>A reader consults one of four contributors and learns only whether that choice was right. Can it discover an improvement without a warning from its usual source?</p>'+
  radios('set',{first:'Fixed timing',repeat:'Varied timing'})+'<div class="group">Choose a scenario</div>'+
  radios('scenario',{silent:'Quiet gain',replacement:'Swap',stable:'Unchanged'})+panels+
  '<details><summary>How the policies work</summary><p>Greedy follows recent wins. Qwen chooses between the leader and the oldest alternative, with or without a reminder of its age. One visit checks that alternative every eight rounds. Trials allow up to three consultations while it keeps succeeding. Long trials allow up to eight. Trial / 16 starts a trial every 16 rounds.</p></details><small>Simulated contributors · 256 networks per panel · 540 recorded Qwen3 8B decisions reused for matching observations. The varied timing panel uses fresh simulated events.</small></main></html>')
