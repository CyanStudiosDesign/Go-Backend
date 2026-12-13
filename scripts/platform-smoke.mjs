import fs from 'node:fs';import assert from 'node:assert/strict';import http from 'node:http';import crypto from 'node:crypto';
if(!process.env.CYAN_PLATFORM_TEST_CONFIG)throw Error('Set CYAN_PLATFORM_TEST_CONFIG to an isolated test server environment JSON file. This script creates test users, collections and integrations.');
const env=JSON.parse(fs.readFileSync(process.env.CYAN_PLATFORM_TEST_CONFIG));const base=process.env.CYAN_PLATFORM_TEST_URL||'http://127.0.0.1:8195';let cookie='';
async function call(path,{method='GET',data,token,admin=true,expected=200,body}={}){const headers={};if(admin&&cookie)headers.Cookie=cookie;if(token)headers.Authorization=`Bearer ${token}`;if(data!==undefined){headers['Content-Type']='application/json';body=JSON.stringify(data)};const response=await fetch(base+path,{method,headers,body});const text=await response.text();let result;try{result=JSON.parse(text)}catch{result=text};if(expected!==null)assert.equal(response.status,expected,`${method} ${path}: ${text}`);return{response,data:result};}
for(let i=0;i<50;i++){try{await call('/health');break}catch{await new Promise(r=>setTimeout(r,200))}}
const login=await call('/auth/login',{method:'POST',data:{email:env.GB_ADMIN_EMAIL,password:env.GB_ADMIN_PASSWORD}});cookie=login.response.headers.get('set-cookie').split(';')[0];
const settings=(await call('/auth/config')).data;await call('/auth/config',{method:'PUT',data:{...settings,enabled:true,allow_registration:true,allow_login:true}});
const suffix=Date.now();const tables=['products','orders','order_items','authors','posts'].map(v=>'v'+suffix+'_'+v);const [products,orders,items,authors,posts]=tables;
async function table(name,columns){await call('/tables',{method:'POST',data:{name,columns},expected:201})}
await table(products,[{name:'name',type:'TEXT'},{name:'price',type:'INTEGER',default:'10'},{name:'team',type:'TEXT'},{name:'image',type:'FILE'}]);
await table(orders,[{name:'name',type:'TEXT'},{name:'team',type:'TEXT'}]);
await table(items,[{name:'order_id',type:'INTEGER',reference:{table:orders,column:'id',on_delete:'CASCADE'}},{name:'qty',type:'INTEGER'},{name:'team',type:'TEXT'},{name:'attachment',type:'FILE'}]);
await table(authors,[{name:'name',type:'TEXT'}]);await table(posts,[{name:'title',type:'TEXT'},{name:'author_id',type:'INTEGER',reference:{table:authors,column:'id'}}]);
const accounts=[];for(let i=0;i<2;i++){const email=`p${suffix}-${i}@example.com`;const user=(await call('/api/auth/register',{method:'POST',data:{email,password:env.GB_ADMIN_PASSWORD},admin:false,expected:201})).data;const auth=(await call('/api/auth/login',{method:'POST',data:{email,password:env.GB_ADMIN_PASSWORD},admin:false})).data;accounts.push({user,token:auth.access_token})}
const role='editor_'+suffix;await call('/admin/roles',{method:'POST',data:{id:role,name:'Editor'}});await call('/admin/memberships',{method:'POST',data:{user_id:accounts[0].user.id,role_id:role,scope:'team-a'}});
for(const name of [products,orders,items])await call(`/tables/${name}/policies`,{method:'PUT',data:['create','read','update','delete'].map(operation=>({role,operation,mode:'member',column:'team'}))});
const p1=(await call(`/api/${products}`,{method:'POST',data:{name:'one',team:'team-a'},expected:201})).data;
const p2=(await call(`/api/${products}`,{method:'POST',data:{name:'two',team:'team-b'},expected:201})).data;
const app=(path,options={})=>call(path,{...options,admin:false,token:accounts[0].token});
assert.equal((await app(`/api/${products}`)).data.length,1);assert.equal((await call(`/api/${products}`,{admin:false,token:accounts[1].token})).data.length,0);
await app(`/api/${products}/${p2.id}`,{expected:404});await app(`/api/${products}/${p2.id}`,{method:'PATCH',data:{name:'stolen'},expected:404});await app(`/api/${products}`,{method:'POST',data:{name:'denied',team:'team-b'},expected:403});
await app(`/api/${products}/${p1.id}`,{method:'PATCH',data:{team:'team-b'},expected:400});
await call(`/tables/${products}/validations/price`,{method:'PUT',data:{min:0,max:100}});
await app(`/api/${products}/${p1.id}`,{method:'PATCH',data:{price:99}});await app(`/api/${products}/${p1.id}`,{method:'PATCH',data:{$defaults:['price']}});assert.equal((await app(`/api/${products}/${p1.id}`)).data.price,10);
await app(`/api/${products}`,{method:'POST',data:{name:'invalid',team:'team-a',price:101},expected:400});
await app(`/api/${products}/bulk`,{method:'POST',data:{operation:'create',items:[{values:{name:'rolled-back',team:'team-a',price:20}},{values:{name:'invalid',team:'team-a',price:101}}]},expected:400});assert.equal((await app(`/api/${products}`)).data.length,1);
await call(`/tables/${items}/validations/qty`,{method:'PUT',data:{min:1}});
await app(`/api/${products}`,{method:'POST',data:{name:'blocked by hook',team:'team-a'},expected:400});
await app(`/api/${products}/bulk`,{method:'POST',data:{operation:'create',items:[{values:{name:'before-blocked',team:'team-a'}},{values:{name:'blocked by hook',team:'team-a'}}]},expected:400});
assert.equal((await app(`/api/${products}`)).data.length,1);
await app(`/api/${products}/bulk`,{method:'POST',data:{operation:'update',items:[{id:p1.id,values:{$defaults:['team']}}]},expected:400});
const reverse=(await call(`/tables/${orders}/relationships`)).data.find(v=>v.many).name;
const nested=(await app(`/api/${orders}`,{method:'POST',data:{name:'order',team:'team-a',$relations:{[reverse]:{create:[{qty:2,team:'team-a'},{qty:3,team:'team-a'}]}}},expected:201})).data;
const expanded=(await app(`/api/${orders}/${nested.id}?expand=${reverse}`)).data;assert.equal(expanded.expand[reverse].length,2);
const childID=expanded.expand[reverse][0].id;
await app(`/api/${orders}/${nested.id}`,{method:'PATCH',data:{$relations:{[reverse]:{update:[{id:childID,values:{qty:4}}]}}}});
assert.equal((await app(`/api/${items}/${childID}`)).data.qty,4);
await app(`/api/${orders}`,{method:'POST',data:{name:'rollback',team:'team-a',$relations:{[reverse]:{create:[{qty:0,team:'team-a'}]}}},expected:400});assert.equal((await app(`/api/${orders}`)).data.length,1);
const post=(await call(`/api/${posts}`,{method:'POST',data:{title:'post',author_id:{create:{name:'Alex'}}},expected:201})).data;assert.equal((await call(`/api/${posts}/${post.id}?expand=author_id`)).data.expand.author_id.name,'Alex');
const reader='reader_'+suffix;await call('/admin/roles',{method:'POST',data:{id:reader,name:'Reader'}});
const existingPolicies=(await call(`/tables/${products}/policies`)).data;await call(`/tables/${products}/policies`,{method:'PUT',data:[...existingPolicies,{role:reader,operation:'read',mode:'all'}]});
await call('/admin/memberships',{method:'POST',data:{user_id:accounts[1].user.id,role_id:reader,scope:'team-a'}});
assert.equal((await call(`/api/${products}`,{admin:false,token:accounts[1].token})).data.length,0);
await call('/admin/memberships',{method:'POST',data:{user_id:accounts[1].user.id,role_id:reader,scope:''}});
assert.equal((await call(`/api/${products}`,{admin:false,token:accounts[1].token})).data.length,2);
assert((await app('/api/auth/memberships')).data.some(m=>m.role===role&&m.scope==='team-a'));
const audit=(await call(`/admin/audit?collection=${products}`)).data;assert(audit.some(e=>String(e.actor).startsWith('user:')));const change=audit.find(e=>e.operation==='update'&&e.after_data.price===99);const detail=(await call(`/admin/audit/${change.id}`)).data;await call(`/admin/audit/${change.id}/restore`,{method:'POST',data:{target:'after',expected_latest_id:detail.latest_id}});assert.equal((await app(`/api/${products}/${p1.id}`)).data.price,99);await call(`/admin/audit/${change.id}/restore`,{method:'POST',data:{target:'before',expected_latest_id:detail.latest_id},expected:409});
const form=new FormData();form.set('file',new Blob(['hello'],{type:'text/plain'}),'hello.txt');const uploaded=(await call(`/api/${products}/${p1.id}/files/image`,{method:'POST',body:form,expected:201})).data;
await call(`/admin/files/${uploaded.id}/attach`,{method:'POST',data:{collection:products,column:'image',record_id:p2.id},expected:201});await app(`/api/${products}/${p2.id}/files/image`,{expected:404});
const deliveries=[];const receiver=http.createServer(async(req,res)=>{const body=await Array.fromAsync(req).then(parts=>Buffer.concat(parts));const stamp=req.headers['x-cyan-timestamp'];assert.equal(req.headers['x-cyan-signature'],'sha256='+crypto.createHmac('sha256',env.GB_ADMIN_PASSWORD).update(stamp+'.').update(body).digest('hex'));deliveries.push(JSON.parse(body));res.end('ok')});await new Promise(r=>receiver.listen(0,'127.0.0.1',r));
try{await call('/admin/integrations',{method:'POST',data:{name:'test events',enabled:true,collection:products,events:['create'],kind:'webhook',config:{url:`http://127.0.0.1:${receiver.address().port}`,secret_env:'GB_ADMIN_PASSWORD'},interval_seconds:0,next_run:new Date(Date.now()+2000).toISOString()}});
await app(`/api/${products}`,{method:'POST',data:{name:'delivered',team:'team-a'},expected:201});for(let i=0;i<60&&deliveries.length<2;i++)await new Promise(r=>setTimeout(r,200));assert(deliveries.some(e=>e.operation==='create'));assert(deliveries.some(e=>e.operation==='schedule'));assert((await call('/admin/jobs')).data.some(j=>j.status==='complete'));}finally{receiver.close()}
// Schema changes must preserve role grants and validation metadata.
const schema=(await call('/tables/schema')).data;
assert(schema.collections.find(c=>c.name===products).policies.length>0);
assert.equal(schema.collections.find(c=>c.name===products).validations.price.max,100);
assert(schema.roles.some(r=>r.id===role));
const modified=structuredClone(schema);modified.collections.find(c=>c.name===products).columns.push({name:'description',type:'TEXT',required:false});
const plan=(await call('/tables/schema/diff',{method:'POST',data:modified})).data;
await call('/tables/schema/apply',{method:'POST',data:{schema:modified,current_hash:plan.current_hash}});
assert.equal((await app(`/api/${products}`)).data.length,2);
await app(`/api/${products}/${p1.id}`,{method:'PATCH',data:{price:101},expected:400});
// Cascaded deletes retire child metadata and reclaim bytes durably.
const childFile=new FormData();childFile.set('file',new Blob(['child'],{type:'text/plain'}),'child.txt');
await call(`/api/${items}/${childID}/files/attachment`,{method:'POST',body:childFile,expected:201});
const allFiles=(await call('/admin/files')).data.items;const childAsset=allFiles.find(f=>f.collection===items&&f.record_id===childID);
await app(`/api/${orders}/${nested.id}`,{method:'DELETE'});await app(`/api/${items}/${childID}`,{expected:404});
for(let i=0;i<30;i++){const bytes=fs.readdirSync(env.GB_DATA_DIR+'/uploads');if(bytes.length<allFiles.length)break;await new Promise(r=>setTimeout(r,100))}
assert(!(await call('/admin/files')).data.items.some(f=>f.id===childAsset.id));
// Removing the last custom role must not revive old public rules.
const guarded='v'+suffix+'_guarded';await table(guarded,[{name:'name',type:'TEXT'}]);await call(`/api/${guarded}`,{method:'POST',data:{name:'private'},expected:201});
await call(`/tables/${guarded}/rules/read`,{method:'PUT',data:{rule:'public'}});
const exclusive='exclusive_'+suffix;await call('/admin/roles',{method:'POST',data:{id:exclusive,name:'Exclusive'}});
await call(`/tables/${guarded}/policies`,{method:'PUT',data:[{role:exclusive,operation:'read',mode:'all'}]});
await call(`/admin/roles/${exclusive}`,{method:'DELETE'});assert.equal((await call(`/api/${guarded}`,{admin:false})).data.length,0);
// Audit can follow a rename, but cannot overwrite a recreated collection.
const last=(await call(`/admin/audit/${change.id}`)).data;const renamed=products+'_renamed';await call(`/tables/${products}`,{method:'PATCH',data:{name:renamed}});
await call(`/admin/audit/${change.id}/restore`,{method:'POST',data:{target:'before',expected_latest_id:last.latest_id}});
assert.equal((await call(`/api/${renamed}/${p1.id}`)).data.price,10);
const renamedAudit=(await call(`/admin/audit/${change.id}`)).data;await call(`/tables/${renamed}`,{method:'DELETE'});await table(renamed,[{name:'name',type:'TEXT'},{name:'price',type:'INTEGER'}]);
await call(`/admin/audit/${change.id}/restore`,{method:'POST',data:{target:'after',expected_latest_id:renamedAudit.latest_id},expected:400});
console.log('Passed: membership isolation, defaults, validation, bulk rollback, nested writes/expansion, audit restore/stale guard, protected files/ID attachment, durable signed webhooks and scheduling.');
