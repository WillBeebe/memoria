'use strict'
// Second implementation of delay, censoring, final streak and forecast totals.
// At 50% the empirical CDF includes all 36 streams, even those still waiting.
const assert=require('node:assert/strict')
const {load,ids}=require('./common.cjs')
const {phases}=load('score')
const worlds=load('held'),choices=load('selections')
for(const phase of ['rotate','fail','recover','stable']){
  for(const [method,reported] of Object.entries(phases[phase])){
    const arrivals=Array(24).fill(0)
    let correct=0,last=0,wrong=0
    for(const [i,h] of worlds.entries())for(let d=0;d<3;d++){
      const best=h[phase][0][d].best
      const seq=choices[i][phase].map(t=>t[d][method])
      for(const [j,s] of seq.entries()){
        const e=h[phase][j][d]
        if(s&&e.reports[ids.indexOf(s)]===e.outcome)correct++
      }
      const series=seq.map(s=>s===best?'1':'0').join('')
      if(series.endsWith('111'))last++
      if(series.includes('111'))arrivals[series.indexOf('111')+2]++
      if(ids.some(s=>s!==best&&seq.map(x=>x===s?'1':'0').join('').includes('111')))wrong++
    }
    assert.equal(correct,reported.correct)
    assert.equal(last,reported.finalThree)
    if(phase==='stable')assert.equal(wrong,reported.sustainedWrong)
    else{
      let cumulative=0,median=null
      for(const [i,count] of arrivals.entries()){
        cumulative+=count
        if(cumulative>=18&&median===null)median=i
      }
      assert.equal(median,reported.delay.median)
      assert.equal(cumulative,reported.delay.reached)
      assert.equal(36-cumulative,reported.delay.censored)
    }
  }
}
console.log('Independently confirmed all 30 medians, stable false redirects and matched forecast totals.')
