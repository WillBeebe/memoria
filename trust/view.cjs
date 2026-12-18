'use strict'
// Render a self-contained report. Native controls switch among four sealed panels.
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const {read,readers,labels}=require('./reader.cjs')
const scores=read('trust/score'),{paths}=read('trust/paths')
const file='build/trust/skin.fari'
const source=name=>fs.readFileSync(name+'.fari','utf8')
fs.writeFileSync(file,source('theme').replace(/end\s*$/,'')+source('trust/skin'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const row=(title,cells)=>'<div class="ledger"><span>'+title+'</span>'+cells.map((v,i)=>'<b class="'+(i?'b':'c')+'">'+v+'</b>').join('')+'</div>'
const headings=row('Exact routes',['Qwen 8B','DeepSeek'])
function panel(split,label){
  const targets=read(split==='test'?'trust/test-targets':'beam/targets')
  const keys=readers.map(r=>[split,label,r].join('.'))
  const results=keys.map(k=>scores.panels[k])
  function metric(title,arm){
    return row(title,keys.map((k,i)=>{
      const tiles=paths[k][arm].map((p,j)=>'<i class="'+(p.join()===targets[j].join()?'on':'')+'"></i>').join('')
      return results[i][arm].exact+' <em>/ 128</em><span aria-hidden="true" class="tiles">'+tiles+'</span>'
    }))
  }
  const changes=row('Gained / lost vs fixed',results.map(s=>'+'+s.one.vsFixed[0]+' / −'+s.one.vsFixed[1]))
  const pairs=row('Both directions',results.map(s=>s.one.pairs+' / 64'))
  return '<div class="panel '+split+' '+label+'"><section class="card"><h2>'+(split==='test'?'New routes':'Earlier routes')+' · '+label+' clues</h2>'+
    '<p>One square per route, in the same order across rows. Each pair starts at the same card and heads in opposite directions. A dark square means at least one wrong address.</p>'+
    headings+metric('Unaided','alone')+metric('Fixed weight','fixed')+metric('Learned weight','one')+changes+pairs+
    '<p>Fixed and learned weights use the same single noisy report. The counts above compare learned with fixed.</p></section>'+
    '<details><summary>Three contributors · compare source weights</summary>'+headings+metric('Equal weights','uniform')+metric('Learned weights','three')+metric('Weights reversed','reversed')+
    '<p>Swapping the strongest and weakest sources tests whether their identities matter. DeepSeek learned to ignore all three.</p></details>'+
    '<details><summary>Which change helped? · follow-up checks</summary><p>These extra comparisons keep one part of the policy fixed. Source only applies estimated accuracy at full strength. Reader only uses calibrated strength with a fixed 7/8 accuracy for every report.</p>'+headings+
    metric('One · source only','sourceOnlyOne')+metric('One · reader only','readerOnlyOne')+
    metric('Three · source only','sourceOnlyThree')+metric('Three · reader only','readerOnlyThree')+'</details>'+
    '<details open><summary>Peer advice · no shipment reports</summary>'+headings+metric('Always promote','unconditional')+metric('Half the vocabulary','half')+metric('Trusted peer','shared')+
    '<p>Each reader can promote a peer’s first choice only if it already appears in its own top three. The unaided row above shows what that peer could do alone.</p></details></div>'
}
const panels=['test','previous'].flatMap(s=>labels.map(l=>panel(s,l))).join('')
const rates=Object.entries(scores.lanes).map(([k,p])=>k+' '+(100*p).toFixed(1)+'%').join(' · ')
const profile=row('Reader',['Qwen 8B','DeepSeek'])+row('Report exponent',readers.map(r=>scores.policy[r].one))+
  row('Accept peer advice',readers.map(r=>scores.policy[r].preferPeer?'Yes':'No'))+
  ['alone','shared'].map((arm,i)=>row(i?'Unseen with peer':'Unseen alone',readers.map(r=>scores.unseen[r][arm].correct+' / 48'))).join('')
fs.writeFileSync('build/Trust.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Contributor trust</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA / TRUST</div><span>4,096 cards · 12 paths</span></header><h1>When should a reader listen?</h1><p>Qwen learned to halve the weight of shipment evidence. DeepSeek Flash did best ignoring it. Switch between the held-out routes and the earlier comparison to see where that choice helped.</p><input type="checkbox" id="prior"><label for="prior"> Earlier routes</label><input type="checkbox" id="word"><label for="word"> Original clues</label>'+panels+'<details><summary>Open the frozen trust ledger</summary><p>Estimated accuracy from 384 reports per contributor, with an eight-lane prior. Chance is 12.5%.</p><p class="a">'+rates+'</p>'+profile+'<p>DeepSeek won all six decisive word disagreements during calibration. The unseen set covers 24 other words with two clues each. These scores stay the same across route panels.</p></details><small>Offline replay of saved Qwen3 8B and DeepSeek Flash responses under extended scoring. Synthetic routes reuse 96 clues. The two phrasings are related measurements.</small></main></html>')
