"""Release checks. Only creates fake projects under a private temporary HOME."""
from pathlib import Path
import hashlib, json, os, struct, subprocess, sys, tempfile, zipfile, platform, urllib.request, plistlib
from urllib.parse import urlsplit
base=Path(sys.argv[1]).resolve()
version=plistlib.loads(Path(__file__).with_name("Info.plist").read_bytes())["CFBundleShortVersionString"]
def check_notices(z,prefix=""):
    for name in ("LICENSE","THIRD_PARTY_NOTICES.txt"):
        assert z.read(prefix+name)==Path(__file__).with_name(name).read_bytes()
with zipfile.ZipFile(base/f"WorkBuddyRelay-{version}-Source.zip") as z:
    assert z.testzip() is None
    check_notices(z,"WorkBuddyRelay/")
    for name in z.namelist():
        local=Path(__file__).parent/Path(name).relative_to("WorkBuddyRelay")
        assert local.read_bytes()==z.read(name)
for label,machine in [('x64',0x8664),('ARM64',0xaa64)]:
    with zipfile.ZipFile(base/f'WorkBuddyRelay-{version}-Windows-{label}.zip') as z:
        assert z.testzip() is None
        assert set(z.namelist())=={'WorkBuddyRelay.exe','使用说明.md','relay-handoff.zip','LICENSE','THIRD_PARTY_NOTICES.txt'}
        check_notices(z)
        exe=z.read('WorkBuddyRelay.exe')
        assert z.read('relay-handoff.zip')==(base/'relay-handoff.zip').read_bytes()
        pos=struct.unpack_from('<I',exe,60)[0]
        assert exe[:2]==b'MZ' and exe[pos:pos+4]==b'PE\0\0'
        assert struct.unpack_from('<H',exe,pos+4)[0]==machine
        assert struct.unpack_from('<H',exe,pos+24+68)[0]==2
        assert b'.rsrc' in exe and b'asInvoker' in exe and (version+'.0').encode() in exe
        print('Windows',label,'executable structure, icon resources and manifest OK')
with zipfile.ZipFile(base/'relay-handoff.zip') as z:
    assert z.testzip() is None
    assert z.read('relay-handoff/SKILL.md').startswith(b'---\nname: relay-handoff')
    assert z.read('relay-handoff/LICENSE')==Path(__file__).with_name("LICENSE").read_bytes()
