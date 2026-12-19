// Offline comparison. Native controls switch between precomputed results.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const r=require('./results/score.json')
const read=file=>fs.readFileSync(file,'utf8')
const path='build/targeting.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(path,read('theme.fari').replace(/end\s*$/,'')+read('targeting/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',path],{encoding:'utf8'})
const pct=(n,d,digits=2)=>(100*n/d).toFixed(digits)+'%'
const fmt=n=>n.toLocaleString('en-US')
const point=n=>(n>0?'+':'')+n.toFixed(3).replace('-','−')
function radio(group,id,value,label,on){
  return '<input type="radio" name="'+group+'" id="'+id+'" value="'+value+'"'+(on?' checked':'')+
    '><label for="'+id+'">'+label+'</label>'
}
function panel(id,group){
  const rotating=id==='new'
  const {cases,metrics,rescued,lost,change}=group.discarded
  const a=metrics.lifelong,b=metrics.targeted
  const worlds=rotating?{accuracy:'Random'}:{changing:'Pooled',silent:'Silent',abrupt:'Abrupt',gradual:'Gradual',stable:'Stable'}
  const info=rotating?'A new recipient is drawn at random on every rise. Any of four contributors can improve.':
    'One contributor per topic alternates between 38% and 94% accuracy while the incumbent stays at 78%.'
  const times=[32,64,128]
  const controls=times.map(t=>radio(id,id+t,'t'+t,t+' rounds',t===128)).join('')
  const bars=times.map((t,i)=>{
    const lines=[['Lifetime',a,'a'],['Targeted',b,'b']].map(([name,m,c])=>{
      const n=m.adopted[i]
      return '<div class="data '+c+'"><span>'+name+' · '+fmt(n)+'</span><strong>'+pct(n,cases)+'</strong></div>'+
        '<svg aria-hidden="true"><rect width="100%" height="11" rx="4" fill="#ffffff10"/>'+
        '<rect width="'+pct(n,cases)+'" height="11" rx="4" fill="'+(c==='a'?'#ffcc79':'#85e4d3')+'"/></svg>'
    }).join('')
    return '<div class="bars t'+t+'">'+lines+'<p>By round '+t+', targeting added <b class="b">'+
      fmt(b.adopted[i]-a.adopted[i])+'</b> adoptions out of '+fmt(cases)+' opportunities.</p></div>'
  }).join('')
  const table=Object.entries(worlds).map(([k,name])=>{
    const w=group[k],v=w.metrics
    return '<tr><th scope="row">'+name+'</th><td>'+pct(v.lifelong.hits,w.rounds*8,3)+'</td><td>'+
      pct(v.targeted.hits,w.rounds*8,3)+'</td><td class="'+(w.change[0]<0?'a':'b')+'">'+point(w.change[0])+'</td></tr>'
  }).join('')
  const main=rotating?group.accuracy:r.changing
  const hit=main.metrics.targeted.hits-main.metrics.lifelong.hits
  return '<section class="panel '+id+'"><p>'+info+'</p><div class="card"><h2>Adoption after improvement</h2>'+
    '<p>Five visits in eight consecutive rounds count as adoption. Choose a deadline.</p>'+controls+bars+
    '<p>At 128 rounds the reader recovered <b class="b">'+fmt(rescued)+' of '+fmt(cases-a.adopted[2])+
    '</b> previous misses. It lost '+fmt(lost)+' previous successes. The net change was '+point(change.adoption[0])+
    ' percentage points (95% interval '+point(change.adoption[1])+' to '+point(change.adoption[2])+').</p>'+
    '<p>Average time to first contact fell from <b class="a">'+a.contactDelay.toFixed(1)+'</b> to <b class="b">'+
    b.contactDelay.toFixed(1)+'</b> rounds. A missed contact counts as 128 rounds.</p></div>'+
    '<div class="card"><h2>Forecast accuracy</h2><p>'+fmt(Math.abs(hit))+(hit>0?' more':' fewer')+
    ' correct predictions across '+fmt(main.rounds*8)+' choices'+(rotating?' in the transfer test.':' in the three changing worlds.')+
    '</p><table><thead><tr><th>World</th><th>Lifetime</th><th>Targeted</th><th>Δ pts</th></tr></thead><tbody>'+table+
    '</tbody></table><small>The 95% interval for the '+(rotating?'transfer':'pooled')+' difference was '+
    point(main.change[1])+' to '+point(main.change[2])+' points. Rounds with a probe rose from '+
    pct(main.metrics.lifelong.probes,main.rounds)+' to '+pct(main.metrics.targeted.probes,main.rounds)+'.</small></div></section>'
}
const html='<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">'+
  '<title>Memoria · Who improved?</title><style>'+css+'</style><main class="wrap"><header><span class="brand">MEMORIA</span>'+
  '<span>256 networks · 10,000 rounds each</span></header><h1>Who improved?</h1>'+
  '<p>Memoria learns whom to revisit from past performance and time away. Each visit replaces a forecast. Only the selected contributor receives a grade.</p>'+
  radio('case','same','same','Recurring source',true)+radio('case','new','new','Random recipient',false)+
  panel('same',r)+panel('new',r.transfer)+'<p class="note">Each panel uses fresh simulated networks. The recurring source was the planned experiment. The random recipient was a later stress test. Within each panel the same alarm-only reader defines the discarded group. Intervals resample whole networks 10,000 times.</p></main></html>'
fs.writeFileSync('build/Targeting.html',html)
