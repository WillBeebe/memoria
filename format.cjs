'use strict'
// One exact count record can feed readers with different decimal budgets.
const policy=require('./runtime/precision.cjs')()
function precision(counts, requested){
  if(requested!=='auto'&&(!Number.isInteger(requested)||requested<0||requested>5))
    throw Error('expected auto or 0 to 5 decimal places')
  if(!Array.isArray(counts)||counts.length!==3||!counts.every(v=>Number.isSafeInteger(v)&&v>=0)
    ||counts[0]+counts[1]+counts[2]>12000000) throw Error('invalid counts')
  return requested==='auto'?policy.places(...counts):requested
}
function percentages(counts, requested=0){
  const digits=precision(counts,requested)
  const n=counts[0]+counts[1]+counts[2]
  if(!n||digits<0) return null
  return counts.map(v=>{
    const q=String(policy.rate(v,n,digits)).padStart(digits+1,'0')
    return digits ? q.slice(0,-digits)+'.'+q.slice(-digits) : q
  })
}
function asPrompt(history,counts,digits=0){
  if(typeof history!=='string'||!/^[ABC]{2,6}$/.test(history)) throw Error('invalid forecast')
  const rates=percentages(counts,digits)
  if(!rates) return null
  const prefix=(history.length===6?'Last six: ':'Recent symbols: ')+[...history].join(' ')
  return prefix+'. For this context historical frequencies were A '+rates[0]+'%, B '+rates[1]+'%, C '+rates[2]+'%. Which symbol has the highest probability of occurring next? Answer with one letter only: A, B or C.'
}
module.exports=asPrompt
module.exports.percentages=percentages
module.exports.precision=precision