with tempfile.TemporaryDirectory(prefix="Relay 模拟 O'Brien ") as temp:
    root=Path(temp).resolve()
    mac=base/f'WorkBuddyRelay-{version}-macOS.zip'
    with zipfile.ZipFile(mac) as z:
        assert z.testzip() is None
        check_notices(z)
        assert z.read('relay-handoff.zip')==(base/'relay-handoff.zip').read_bytes()
    subprocess.run(['unzip','-q',mac,'-d',root],check=True)
    app=root/'WorkBuddy Relay.app'
    binary=app/'Contents/MacOS/WorkBuddyRelay'
    assert set(subprocess.check_output(['lipo','-archs',binary],text=True).split())=={'arm64','x86_64'}
    subprocess.run(['codesign','--verify','--deep','--strict',app],check=True)
    home=root/'测试主目录'
    project=home/'演示项目'
    project.mkdir(parents=True)
    env=dict(os.environ,HOME=str(home))
    def run(*args,data=''):
        proc=subprocess.run(args,env=env,text=True,input=data,cwd=project,timeout=8,check=True,capture_output=True)
        assert not proc.stderr,proc.stderr
        return proc.stdout
    f=home/'.workbuddy/settings.json'
    f.parent.mkdir()
    f.write_text('{"unrelated":"keep"}')
    run(binary,'install')
    cfg=json.loads(f.read_text())
    assert cfg['unrelated']=='keep'
    assert '已启用 true' in run(binary,'status')
    def event(cb,sid,**kwargs):
        data=dict(session_id=sid,cwd=str(project),hook_event_name=cb,**kwargs)
        cmd=cfg['hooks'][cb][0]['hooks'][0]['command']
        return run('/bin/zsh','-c',cmd,data=json.dumps(data,ensure_ascii=False))
    assert event('UserPromptSubmit','task-a',prompt='记录项目进度，验证码：237471')==''
    event('PostToolUse','task-a',tool_name='Write',tool_input={'file_path':'进度清单.md'})
    event('Stop','task-a',last_assistant_message='已核对三条，下一步检查第五条记录。')
    reply=event('UserPromptSubmit','task-b',prompt='接续上次工作')
    payload=json.loads(reply)['hookSpecificOutput']['additionalContext']
    assert all(x in payload for x in ['进度清单.md','第五条记录','[已隐藏]']) and '237471' not in payload
    assert '已核对三条' in run(binary,'recent')
    proc=subprocess.Popen([binary,'console'],env=env,stdout=subprocess.PIPE,text=True,cwd=project)
    try:
        parts=urlsplit(proc.stdout.readline().strip())
        origin='http://'+parts.netloc
        assert parts.hostname=='127.0.0.1'
        client=urllib.request.build_opener(urllib.request.ProxyHandler({}))
        with client.open(origin+'/',timeout=4) as r:
            assert '接续 · WorkBuddy Relay' in r.read().decode()
        req=urllib.request.Request(origin+'/api',b'{"action":"state"}',headers={'Content-Type':'application/json','Origin':origin,'X-Relay-Key':parts.fragment})
        with client.open(req,timeout=4) as r:
            state=json.load(r)
        assert state['installed'] and len(state['projects'])==1 and len(state['projects'][0]['sessions'])==2 and not state['lastError']
    finally:
        proc.terminate()
        proc.wait(timeout=5)
    run(binary,'uninstall')
    assert json.loads(f.read_text())=={'unrelated':'keep'}
    assert event('UserPromptSubmit','task-c',prompt='接续上次工作')==''
    assert len(list((home/'.workbuddy-relay/archive').glob('*/*/工作进度.md')))==2
    print('macOS',platform.machine(),'signed universal bundle, hook commands, redaction, console, continuation and disable OK')

    # Optional migration check. Only execute the known old release from the local build.
    oldzip=base.parent/'WorkBuddyRelay-1.0.0'/'WorkBuddyRelay-1.0.0-macOS.zip'
    if oldzip.is_file():
        assert hashlib.sha256(oldzip.read_bytes()).hexdigest()=='f326fdffe86e7d416c64856f47bb063663e9a57bd6b249dd35aa0328ec83d3e5'
        legacy=root/'legacy'
        subprocess.run(['unzip','-q',oldzip,'-d',legacy],check=True)
        old=legacy/'WorkBuddy Relay.app/Contents/MacOS/WorkBuddyRelay'
        home=root/'升级环境'
        project=home/'月度工作'
        project.mkdir(parents=True)
        env['HOME']=str(home)
        f=home/'.workbuddy/settings.json'
        f.parent.mkdir()
        fixture={'other':123,'hooks':{'Notification':[{'hooks':[{'type':'command','command':'irrelevant-not-run'}]}]}}
        f.write_text(json.dumps(fixture))
        run(old,'install')
        cfg=json.loads(f.read_text())
        original=f.read_bytes()
        event('UserPromptSubmit','task-a',prompt='记录月度数据',generation_id='one')
        event('Stop','task-a',last_assistant_message='已核对三行',generation_id='one')
        event('UserPromptSubmit','task-a',prompt='剩余两行请复核',generation_id='two')
        archive=home/'.workbuddy-relay/archive'
        task=next(archive.glob('*/*/thread.json'))
        before=task.read_bytes()
        oldcmd=cfg['hooks']['UserPromptSubmit'][0]['hooks'][0]['command']
        assert '旧版' in run(binary,'status')
        run(binary,'install')
        assert task.read_bytes()==before
        assert Path(str(f)+'.relay-backup').read_bytes()==original
        cfg=json.loads(f.read_text())
        assert cfg['other']==123 and cfg['hooks']['Notification']==fixture['hooks']['Notification']
        for cb in ('UserPromptSubmit','Stop','PostToolUse'):
            assert len(cfg['hooks'][cb])==1
            assert ('relay-'+version) in cfg['hooks'][cb][0]['hooks'][0]['command']
        assert 'relay-1.0.0' not in f.read_text()
        assert not run('/bin/zsh','-c',oldcmd,data=json.dumps({'session_id':'old-copy','cwd':str(project),'prompt':'接续上次工作'},ensure_ascii=False))
        # Old pending user turn, legacy route, and no cwd in the new Stop callback.
        stop=cfg['hooks']['Stop'][0]['hooks'][0]['command']
        run('/bin/zsh','-c',stop,data=json.dumps({'session_id':'task-a','last_assistant_message':'核对完成，差异为零','generation_id':'two'},ensure_ascii=False))
        data=json.loads(task.read_text())
        assert data['count']==4 and data['messages'][-1]['text']=='核对完成，差异为零'
        reply=event('UserPromptSubmit','task-b',prompt='接续上次工作')
        payload=json.loads(reply)['hookSpecificOutput']['additionalContext']
        assert all(s in payload for s in ('记录月度数据','核对完成，差异为零','剩余两行请复核'))
        run(binary,'uninstall')
        assert json.loads(f.read_text())==fixture
        assert len(list(archive.glob('*/*/thread.json')))==2
        print('macOS 1.0.0 ->',version,'legacy archive, pending turn, command replacement, old handler disabled, handoff and disable OK')
    else:
        print('Previous release not present, skipped migration smoke check')
