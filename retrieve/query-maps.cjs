'use strict'
const {load,save}=require('./infer.cjs')
const fresh=process.argv.includes('--fresh')
const {traces}=load(fresh?'guided':'written')
const {cards}=load('library')
const paths=[...traces.map(r=>r.path),...(fresh?load('fresh-targets'):load('targets').concat(load('extra-targets')))]
save(fresh?'guided-maps':'maps',paths.map(path=>path.length===3?path.map(i=>cards[i].turn):null))
