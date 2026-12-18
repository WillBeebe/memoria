'use strict'
const {ledger}=require('./bank.cjs')
const {read,save,graph,readers,sources,levels,labels,peer,answers,makeReader,evidence}=require('./reader.cjs')
async function train(){
  const bank=ledger()
  const history=read('trust/history'),resolved=read('trust/history-targets')
  for(const [i,id] of sources.entries()){
    let hits=0
    for(const [j,q] of history.entries())for(const [k,v] of q.reports[i].entries())
      hits+=Number(graph[resolved[j][k]].lane===v)
    bank.record('lanes',id,0,hits,3*history.length-hits)
  }
  const known=Object.entries(read('trust/known'))
  const tune=read('trust/tune'),truth=read('trust/tune-targets')
  const trials={}
  for(const r of readers){
    const other=peer(r)
    let wins=0,losses=0
    for(const [cue,label] of known){
      const own=answers[r].terms.get(cue)[0],vote=answers[other].terms.get(cue)[0]
      if(own===vote)continue
      wins+=Number(vote===label)
      losses+=Number(own===label)
    }
    if(wins+losses)bank.record('term.'+r,other,0,wins,losses)
    const run=makeReader(r,answers[r].terms)
    for(const group of ['one','three']){
      for(const [n,alpha] of levels.entries()){
        const paths=[]
        let hits=0
        for(const d of labels.keys())for(const [j,q] of tune.entries()){
          const path=await run(q,d,evidence(bank,r,group,q.reports,alpha))
          paths.push(path)
          hits+=Number(path.join()===truth[j].join())
        }
        const scope='path.'+r+'.'+group
        trials[scope+'.level'+n]=paths
        bank.record(scope,'level'+n,0,hits,paths.length-hits)
      }
    }
  }
  save('trials',trials)
  const profile=bank.freeze()
  save('ledger',profile)
  console.log('Frozen trust',profile.digest)
}
train().catch(e=>{console.error(e);process.exitCode=1})
