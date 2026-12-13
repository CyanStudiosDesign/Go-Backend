import fs from 'node:fs';import assert from 'node:assert/strict';import crypto from 'node:crypto';
if(!process.env.CYAN_PLATFORM_TEST_CONFIG)throw Error('Use only an isolated test database. Set CYAN_PLATFORM_TEST_CONFIG to its environment JSON; SMTP must capture messages in GB_DATA_DIR/mail.json.');
const env=JSON.parse(fs.readFileSync(process.env.CYAN_PLATFORM_TEST_CONFIG));const base=process.env.CYAN_PLATFORM_TEST_URL||'http://127.0.0.1:8197';let cookie='';
async function call(path,{method='GET',data,body,expected=200,admin=true,token}={}){const headers={};if(admin&&cookie)headers.Cookie=cookie;if(token)headers.Authorization='Bearer '+token;if(data!==undefined){headers['Content-Type']='application/json';body=JSON.stringify(data)}const res=await fetch(base+path,{method,headers,body});const text=await res.text();let result;try{result=JSON.parse(text)}catch{result=text};assert.equal(res.status,expected,`${method} ${path}: ${text}`);return{data:result,response:res}}
for(let i=0;i<60;i++){try{await call('/health');break}catch{await new Promise(r=>setTimeout(r,200))}}
const login=await call('/auth/login',{method:'POST',data:{email:env.GB_ADMIN_EMAIL,password:env.GB_ADMIN_PASSWORD}});cookie=login.response.headers.get('set-cookie').split(';')[0];
const suffix=Date.now(),products='n'+suffix+'_products',tags='n'+suffix+'_tags',join='n'+suffix+'_links';
async function table(name,columns){await call('/tables',{method:'POST',data:{name,columns},expected:201})}
await table(products,[{name:'name',type:'TEXT'},{name:'price',type:'INTEGER',default:'1'}]);await table(tags,[{name:'name',type:'TEXT'}]);
await call('/tables/junctions',{method:'POST',data:{name:join,left:products,right:tags,left_column:'product_id',right_column:'tag_id'}});
const parent=(await call('/api/'+products,{method:'POST',data:{name:'one',price:5},expected:201})).data;
const target=(await call('/api/'+tags,{method:'POST',data:{name:'blue'},expected:201})).data;
const relation=(await call('/tables/'+products+'/relationships')).data.find(r=>r.through===join);assert(relation);
await call(`/api/${products}/${parent.id}`,{method:'PATCH',data:{$relations:{[relation.name]:{connect:[target.id]}}}});
assert.equal((await call(`/api/${products}/${parent.id}?expand=${relation.name}`)).data.expand[relation.name][0].name,'blue');
await call(`/api/${products}/${parent.id}`,{method:'PATCH',data:{$relations:{[relation.name]:{disconnect:[target.id]}}}});assert.equal((await call(`/api/${products}/${parent.id}?expand=${relation.name}`)).data.expand[relation.name].length,0);
const start=Date.now();await Promise.all(Array.from({length:30},(_,i)=>call('/api/'+products,{method:'POST',data:{name:'parallel-'+i,price:i},expected:201})));assert(Date.now()-start<10000,'parallel writes stalled');
const filter=encodeURIComponent(JSON.stringify({$or:[{price:{gte:28,lte:29}},{name:{eq:'one'}}]}));assert.equal((await call(`/api/${products}?filter=${filter}`)).data.length,3);
await call(`/api/${products}`,{method:'POST',data:{name:'blocked by hook'},expected:400});
await call(`/admin/collections/${products}/csv`,{method:'POST',body:'name,price\n"CSV, product",7\nCSV default,\\D\n',expected:201});
const count=(await call('/api/'+products)).data.length;await call(`/admin/collections/${products}/csv`,{method:'POST',body:'name,price\ngood,1\nbad,not-a-number\n',expected:400});assert.equal((await call('/api/'+products)).data.length,count);assert((await call(`/admin/collections/${products}/csv`)).data.includes('CSV, product'));
await call('/admin/sql',{method:'POST',data:{sql:`UPDATE "${products}" SET price=9 WHERE id=1`},expected:400});
await call('/admin/sql',{method:'POST',data:{sql:'SELECT 1; DELETE FROM auth_users',allow_write:true},expected:400});
assert.equal((await call('/admin/sql',{method:'POST',data:{sql:'SELECT 42 AS answer;'}})).data.rows[0].answer,42);
await call('/admin/sql',{method:'POST',data:{sql:`UPDATE "${products}" SET price=9 WHERE id=${parent.id}`,allow_write:true}});
await call('/admin/sql',{method:'POST',data:{sql:'SELECT 1'},admin:false,expected:401});
const settings=(await call('/auth/config')).data;await call('/auth/config',{method:'PUT',data:{...settings,enabled:true,allow_passwordless:true,redirect_urls:['http://localhost:3000/auth/callback'],password_policy:{min_length:12,max_length:72,require_uppercase:true,require_digit:true,require_symbol:true}}});
await call('/api/auth/register',{method:'POST',admin:false,data:{email:`weak${suffix}@example.com`,password:'weakpassword'},expected:400});
await call('/api/auth/register',{method:'POST',admin:false,data:{email:`blocked-hook-${suffix}@example.com`,password:env.GB_ADMIN_PASSWORD+'Aa1!'},expected:400});
const email=`magic${suffix}@example.com`;await call('/api/auth/register',{method:'POST',admin:false,data:{email,password:env.GB_ADMIN_PASSWORD+'Aa1!'},expected:201});
await call('/api/auth/magic/request',{method:'POST',admin:false,data:{email,redirect_to:'https://evil.example.com/callback'},expected:400});
await call('/api/auth/magic/request',{method:'POST',admin:false,data:{email,redirect_to:'http://localhost:3000/auth/callback'},expected:202});
let message;for(let i=0;i<80;i++){try{message=JSON.parse(fs.readFileSync(env.GB_DATA_DIR+'/mail.json')).find(m=>m.includes(email)&&m.includes('Sign in'));if(message)break}catch{}await new Promise(r=>setTimeout(r,100))};assert(message,'magic email missing');const magicToken=message.match(/#token=([^&\s]+)/)[1];
const auth=(await call('/api/auth/magic/confirm',{method:'POST',admin:false,data:{token:magicToken}})).data;assert(auth.access_token&&auth.refresh_token&&auth.user.email_verified);await call('/api/auth/magic/confirm',{method:'POST',admin:false,data:{token:magicToken},expected:401});assert.equal((await call('/api/auth/me',{admin:false,token:auth.access_token})).data.email,email);
const handlers=(await call('/admin/job-handlers')).data;assert(handlers.includes('reminder'));
const task=(await call('/admin/integrations',{method:'POST',data:{name:'cron reminder',enabled:true,collection:'',events:[],kind:'task',config:{task:'reminder'},interval_seconds:0,cron_expression:'*/5 * * * *',timezone:'Asia/Kolkata',next_run:null}})).data;
const saved=(await call('/admin/integrations')).data.find(i=>i.id===task.id);assert.equal(saved.cron_expression,'*/5 * * * *');assert(saved.next_run);await call(`/admin/integrations/${task.id}/run`,{method:'POST',data:{message:'hello'}});
for(let i=0;i<60;i++){const jobs=(await call('/admin/jobs')).data;if(jobs.some(j=>j.integration_id===task.id&&j.status==='complete'))break;await new Promise(r=>setTimeout(r,100))};assert((await call('/admin/jobs')).data.some(j=>j.integration_id===task.id&&j.status==='complete'));
console.log('Passed: four-connection parallel writes, junction connect/disconnect/expansion, AND/OR filters, CSV rollback, SQL safety, password policy, auth hooks, one-use magic login, cron persistence and custom job delivery.');
