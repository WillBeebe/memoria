'use strict'
const {restore}=require('./bank.cjs')
const {read,save,readers,labels,vocabulary,makeReader,evidence}=require('./reader.cjs')
const bank=restore(read('trust/ledger'))
const available=new Set(read('trust/availability'))
const paths={},votes={}
const diagnostics=['sourceOnlyOne','readerOnlyOne','sourceOnlyThree','readerOnlyThree']
async function evaluate(){
  for(const r of readers){
    const runs={}
    votes[r]={}
    for(const arm of ['alone','unconditional','half','shared']){
      const table=vocabulary(r,bank,arm,available)
      votes[r][arm]=Object.fromEntries([...table].map(([k,v])=>[k,v[0]]))
      runs[arm]=makeReader(r,table)
    }
    for(const split of ['test','previous']){
      const panel=read('trust/'+split)
      for(const [d,label] of labels.entries()){
        const results={}
        for(const arm of ['alone','fixed','one','uniform','three','reversed','unconditional','half','shared',...diagnostics]){
          const run=runs[arm]??runs.alone
          results[arm]=[]
          for(const q of panel)
            results[arm].push(await run(q,d,evidence(bank,r,arm,q.reports)))
        }
        paths[[split,label,r].join('.')]=results
      }
    }
  }
  save('paths',{paths,votes})
}
evaluate().catch(e=>{console.error(e);process.exitCode=1})
