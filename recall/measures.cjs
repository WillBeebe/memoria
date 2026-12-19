'use strict'
const {stable} = require('../links/measures.cjs')
const {pop} = require('../links/simulate.cjs')

function delays(masks, start, targets, on, prior) {
  const ds=[]
  for(let k=0;k<28;k++) if (targets>>k&1) {
    let delay=null, streak=0
    if (prior>>k&1) for(let d=1;d<=1000;d++) {
      streak = Boolean(masks[start+d-1]>>k&1)===on ? streak+1 : 0
      if(streak===64){ delay=d; break }
    }
    ds.push(delay)
  }
  return ds
}

function measure({periods},path,baseline) {
  const [a,b,c] = periods
  const start=b.end, lost=a.truth & ~b.truth
  const echo=periods.length===4
  const targets=lost & c.truth, stale=lost & ~c.truth
  const {masks,grades,hits}=path
  const active=stable(masks,a.end,true), absent=stable(masks,start,false)
  const at20=masks[start+19], lasting=stable(masks,start+83,true)
  const cohort=targets & stable(baseline.masks,start,false)
  const result={
    hits, earlyHits:0, afterHits:0, unrelated:0, unrelatedOn:0,
    possible:pop(targets), initial:pop(targets&active), apart:pop(targets&active&absent),
    direct:pop(targets&at20), strict:pop(targets&active&absent&lasting),
    stale:pop(stale), stale20:pop(stale&at20), staleEver:0, staleRounds:0, overrideEver:0, overrideRounds:0
  }
  if (!echo) result.delay=delays(masks,start,cohort,true,absent)
  else {
    result.withdraw=delays(masks,start+19,targets&at20,false,at20)
    result.echo100=pop(targets&at20&masks[start+118])
    result.echoCost=0
    for(let t=start+19;t<start+1019;t++) result.echoCost+=pop(masks[t]&targets)
  }
  let seen=0, added=0
  for(let t=start;t<start+1000;t++){
    const n=pop(grades[t])
    result.afterHits+=n
    if(t<start+20) result.earlyHits+=n
    const override=path.slow ? stale & masks[t] & ~path.slow[t] : 0
    added |= override
    result.overrideRounds+=pop(override)
    seen |= stale&masks[t]
    result.staleRounds+=pop(stale&masks[t])
  }
  result.staleEver=pop(seen)
  result.overrideEver=pop(added)
  for(const {start:s,end,truth} of periods) {
    result.unrelated+=(28-pop(truth))*(end-s)
    for(let t=s;t<end;t++) result.unrelatedOn+=pop(masks[t]&~truth)
  }
  return result
}
module.exports={delays,measure}
