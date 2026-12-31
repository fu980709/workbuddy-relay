// Run with node --test web/index.test.mjs. No browser profile, disk archive or backend is used.
import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {setImmediate} from 'node:timers/promises';

const html=readFileSync(new URL('index.html',import.meta.url),'utf8');
const script=html.split('<script>')[1].split('</script>')[0];

class Element {
  textContent='';value='';hidden=false;disabled=false;checked=false;open=false;
  children=[];handlers={};
  classList={add(){},remove(){},toggle(){},contains(){return false}};
  append(...items){this.children.push(...items)}
  replaceChildren(...items){this.children=items}
  setAttribute(k,v){this[k]=v}
  addEventListener(event,fn){this.handlers[event]=fn}
  dispatch(event){return this.handlers[event]?.({})}
  click(){if(!this.disabled)return this.dispatch('click')}
  showModal(){this.open=true}
  close(){this.open=false;this.dispatch('close')}
}
function gate(){
  let release;
  const promise=new Promise(resolve=>release=resolve);
  return {promise,release};
}
function response(data,status=200){return {status,ok:status===200,json:async()=>structuredClone(data)}}
async function setup(){
  const nodes=new Map();
  for(const [,id] of html.matchAll(/\bid="([^"]+)"/g))nodes.set(id,new Element());
  const el=id=>nodes.get(id);
  const document=Object.assign(new Element(),{
    getElementById:el,createElement:()=>new Element(),createDocumentFragment:()=>new Element(),
    createElementNS:()=>new Element(),body:new Element()
  });
  const calls=[],stub={},copied=[];
  const state={installed:true,upgrade:false,root:'测试目录',version:'测试',projects:[
    {name:'项目一',path:'测试/一',id:'p1',sessions:['A','B','C'].map(id=>({id,title:id,updated:'2026-01-01 10:11:12',count:1,tick:1}))},
    {name:'项目二',path:'测试/二',id:'p2',sessions:[{id:'X',title:'X',updated:'2026-01-01 10:11:12',count:1,tick:1}]}
  ]};
  const data=Object.fromEntries(['A','B','C','X'].map(id=>[id,{note:'初稿'+id,progress:'进度'+id,messages:[{role:'user',text:'项目内容'+id}]}]));
  function setNote(id,note){
    data[id].note=note;
    state.projects.flatMap(p=>p.sessions).find(s=>s.id===id).tick++;
  }
  async function fetch(url,req){
    const body=JSON.parse(req.body),{action,session}=body;
    calls.push(body);
    if(stub[action])return stub[action](body);
    switch(action){
      case 'state':return response(state);
      case 'detail':return response(data[session]);
      case 'note':
        if(body.baseNote!==data[session].note)return response({error:'其他窗口有更新'},409);
        setNote(session,body.note);
        return response({ok:true,note:body.note});
      case 'install':case 'uninstall':
        state.installed=action==='install';state.upgrade=false;
        return response({ok:true});
      default:throw Error(action);
    }
  }
  const sandbox={document,window:new Element(),location:{hash:'#mock'},fetch,
    setTimeout(){},clearTimeout(){},setInterval(){},AbortController,
    navigator:{clipboard:{writeText:async v=>copied.push(v)}}};
  const ui=runInNewContext(script+'\n;({refresh,choose:i=>select(snapshot.projects[0],snapshot.projects[0].sessions[i])})',sandbox);
  await setImmediate();
  assert.equal(el('sessionTitle').textContent,'A');
  return {...ui,el,document,calls,stub,copied,state,data,setNote,
    edit:value=>{el('note').value=value;el('note').dispatch('input')},
    confirm:()=>{el('confirm').checked=true;el('confirm').dispatch('change');return el('apply').click()}
  };
}

test('reverting a note while saving remains a new draft and uses the saved server value',async()=>{
  const s=await setup(),g=gate();
  s.edit('待处理');
  s.stub.note=async req=>{
    assert.equal(req.baseNote,'初稿A');
    await g.promise;
    s.setNote('A','处理后');return response({ok:true,note:'处理后'});
  };
  const save=s.el('saveNote').click();
  s.edit('初稿A');g.release();await save;
  assert.equal(s.el('note').value,'初稿A');
  assert.equal(s.el('saveNote').disabled,false);
  delete s.stub.note;
  await s.el('saveNote').click();
  assert.equal(s.data.A.note,'初稿A');
  assert.equal(s.el('draftButton').hidden,true);
});

