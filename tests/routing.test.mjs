import {after, test} from 'node:test';
import assert from 'node:assert/strict';
import {mkdtempSync, rmSync, readFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawn, execFileSync} from 'node:child_process';
import {once} from 'node:events';
import {createServer} from 'node:net';
import {setTimeout as pause} from 'node:timers/promises';
import {pair, connect, fingerprint} from '../web/device.js';

const dir=mkdtempSync(join(tmpdir(),'switchboard-'));
const binary=process.env.SWITCHBOARD_BINARY || join(dir,'switchboard');
if(!process.env.SWITCHBOARD_BINARY) execFileSync('go',['build','-o',binary,'.']);
const env={...process.env,SWITCHBOARD_DATA:join(dir,'data')};
const admin=(...args)=>execFileSync(binary,args,{env,encoding:'utf8'}).trim();
const port=createServer();
port.listen(0,'127.0.0.1');
await once(port,'listening');
const address='127.0.0.1:'+port.address().port;
port.close();
const url='http://'+address;
let server;
async function start(){
 server=spawn(binary,['serve'],{env,stdio:['ignore','ignore','inherit']});
 for(let i=0;i<100;i++){
   try{if((await fetch(url+'/health')).ok)return}catch(e){if(e.cause?.code!=='ECONNREFUSED')throw e}
   await pause(50);
 }
 throw new Error('Hub did not start.');
}
async function stop(){
 if(server && server.exitCode===null && server.signalCode===null){server.kill('SIGINT');await once(server,'exit')}
}
after(async()=>{await stop();rmSync(dir,{recursive:true,force:true})});

test('two hosts, one browser, restart and revocation',async()=>{
 admin('setup','--url',url,'--listen',address);
 await start();
 async function attach(name,kind){
  const code=admin('pair');
  const c=await pair(url,code,name,kind);
  const client=connect(c);
  await assert.rejects(client.state(),{status:409});
  const pending=JSON.parse(admin('status')).Devices.find(d=>d.ID===c.id);
  assert.equal(pending.Fingerprint,await fingerprint(c.key));
  await assert.rejects(pair(url,code,'reuse',kind),{status:400});
  admin('approve',c.id);
  assert.deepEqual((await client.state()).peers,[]);
  return {c,client};
 }
 const a=await attach('one','host'), b=await attach('two','host'), phone=await attach('phone','browser');
 for(const {c} of [a,b,phone])admin('grant',c.id,'work','full');
 admin('grant',a.c.id,'private','full');
 const self=await b.client.state();
 assert.equal(self.peers.length,2);
 assert.deepEqual(self.peers.find(p=>p.id===a.c.id).projects,{work:'full'});
 const profile={description:'Test host',tags:['linux'],platform:'Linux ARM64',endpoints:[{project:'work',address:'qa',title:'Tester',capabilities:['ask']}]};
 await b.client.publish(profile);
 const request={to:b.c.id,source:'owner',target:'qa',kind:'ask',project:'work',body:{title:'Private test',text:'SYNTHETIC_PRIVATE_MARKER'}};
 await assert.rejects(a.client.send({...request,target:'not-advertised'}),{status:403});
 await assert.rejects(a.client.send({...request,project:'private'}));
 const sent=await a.client.send(request);
 assert.ok(sent.thread);
 assert.equal((await phone.client.inbox()).length,0);
 await stop();
 assert.ok(!readFileSync(join(env.SWITCHBOARD_DATA,'hub.db')).includes(request.body.text));
 await start();
 const [got]=await b.client.inbox();
 assert.deepEqual(got.body,request.body);
 assert.equal(got.delivered,false);
 assert.deepEqual(await b.client.inbox(got.seq),[]);
 await b.client.ack([got.id]);
 assert.equal((await a.client.inbox())[0].delivered,true);
 const reply=await b.client.send({to:a.c.id,source:'qa',target:'owner',project:'work',thread:got.thread,kind:'result',body:{title:'Result',text:'done'}});
 assert.equal((await a.client.inbox(got.seq))[0].thread,sent.id);
 assert.equal(reply.thread,got.thread);
 await a.client.send({...request,to:phone.c.id,target:'owner',kind:'decision'});
 assert.equal((await phone.client.inbox()).length,1);
 admin('block',a.c.id,phone.c.id);
 assert.deepEqual(await phone.client.inbox(),[]);
 assert.equal((await a.client.state()).peers.length,1);
 await assert.rejects(a.client.send({...request,to:phone.c.id,target:'owner',kind:'decision'}));
 admin('unblock',a.c.id,phone.c.id);
 assert.equal((await a.client.state()).peers.length,2);
 await a.client.send({...request,to:phone.c.id,target:'owner',kind:'decision'});
 admin('grant',phone.c.id,'work','read');
 await assert.rejects(phone.client.send(request),{status:403});
 admin('grant',phone.c.id,'work','off');
 assert.deepEqual(await phone.client.inbox(),[]);
 admin('lock');
 await assert.rejects(a.client.state(),{status:503});
 admin('unlock');
 admin('pause',b.c.id);
 await assert.rejects(b.client.state(),{status:403});
 admin('resume',b.c.id);
 assert.equal((await b.client.inbox()).length,1);
 admin('revoke',b.c.id);
 await assert.rejects(b.client.state(),{status:401});
 const backup=admin('backup');
 const restored={env:{...env,SWITCHBOARD_DATA:join(dir,'restore')}};
 execFileSync(binary,['restore',backup],restored);
 assert.equal(JSON.parse(execFileSync(binary,['status'],restored)).Locked,true);
});
