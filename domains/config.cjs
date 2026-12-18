'use strict'
const confirm=process.argv.includes('--confirm')
const root=confirm?'build/domains-new/':'build/domains/'
const logs=confirm?'domains/results/new/':'domains/results/'
const forms=confirm?require('./new-questions.json'):require('./questions.json')
const load=file=>JSON.parse(require('node:fs').readFileSync(root+file+'.json'))
module.exports={confirm,root,logs,forms,load}
