import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';
const web=new URL('../apps/api/web/',import.meta.url);
const context=vm.createContext({document:{documentElement:{dataset:{}}},localStorage:{getItem(){return 'dark'},setItem(){}}});
vm.runInContext(fs.readFileSync(new URL('studio-shell.js',web),'utf8'),context);
const navigation=JSON.parse(vm.runInContext('JSON.stringify(nbaseNavigation)',context));
const routes=JSON.parse(fs.readFileSync(new URL('studio-routes.json',web),'utf8'));
const ids=new Set();let planned=0;
for(const group of navigation){
 assert(fs.existsSync(new URL('icons/'+group.icon+'.svg',web)),`missing local icon ${group.icon}`);
 for(const [id,label,kind,target]of group.pages){
  assert(!ids.has(id),`duplicate route ${id}`);ids.add(id);assert(label);
  if(kind==='studio')assert(routes[target],`menu ${id} has no authorized Studio route`);
  if(kind==='planned'){assert(target.length>20,`missing honest limitation for ${id}`);planned++;}
 }
}
assert(planned>=6,'unsupported features disappeared from navigation');
assert(ids.has('organization-members')&&ids.has('settings-api')&&ids.has('db-backups'));
console.log(`PASS: ${navigation.length} menu groups, ${ids.size} unique pages, ${planned} explicit planned capabilities`);
