import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const elements=new Map(),events=new Map(),windowEvents=new Map();
const secretInputs=[{value:'test-service-role'},{value:'test-password'}];
function element(id){if(!elements.has(id))elements.set(id,{value:'',type:'text',classList:{add(){},remove(){}},addEventListener(event,fn){events.set(id+':'+event,fn)}});return elements.get(id)}
let finishFetch;
const context=vm.createContext({document:{querySelector:()=>null,getElementById:element,querySelectorAll:()=>secretInputs},window:{addEventListener:(event,fn)=>windowEvents.set(event,fn)},fetch:()=>new Promise(resolve=>{finishFetch=resolve}),console});
vm.runInContext(readFileSync(new URL('../apps/api/web/app.js',import.meta.url),'utf8'),context);
vm.runInContext('apiKey="test-key";authGeneration=1',context);
const pending=vm.runInContext('request("/credential-test").then(()=>"accepted",()=>"rejected")',context);
events.get('logout:click')();
assert(secretInputs.every(i=>i.value===''),'logout must wipe displayed secrets');
assert.equal(vm.runInContext('apiKey',context),'');
finishFetch({ok:true,json:async()=>({service_role_key:'late-test-key'})});
assert.equal(await pending,'rejected','response from a previous login must never restore credentials');
secretInputs[0].value='another-test-secret';windowEvents.get('pagehide')();
assert.equal(secretInputs[0].value,'','pagehide must wipe credentials');
console.log('PASS: Dashboard secret cleanup and stale-session response rejection');