test('server conflict preserves the draft, requires a choice, and lets the user accept either side',async()=>{
  const s=await setup();
  s.edit('我修改的');s.setNote('A','其他窗口');
  await s.el('saveNote').click();
  assert.equal(s.el('conflict').hidden,false);
  assert.equal(s.el('remoteNote').textContent,'其他窗口');
  assert.equal(s.el('note').value,'我修改的');
  assert.equal(s.el('saveNote').disabled,true);
  s.el('keepDraft').click();await s.el('saveNote').click();
  assert.equal(s.data.A.note,'我修改的');
  s.edit('第二次编辑');s.setNote('A','另一份更新');await s.refresh();
  assert.equal(s.el('saveNote').disabled,true);
  s.el('useRemote').click();
  assert.equal(s.el('note').value,'另一份更新');
  assert.equal(s.el('copyPrompt').disabled,false);
});

test('a delayed selection cannot replace a newer selection or its continuation text',async()=>{
  const s=await setup(),g=gate();
  s.stub.detail=async req=>{if(req.session==='B')await g.promise;return response(s.data[req.session])};
  const old=s.choose(1);await s.choose(2);g.release();await old;
  assert.equal(s.el('sessionTitle').textContent,'C');
  assert.equal(s.el('quickTip').hidden,true);
  await s.el('copyPrompt').click();
  assert.match(s.copied[0],/进度C/);assert.doesNotMatch(s.copied[0],/进度B/);
});

test('missing selection does not jump across projects, and draft text remains retrievable',async()=>{
  const s=await setup();s.edit('保留此内容');
  const original=s.state.projects.shift();await s.refresh();
  assert.equal(s.el('waiting').hidden,false);
  assert.ok(!s.calls.some(c=>c.project==='p2'));
  s.el('draftButton').click();
  assert.equal(s.el('draftText').value,'保留此内容');
  s.el('closeDrafts').click();
  s.state.projects.unshift(original);await s.refresh();
  assert.equal(s.el('note').value,'保留此内容');
});

test('failed detail refresh disables stale handoff until a successful reload',async()=>{
  const s=await setup();
  s.stub.detail=()=>response({error:'读取失败'},400);
  s.setNote('A','新进度');await s.refresh();
  assert.equal(s.el('copyPrompt').disabled,true);
  delete s.stub.detail;await s.refresh();
  await s.el('copyPrompt').click();
  assert.match(s.copied[0],/新进度/);
});

test('the UI can be suspended and restored without losing drafts',async()=>{
  const s=await setup();s.edit('待办事项');
  s.stub.state=()=>response({error:'服务关闭'},403);
  await s.refresh();
  assert.equal(s.el('saveNote').disabled,true);
  delete s.stub.state;
  s.document.dispatch('visibilitychange');await setImmediate();
  assert.equal(s.el('saveNote').disabled,false);
  assert.equal(s.el('note').value,'待办事项');
});

test('legacy plugin upgrade and disable require separate confirmation',async()=>{
  for(const stop of [false,true]){
    const s=await setup();s.state.upgrade=true;await s.refresh();
    s.el('settings').click();
    assert.equal(s.el('oldVersion').hidden,false);
    assert.equal(s.el('apply').textContent,'升级归档插件');
    if(stop)s.el('oldVersion').click();
    assert.equal(s.el('apply').disabled,true);
    await s.confirm();
    assert.equal(s.state.upgrade,false);
    assert.equal(s.state.installed,!stop);
  }
});

test('configuration change in another window invalidates the pending action',async()=>{
  const s=await setup();
  s.el('settings').click();
  s.state.installed=false;await s.refresh();
  await s.confirm();
  assert.equal(s.el('apply').disabled,true);
  assert.ok(!s.calls.some(c=>c.action==='uninstall'));
});

test('saving one task while switching to another does not touch the new selection or its draft',async()=>{
  const s=await setup(),g=gate();
  s.stub.note=async req=>{
    await g.promise;s.setNote(req.session,req.note);return response({ok:true,note:req.note});
  };
  s.edit('A 的改动');
  const save=s.el('saveNote').click();
  await s.choose(1);
  s.edit('B 的改动');
  g.release();await save;
  assert.equal(s.el('sessionTitle').textContent,'B');
  assert.equal(s.el('note').value,'B 的改动');
  assert.equal(s.data.A.note,'A 的改动');
  assert.equal(s.data.B.note,'初稿B');
  assert.equal(s.el('saveNote').disabled,false);
});

test('late poll responses cannot replace a newer manual refresh',async()=>{
  const s=await setup(),g=gate(),frozen=structuredClone(s.state);
  s.stub.state=async()=>{await g.promise;return response(frozen)};
  const poll=s.refresh();
  delete s.stub.state;
  s.state.installed=false;
  await s.refresh(true);
  g.release();await poll;
  assert.equal(s.el('indicator').textContent,'未启用');
  assert.equal(s.el('quickTip').hidden,true);
});
