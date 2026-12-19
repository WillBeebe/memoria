// Offline report. Native controls switch matched conditions using Fari CSS.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=f=>fs.readFileSync(f,'utf8')
const path='build/budget/'
const first=JSON.parse(read(path+'score.json')).conditions
const second=JSON.parse(read(path+'follow.json')).conditions
fs.writeFileSync(path+'skin.fari',read('theme.fari').replace(/end\s*$/,'')+read('budget/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',path+'skin.fari'],{encoding:'utf8'})
const worlds={
  abrupt:['Abrupt','The incumbent suddenly falters','In two topics the incumbent falls from 78% to 40% while a weak source jumps from 38% to 94%.'],
  gradual:['Gradual','The same shift takes 16 rounds','The incumbent gradually loses ground while a weak source takes the lead. Both changes start together.'],
  silent:['Silent','Only a neglected source improves','The incumbent stays at 78%. The outsider jumps from 38% to 94%. Its improvement is invisible until someone consults it.'],
  stable:['Stable','No one changes skill','The same two topics and change date are marked for comparison. Adopting the weakest source here is a false alarm.']}
const labels={risk:'Current risk',rise:'Rising risk',cycle:'Rotation',riskFlat:'Risk, no trend',
  optional:'Optional',sparse:'Every fourth',none:'No probes',value:'8-round value',
  valueFlat:'Value, no trend',decline:'Recent decline',qwen:'Qwen votes',random:'Random'}
const pct=(x,n,decimals=1)=>(100*x/n).toFixed(decimals)+'%'
const delta=([d,l,h])=>(d>0?'+':'')+d.toFixed(2)+' points (95% interval '+l.toFixed(2)+' to '+h.toFixed(2)+')'
function plot(data){
  const x=value=>127+6*value
  const rows=['risk','rise','cycle'].map((k,i)=>{
    const d=data[k],y=31+49*i
    const values=[100*d.beforeTarget/d.beforeProbes,100*d.targetProbes/d.earlyProbes]
    return '<text x="0" y="'+(y+5)+'">'+labels[k]+'</text>'+values.map((v,j)=>{
      const cy=y-9+18*j,color=j?'#85e4d3':'#ccafff'
      return '<rect x="127" y="'+(cy-5)+'" height="10" width="'+(6*v)+'" rx="3" fill="'+color+'"/>'+
        '<text x="'+(x(v)+8)+'" y="'+(cy+5)+'">'+v.toFixed(1)+'%</text>'
    }).join('')
  }).join('')
  return '<svg viewBox="0 0 439 182" class="plot" fill="currentColor" role="img" aria-label="Share of probes in the two marked topics, before and after the change date">'+
    rows+'<path d="M277 5V154" stroke="#fff7e9" stroke-dasharray="3 3"/>'+
    '<text x="277" y="176" text-anchor="middle">25% · uniform</text></svg>'
}
function table(data,keys,prefix,stable){
  return '<table><thead><tr><th>Policy</th><th>Correct</th><th>Budget used</th><th>'+
    (stable?'False alarms':'Adopted')+'</th></tr></thead><tbody>'+keys.map(k=>{
      const r=data[k==='none'&&prefix?'0-none':prefix+k]
      return '<tr class="'+(k==='risk'?'b':k==='rise'?'c':'')+'"><th scope="row">'+labels[k]+
        '</th><td>'+pct(r.hits,r.total,2)+'</td><td>'+pct(r.probes,Number(prefix[0]||1)*r.total/8,0)+
        '</td><td>'+r.adopted+' / '+r.targets+'</td></tr>'
    }).join('')+'</tbody></table>'
}
const panels=Object.entries(worlds).map(([w,[,title,subtitle]])=>{
  const {metrics,pairedPoints}=second[w],initial=first[w]
  return '<section class="panel '+w+'"><div class="card"><h2>'+title+'</h2><p>'+subtitle+
    '</p><div class="legend"><strong>Share of probes</strong><span class="c">● 16 rounds before</span><span class="b">● First 16 after</span></div>'+
    plot(metrics)+'</div>'+table(metrics,['risk','rise','riskFlat','cycle','optional','sparse','none'],'',w==='stable')+
    '<p>One probe replaces a leader with its least recently consulted rival. Adoption means choosing the original weakest source at least five times in eight rounds within 56 rounds of the marked date.</p>'+
    '<p><b>Rising risk versus current risk</b> &nbsp;'+delta(pairedPoints['rise-risk'])+
    '.</p><details><summary>How the policies spend their budget</summary><p>Current risk ranks the estimated chance of a leader error. Rising risk ranks its increase over four rounds. Risk without trend ignores the order of the leader’s last eight grades. Rotation always visits the longest waiting topic.</p>'+
    '<p>Each adaptive policy reserves one round in four for rotation. Optional spends extra probes only for a positive estimated eight-round return. Every fourth uses only the reservation. No probes always consults the leader, who can still change after mistakes.</p></details>'+
    '<details><summary>Original experiment · separate networks</summary><p>The primary comparison was eight-round value versus rotation with one probe every round. Here the difference was '+
    delta(initial.pairedPoints['1-value-cycle'])+'. These Qwen votes replay recorded choices.</p>'+
    [1,2].map(n=>'<h2>'+n+(n===1?' probe':' probes')+' per round</h2>'+
      table(initial.metrics,['value','valueFlat','risk','decline','qwen','random','cycle','none'],n+'-',w==='stable')).join('')+
    '</details></section>'
}).join('')
const controls=Object.entries(worlds).map(([id,[name]],i)=>
  '<input type="radio" name="world" id="'+id+'"'+(i?'':' checked')+'><label for="'+id+'">'+name+'</label>').join('')
fs.writeFileSync('build/Budget.html','<!doctype html><html lang="en"><meta charset="utf-8">'+
  '<meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Where to explore</title><style>'+css+
  '</style><main class="wrap"><header><span class="brand">MEMORIA / LAB</span><span>256 networks · 8 topics · 96 rounds</span></header>'+
  '<h1>Where should we explore?</h1><p>With one probe to spend, should a reader check the topic most likely to go wrong or the one getting worse fastest?</p>'+
  controls+panels+'<small>Simulated contributors · One grade per topic · 10,000 paired bootstrap samples<br>Fari policies trained on 2,048 other networks. No live model calls.</small></main></html>')
