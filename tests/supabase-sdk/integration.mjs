import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { createClient } from '@supabase/supabase-js';
const url=process.env.NBASE_SDK_URL,anon=process.env.NBASE_SDK_ANON_KEY,service=process.env.NBASE_SDK_SERVICE_ROLE_KEY;
assert(url&&anon&&service,'Disposable SDK connection environment is required');
const options={auth:{persistSession:false,autoRefreshToken:false,detectSessionInUrl:false}};
const admin=createClient(url,service,options),a=createClient(url,anon,options),b=createClient(url,anon,options);
const password=randomBytes(24).toString('hex'),tag=randomBytes(8).toString('hex'),users=[];
function checked(result,label){assert(!result.error,label+' failed (code '+String(result.error?.code||result.error?.status||'unknown')+')');return result.data}
async function subscribe(channel){await new Promise((resolve,reject)=>{const timer=setTimeout(()=>reject(new Error('Realtime subscribe timeout')),30000);channel.subscribe(status=>{if(status==='SUBSCRIBED'){clearTimeout(timer);resolve()}else if(status==='CHANNEL_ERROR'||status==='TIMED_OUT'){clearTimeout(timer);reject(new Error('Realtime subscribe failed'))}})})}
function timed(promise,ms,message){return new Promise((resolve,reject)=>{const timer=setTimeout(()=>reject(new Error(message)),ms);promise.then(v=>{clearTimeout(timer);resolve(v)},e=>{clearTimeout(timer);reject(e)})})}
try {
 for(const n of ['a','b']){const data=checked(await admin.auth.admin.createUser({email:`${n}-${tag}@example.test`,password,email_confirm:true}),'admin create user');users.push(data.user.id)}
 const sa=checked(await a.auth.signInWithPassword({email:`a-${tag}@example.test`,password}),'Auth sign in A');
 checked(await b.auth.signInWithPassword({email:`b-${tag}@example.test`,password}),'Auth sign in B');
 const gql=await fetch(url+'/graphql/v1',{method:'POST',headers:{apikey:anon,Authorization:'Bearer '+sa.session.access_token,'Content-Type':'application/json'},body:JSON.stringify({query:'{ __typename }'})});assert(gql.ok,'GraphQL request failed');assert.equal((await gql.json()).data.__typename,'Query');
 const row=checked(await a.from('nbase_sdk_notes').insert({title:'SDK insertion'}).select().single(),'PostgREST insert');
 assert.equal(row.owner_id,users[0]);assert.equal(checked(await b.from('nbase_sdk_notes').select('*'),'cross-user SELECT').length,0);
 assert.equal(checked(await b.from('nbase_sdk_notes').update({title:'forbidden'}).eq('id',row.id).select(),'cross-user UPDATE').length,0);
 assert.equal(checked(await b.from('nbase_sdk_notes').delete().eq('id',row.id).select(),'cross-user DELETE').length,0);
 assert((await a.from('nbase_sdk_notes').update({owner_id:users[1]}).eq('id',row.id)).error,'RLS WITH CHECK must reject owner transfer');
 checked(await a.from('nbase_sdk_notes').update({title:'SDK updated'}).eq('id',row.id),'PostgREST update');
 checked(await admin.storage.createBucket('nbase-sdk',{public:false}),'Storage create bucket');
 const object=users[0]+'/sample.txt';checked(await a.storage.from('nbase-sdk').upload(object,new Blob(['nBase SDK storage'],{type:'text/plain'})),'Storage upload');
 assert.equal(await checked(await a.storage.from('nbase-sdk').download(object),'Storage download').text(),'nBase SDK storage');
 assert((await b.storage.from('nbase-sdk').download(object)).error,'cross-user Storage read must fail');
 const channel=a.channel('nbase-contract-'+tag,{config:{broadcast:{self:true,ack:true}}});
 let resolveBroadcast;const broadcast=new Promise(resolve=>{resolveBroadcast=resolve});channel.on('broadcast',{event:'contract'},({payload})=>{if(payload.tag===tag)resolveBroadcast()});await subscribe(channel);
 assert.equal(await channel.send({type:'broadcast',event:'contract',payload:{tag}}),'ok');await timed(broadcast,10000,'Realtime broadcast timeout');
 const changes=a.channel('nbase-changes-'+tag);let resolveChange;const change=new Promise(resolve=>{resolveChange=resolve});changes.on('postgres_changes',{event:'INSERT',schema:'public',table:'nbase_sdk_notes'},payload=>{if(payload.new.title==='realtime-'+tag)resolveChange()});await subscribe(changes);
 checked(await a.from('nbase_sdk_notes').insert({title:'realtime-'+tag}),'Realtime insert');await timed(change,20000,'Postgres Changes timeout');
 assert.equal(checked(await a.functions.invoke('nbase-health'),'Edge Functions').service,'nbase-edge');
 assert(checked(await a.auth.refreshSession({refresh_token:sa.session.refresh_token}),'Auth refresh').session.access_token);
 checked(await a.auth.signOut({scope:'global'}),'Auth logout');checked(await b.auth.signOut({scope:'global'}),'Auth logout B');
 console.log('PASS: official supabase-js Auth, PostgREST RLS, Storage, Realtime and Edge Functions');
} finally {
 await a.removeAllChannels();await b.removeAllChannels();
 const files=await admin.storage.from('nbase-sdk').list(users[0]||'');if(files.data?.length)await admin.storage.from('nbase-sdk').remove(files.data.map(f=>users[0]+'/'+f.name));
 await admin.storage.deleteBucket('nbase-sdk');for(const id of users)await admin.auth.admin.deleteUser(id);
}
