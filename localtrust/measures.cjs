'use strict'
// Average two topic weights over the last 512 decisions before a boundary.
function weight(weights,domain,end){
  let total=0
  for(let t=end-512;t<end;t++){
    const i=t*8+domain*2
    total+=weights[i]+weights[i+1]
  }
  return total/(512*4000)
}
function switches(weights,{regimes,bounds}){
  const index=name=>regimes.indexOf(name)
  return [1,2].map(j=>{
    const a=index(j===1?'URU':'RUR'),b=index(j===1?'RUR':'URU')
    const pre=d=>weight(weights,d,bounds[j])
    const post=d=>weight(weights,d,bounds[j+1])
    const up=post(a),down=post(b),stable=post(index('RRR')),random=post(index('UUU'))
    const joint=up>0.5&&down<0.5
    return {beforeUp:pre(a),beforeDown:pre(b),up,down,stable,random,
      joint:Number(joint),strong:Number(up>=0.55&&down<=0.45),
      all:Number(joint&&stable>0.5&&random<0.5)}
  })
}
module.exports={weight,switches}
