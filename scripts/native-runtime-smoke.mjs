// Isolated native runtime check used by the Windows release gate.
import fs from 'node:fs';import os from 'node:os';import path from 'node:path';import net from 'node:net';import crypto from 'node:crypto';import assert from 'node:assert/strict';import {spawn} from 'node:child_process';
const assets=path.resolve(process.env.CYAN_TEST_ASSETS||'dist/assets'),target=process.platform==='win32'?'windows_amd64':`${process.platform}_${process.arch==='x64'?'amd64':process.arch}`,ext=process.platform==='win32'?'.exe':'';
const root=fs.mkdtempSync(path.join(os.tmpdir(),'cyan-release-'));
async function port(){const s=net.createServer();await new Promise((r,j)=>{s.once('error',j);s.listen(0,'127.0.0.1',r)});const p=s.address().port;await new Promise(r=>s.close(r));return p}
const env={...process.env,GB_DATA_DIR:root,GB_PORT:String(await port()),GB_PG_PORT:String(await port()),GB_ADMIN_EMAIL:'release@example.com',GB_ADMIN_PASSWORD:crypto.randomBytes(24).toString('hex')+'Aa1!',GB_INSTANCE_ID:crypto.randomUUID(),GB_CONTROL_TOKEN:crypto.randomBytes(32).toString('hex')};
const base='http://127.0.0.1:'+env.GB_PORT;
const log=fs.openSync(path.join(root,'runtime-test.log'),'a');let active;
function run(name){const child=spawn(path.join(assets,`${name}_${target}${ext}`),[],{env,windowsHide:true,stdio:['ignore',log,log]});const exit=new Promise((resolve,reject)=>{child.once('error',reject);child.once('exit',code=>resolve(code))});return {child,exit}}
try{
 const setup=run('cyan-setup');assert.equal(await setup.exit,0,'setup failed');
 for(let round=0;round<2;round++){
  active=run('cyan-server');let ready=false;
  for(let i=0;i<600;i++){if(active.child.exitCode!==null)break;try{const r=await fetch(base+'/health');if(r.ok){ready=true;break}}catch{}await new Promise(r=>setTimeout(r,200))}
  assert(ready,'server failed readiness');
  const login=await fetch(base+'/auth/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({email:env.GB_ADMIN_EMAIL,password:env.GB_ADMIN_PASSWORD})});assert.equal(login.status,200,'admin should survive restart');
  const bad=await fetch(base+'/_cyan/control/stop',{method:'POST',headers:{'X-Cyan-Control':'wrong'}});assert.equal(bad.status,404);
  const stop=await fetch(base+'/_cyan/control/stop',{method:'POST',headers:{'X-Cyan-Control':env.GB_CONTROL_TOKEN}});assert.equal(stop.status,202);
  assert.equal(await Promise.race([active.exit,new Promise((_,reject)=>{const t=setTimeout(()=>reject(Error('graceful shutdown timed out')),30000);t.unref()})]),0);
  active=null;assert(!fs.existsSync(path.join(root,'data/postmaster.pid')),'Postgres process was orphaned');
 }
 console.log('Passed native Windows release setup, login, restart and graceful database shutdown.');
}catch(error){console.error(fs.readFileSync(path.join(root,'runtime-test.log'),'utf8'));throw error}
finally{if(active) {await fetch(base+'/_cyan/control/stop',{method:'POST',headers:{'X-Cyan-Control':env.GB_CONTROL_TOKEN}}).catch(()=>{});}fs.closeSync(log);if(!active)fs.rmSync(root,{recursive:true,force:true})}
