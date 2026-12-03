import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
const elements=new Map(),all=[],calls=[];
function node(tag='div'){
 const n={tagName:tag.toUpperCase(),value:'',textContent:'',dataset:{},style:{},children:[],handlers:new Map(),classList:{add(){},remove(){},toggle(){}},append(...items){this.children.push(...items)},prepend(...items){this.children.unshift(...items)},insertBefore(child,reference){const index=this.children.indexOf(reference);this.children.splice(index<0?this.children.length:index,0,child)},replaceChildren(...items){this.children=items},addEventListener(event,handler,capture){this.handlers.set(event+(capture?':capture':''),handler)}};
 all.push(n);return n;
}
function el(id){if(!elements.has(id))elements.set(id,node());return elements.get(id)}
let logoutFails=false;
const response=(data,status=200)=>({ok:status<400,status,json:async()=>data});
const context=vm.createContext({document:{querySelector:()=>null,getElementById:el,createElement:node,querySelectorAll:()=>all.filter(n=>Object.hasOwn(n.dataset,'nbaseSecret'))},window:{addEventListener(){}},location:{hash:'',pathname:'/',search:''},history:{replaceState(){}},URL,URLSearchParams,setTimeout,console,fetch:async(path,options={})=>{
 calls.push({path,options});
 if(path==='/v1/platform/config')return response({enabled:true,bootstrap_required:false});
 if(path==='/v1/platform/me')return response({error:'no session'},401);
 if(path==='/v1/platform/login')return response({email:'user@example.test',csrf_token:'test-csrf',site_admin:false});
 if(path==='/v1/organizations')return response([]);
 if(path==='/v1/platform/logout')return logoutFails?response({error:'offline'},503):response({status:'signed_out'});
 return response({error:'unexpected test path'},404);
}});
vm.runInContext(readFileSync(new URL('../apps/api/web/app.js',import.meta.url),'utf8'),context);
vm.runInContext(readFileSync(new URL('../apps/api/web/cloud.js',import.meta.url),'utf8'),context);
// Wait for the initial async config/session check without timers or external services.
for(let i=0;i<15;i++)await Promise.resolve();
assert.equal(typeof el('platformLoginForm').onsubmit,'function');
el('platformEmail').value='user@example.test';el('platformPassword').value='test-password';el('platformPassword').dataset.nbaseSecret='';
await el('platformLoginForm').onsubmit({preventDefault(){}});
assert.equal(vm.runInContext('csrfToken',context),'test-csrf');
assert.equal(el('platformPassword').value,'');
assert(el('cloudAccount').children.length>0,'account console must render on login');
let prevented=false;
logoutFails=true;
await el('logout').handlers.get('click:capture')({stopImmediatePropagation(){prevented=true}});
assert(prevented,'cookie logout must run before the legacy local-only logout listener');
assert.equal(vm.runInContext('csrfToken',context),'test-csrf','failed server logout must preserve the active session');
logoutFails=false;
await el('logout').handlers.get('click:capture')({stopImmediatePropagation(){}});
assert.equal(calls.filter(c=>c.path==='/v1/platform/logout').at(-1).options.headers['X-CSRF-Token'],'test-csrf');
assert.equal(vm.runInContext('csrfToken',context),'');
assert.equal(el('cloudAccount').children.length,0,'logout must clear account credentials');
const source=readFileSync(new URL('../apps/api/web/cloud.js',import.meta.url),'utf8');
assert(!source.includes('innerHTML'),'server values must render as text');
assert(!/platformAccountForm|accountAction|invitations\/accept|forgot-password|reset-password/.test(source),'removed account recovery flows must not be callable from login');
console.log('PASS: Cloud dashboard login, CSRF logout, failure handling and retired recovery controls');
