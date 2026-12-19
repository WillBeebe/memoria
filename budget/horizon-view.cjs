// Render a self-contained comparison. Native inputs select a matched future.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const {steps,conditions}=require('./results/horizon.json')
const read=f=>fs.readFileSync(f,'utf8')
const file='build/horizon.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(file,read('theme.fari').replace(/end\s*$/,'')+read('budget/horizon.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const cases={
  all:['All','Each of 256 networks lived through four possible futures. The chart gives each future equal weight.'],
  silent:['Silent','In two topics, a neglected contributor improved from 38% to 94% accuracy. The incumbent stayed at 78%.'],
  abrupt:['Abrupt','In two topics, the incumbent fell from 78% to 40% at the same time as a weak contributor jumped from 38% to 94%.'],
  gradual:['Gradual','The same two changes unfolded gradually over 16 rounds.'],
  stable:['Stable','Everyone kept the same skill. The two marked sources stayed at 38% accuracy throughout.']}
const labels={none:'No probes',stop96:'Stop at 96',risk:'Every round',cycle:'Rotation',
  rise:'Rising risk',riskFlat:'Risk, no trend',optional:'Optional',sparse:'Every fourth'}
const signed=x=>(x>0?'+':'')+x.toFixed(2).replace('-','−')
const format=x=>x.toLocaleString('en-US')
const pct=(x,n)=>(100*x/n).toFixed(2)+'%'
function plot({curve,networkFutures:n,metrics}){
  const x=t=>45+473*Math.log(t/96)/Math.log(10000/96)
  const y=v=>87-33*v
  const grid=[2,1,0,-1,-2,-3,-4,-5].map(v=>
    '<text x="34" y="'+(y(v)+5)+'" text-anchor="end">'+(v>0?'+':'')+v+'</text>'+
    '<path d="M45 '+y(v)+'h473" stroke="'+(v?'#ffffff20':'#dddada')+'"/>').join('')
  const ticks=[100,250,500,1000,2000,5000,10000].map(t=>
    '<text x="'+x(t)+'" y="285" text-anchor="middle">'+(t>=1000?t/1000+'k':t)+'</text>').join('')
  function line(j,color){
    const points=curve.map(row=>[x(row[0]),y(100*(row[j]-row[1])/(n*8*row[0]))])
    return '<polyline fill="none" stroke="'+color+'" stroke-linejoin="round" stroke-width="3" points="'+
      points.map(([a,b])=>a.toFixed(2)+','+b.toFixed(2)).join(' ')+'"/>'+
      points.filter((_,i)=>steps.includes(curve[i][0])).map(([a,b],i)=>
        '<circle cx="'+a+'" cy="'+b+'" r="4" fill="'+color+'"><title>Round '+format(steps[i])+', '+
        signed((87-b)/33)+' points</title></circle>').join('')
  }
  const t=metrics.stop96.lasting
  const marker=t?'<circle cx="'+x(t)+'" cy="87" r="7" fill="#11252a" stroke="#85e4d3" stroke-width="3"/>':''
  return '<svg class="plot" role="img" aria-label="Cumulative accuracy differences in percentage points from round 96 to round 10,000" '+
    'viewBox="0 0 543 293" font-size="16" fill="#bec8cd">'+grid+ticks+line(2,'#ffcc79')+line(3,'#85e4d3')+marker+'</svg>'
}
function group(key){
  const data=conditions[key],{networkFutures:n,metrics}=data
  const {lasting,vsNone:[d,lo,hi]}=metrics.stop96
  function row(name,a,b,c,color=''){
    return '<div class="lineitem '+color+'"><span>'+name+'</span><div>'+a+'</div><div>'+b+'</div><div>'+c+'</div></div>'
  }
  function summary(m){
    const [hits,,probes]=metrics[m].progress.at(-1)
    return row(labels[m],pct(hits,n*80000),pct(probes,n*10000),pct(metrics[m].last1000Visits,n*2000),
      m==='risk'?'a':m==='stop96'?'b':'')
  }
  return '<section class="study '+key+'"><div class="card"><div class="stats">'+
    '<div>Lasting lead<b class="b">'+(lasting?'Round '+lasting:'Never')+'</b></div>'+
    '<div>Stop at 96<b class="b">'+signed(d)+' pts</b></div>'+
    '<div>Every round<b class="a">'+signed(metrics.risk.vsNone[0])+' pts</b></div></div>'+
    '<div class="legend"><strong class="b">● Stop at 96</strong><strong class="a">● Every round</strong><span>Zero = no probes</span></div>'+
    plot(data)+'<p>Cumulative accuracy gap in percentage points. The horizontal scale doubles at equal distances. The ring marks the round when early exploration took a lead it kept through 10,000.</p></div>'+
    '<p>'+cases[key][1]+' Early exploration finished '+signed(d)+' points versus no probes (paired 95% interval '+signed(lo)+' to '+signed(hi)+').</p>'+
    row('Strategy','Correct','Probe use','Late visits','key')+['stop96','none','risk'].map(summary).join('')+
    '<p>Probe use counts rounds with one forced visit. Late visits count how often the reader chose the originally weakest source in the two marked topics over the final 1,000 rounds.</p>'+
    '<details><summary>See five other strategies</summary>'+row('Strategy','Correct','Probe use','Late visits','key')+
    ['sparse','optional','riskFlat','rise','cycle'].map(summary).join('')+'</details>'+
    '<details><summary>Compare accuracy over time</summary>'+row('Round','Stop at 96','No probes','Every round','key')+
    steps.map((t,i)=>row(format(t),...['stop96','none','risk'].map(k=>pct(metrics[k].progress[i][0],8*n*t)))).join('')+'</details></section>'
}
const controls=Object.entries(cases).map(([key,[name]],i)=>'<input name="case" type="radio" id="'+key+'"'+
  (i?'':' checked')+'><label for="'+key+'">'+name+'</label>').join('')
fs.writeFileSync('build/Horizon.html','<!doctype html><html lang="en"><meta charset="utf-8">'+
 '<meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · 10,000 rounds</title><style>'+css+
 '</style><main class="wrap"><header><span class="brand">MEMORIA / LAB</span><span>10,000 rounds · 8 topics</span></header>'+
 '<h1>When does curiosity pay?</h1><p>Two readers check one alternative each round. After 96 rounds, one stops forcing visits. Both keep learning from the sources they choose.</p>'+
 controls+Object.keys(cases).map(group).join('')+'<small>Simulated contributors · One grade per topic · At most one permanent shift<br>Frozen Fari bank · 10,000 paired bootstrap samples</small></main></html>')
