import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';
let listener;const stored=[];const classes=new Set();const parent={};
const context=vm.createContext({URL,parent,
 fetch:async()=>({json:async()=>({platform_url:'https://console.example.test/'})}),
 document:{documentElement:{style:{},classList:{toggle(key,on){if(on)classes.add(key);else classes.delete(key)}}}},
 localStorage:{setItem(key,value){stored.push([key,value])}},
 StorageEvent:class{constructor(type,data){Object.assign(this,{type,...data})}},
 window:{addEventListener(type,handler){if(type==='message')listener=handler},dispatchEvent(){}},
});
await vm.runInContext(fs.readFileSync(new URL('../apps/api/web/studio-embed.js',import.meta.url),'utf8'),context);
for(const event of [
 {source:parent,origin:'https://attacker.test',data:{type:'nbase-theme',theme:'light'}},
 {source:{},origin:'https://console.example.test',data:{type:'nbase-theme',theme:'light'}},
 {source:parent,origin:'https://console.example.test',data:{type:'nbase-theme',theme:'evil'}},
])listener(event);
assert.equal(stored.length,0,'untrusted frame changed theme');
listener({source:parent,origin:'https://console.example.test',data:{type:'nbase-theme',theme:'light'}});
assert(classes.has('light')&&!classes.has('dark'));assert.deepEqual(stored,[['theme','light']]);
console.log('PASS: embedded theme accepts only the trusted parent origin and bounded theme values');
