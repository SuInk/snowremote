package host

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"

	"anyremote/internal/protocol"
)

//go:embed touch_icon.png
var touchIconPNG []byte

func (s *Server) checkMobilePIN(r *http.Request) bool {
	got := strings.TrimSpace(r.Header.Get("X-AnyRemote-PIN"))
	if got == "" {
		got = strings.TrimSpace(r.URL.Query().Get("pin"))
	}
	return s.auth.CheckPairingCode(got)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) registerMobileStandaloneRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		_, _ = w.Write([]byte(`{"name":"AnyRemote","short_name":"AnyRemote","start_url":"/","display":"standalone","orientation":"portrait","background_color":"#0d0e11","theme_color":"#0d0e11","icons":[{"src":"/apple-touch-icon.png","sizes":"180x180","type":"image/png"}]}`))
	})

	mux.HandleFunc("/apple-touch-icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(touchIconPNG)
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(touchIconPNG)
	})

	mux.HandleFunc("/api/mobile/verify", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "配对口令错误"})
			return
		}
		writeJSON(w, http.StatusOK, s.HostInfo())
	})

	mux.HandleFunc("/api/mobile/unlock", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		var body struct {
			Password   string `json:"password"`
			VerifyOnly bool   `json:"verify_only"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		res := s.UnlockWithPassword(body.Password, body.VerifyOnly)
		if !body.VerifyOnly && res.Success {
			s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("/api/mobile/threads", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		writeJSON(w, http.StatusOK, protocol.AgentThreadListPayload{Threads: s.agents.ListThreads()})
	})

	mux.HandleFunc("/api/mobile/thread", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		snap, err := s.agents.ReadThread(r.URL.Query().Get("id"))
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, snap)
	})

	mux.HandleFunc("/api/mobile/send", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		var req protocol.SendAgentPromptRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		ack, err := s.agents.SendPrompt(req)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, ack)
	})

	mux.HandleFunc("/api/mobile/diff", func(w http.ResponseWriter, r *http.Request) {
		if !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		writeJSON(w, http.StatusOK, s.agents.InspectGitDiff(r.URL.Query().Get("workspace")))
	})

	mux.HandleFunc("/api/mobile/git-action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !s.checkMobilePIN(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		var req protocol.GitFileActionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		diff, err := s.agents.ApplyGitAction(req)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, diff)
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(iosStandaloneHTML))
	})
}

const iosStandaloneHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no, viewport-fit=cover">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">
<meta name="apple-mobile-web-app-title" content="AnyRemote">
<meta name="theme-color" content="#0d0e11">
<link rel="manifest" href="/manifest.json">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<title>AnyRemote</title>
<style>
:root{--bg:#0d0e11;--surface:#18191e;--surface2:#22242b;--border:rgba(255,255,255,0.09);--text:#f3f4f6;--muted:#9ca3af;--accent:#3b82f6;--green:#22c55e;--amber:#f59e0b;--red:#ef4444}
*{box-sizing:border-box;-webkit-tap-highlight-color:transparent}
html,body{margin:0;padding:0;height:100%;width:100%;background:var(--bg);color:var(--text);font-family:-apple-system,BlinkMacSystemFont,"SF Pro Text",sans-serif;overflow:hidden}
#app{display:flex;flex-direction:column;height:100%;padding-top:env(safe-area-inset-top)}
.topbar{height:46px;padding:0 14px;display:flex;align-items:center;gap:10px;border-bottom:1px solid var(--border);background:var(--bg);flex-shrink:0}
.pill-host{display:inline-flex;align-items:center;gap:6px;padding:5px 11px;border-radius:99px;background:var(--surface);border:1px solid var(--border);font-size:13px;font-weight:600}
.dot{width:7px;height:7px;border-radius:50%;background:var(--green)}
.btn{border:1px solid var(--border);background:var(--surface);color:var(--text);border-radius:10px;padding:6px 12px;font-size:13px;font-weight:600;cursor:pointer}
.btn-primary{background:var(--accent);border-color:var(--accent);color:#fff}
.btn-danger{background:rgba(239,68,68,0.14);border-color:rgba(239,68,68,0.35);color:var(--red)}
.seg-bar{display:flex;gap:4px;padding:3px;margin:10px 14px 8px;background:var(--surface);border:1px solid var(--border);border-radius:10px;flex-shrink:0}
.seg-btn{flex:1;border:0;background:transparent;color:var(--muted);height:29px;border-radius:7px;font-size:12px;font-weight:600}
.seg-btn.active{background:var(--surface2);color:var(--text)}
.scroll{flex:1;overflow-y:auto;-webkit-overflow-scrolling:touch;padding:12px 14px 20px}
.card{background:var(--surface);border:1px solid var(--border);border-radius:14px;padding:13px 14px;margin-bottom:10px}
.row{display:flex;align-items:center;gap:10px}
.avatar{width:34px;height:34px;border-radius:9px;display:flex;align-items:center;justify-content:center;font-weight:700;font-size:14px;color:#fff;flex-shrink:0}
.badge{font-size:10.5px;font-weight:700;padding:2px 6px;border-radius:5px;background:rgba(245,158,11,0.16);color:var(--amber)}
.badge-green{background:rgba(34,197,94,0.16);color:var(--green)}
.msg-user{align-self:flex-end;max-width:84%;background:var(--accent);color:#fff;padding:10px 13px;border-radius:16px;font-size:14px;line-height:1.45;margin:0 0 12px auto;white-space:pre-wrap;word-break:break-word}
.msg-ai{background:var(--surface);border:1px solid var(--border);border-radius:14px;padding:12px 13px;margin-bottom:12px;font-size:14px;line-height:1.52}
.think-box{background:var(--bg);border-radius:8px;padding:7px 10px;margin:7px 0;font-size:12px;color:var(--muted);cursor:pointer}
.chips{display:flex;flex-wrap:wrap;gap:5px;margin:7px 0}
.chip{font-size:11px;color:var(--muted);background:var(--bg);border:1px solid var(--border);padding:3px 8px;border-radius:6px}
pre.code{background:#111216;border:1px solid var(--border);border-radius:10px;padding:10px;overflow-x:auto;font-size:12px;color:#e5e7eb;margin:8px 0}
.composer{border-top:1px solid var(--border);background:var(--surface);padding:8px 10px calc(8px + env(safe-area-inset-bottom));flex-shrink:0}
.quick-strip{display:flex;gap:6px;overflow-x:auto;padding-bottom:7px;scrollbar-width:none}
.quick-strip::-webkit-scrollbar{display:none}
.quick-pill{white-space:nowrap;border:1px solid var(--border);background:var(--bg);color:var(--text);border-radius:99px;padding:5px 11px;font-size:12px;font-weight:600}
.input-row{display:flex;gap:8px}
.input{flex:1;background:var(--bg);border:1px solid var(--border);border-radius:10px;padding:9px 12px;color:var(--text);font-size:14px;outline:none}
.tabbar{display:flex;border-top:1px solid var(--border);background:var(--surface);padding:5px 8px calc(5px + env(safe-area-inset-bottom));flex-shrink:0}
.tab{flex:1;border:0;background:transparent;color:var(--muted);height:44px;border-radius:10px;font-size:12px;font-weight:700}
.tab.active{color:var(--accent);background:rgba(59,130,246,0.11)}
.diff-body{background:#121318;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:11.5px;padding:6px 0;overflow-x:auto}
.dl{padding:1.5px 10px;white-space:pre-wrap;word-break:break-all}
.dl.add{background:rgba(34,197,94,0.17);color:#86efac}
.dl.del{background:rgba(239,68,68,0.17);color:#fca5a5}
.dl.hunk{background:rgba(59,130,246,0.14);color:#93c5fd}
.auth-wrap{flex:1;display:flex;flex-direction:column;justify-content:center;padding:28px;gap:12px}
</style>
</head>
<body>
<div id="app"></div>
<script>
const S={pin:localStorage.getItem('ar_pin')||'',macPwd:localStorage.getItem('ar_mac_pwd')||'',autoUnlock:localStorage.getItem('ar_auto_unlock')!=='0',ulkOpen:false,ulkBusy:false,ulkMsg:'',authed:false,host:null,tab:'chats',prov:'',threads:[],activeId:'',threadSnap:null,expandedThink:{},diff:{files:[],workspace:'',branch:'',is_repo:true,total_add:0,total_del:0},draft:'',commitMsg:'',note:''};
(function(){const u=new URL(location.href),p=u.searchParams.get('pin');if(p){S.pin=p.trim();localStorage.setItem('ar_pin',S.pin);u.searchParams.delete('pin');history.replaceState({},'',u.pathname+u.search)}})();
async function api(path,opts={}){const r=await fetch(path,{...opts,headers:{'Content-Type':'application/json','X-AnyRemote-PIN':S.pin,...(opts.headers||{})}});if(r.status===401){S.authed=false;render();throw new Error('unauthorized')}return r.json()}
function esc(s){return String(s||'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}
function fmtBody(md){return String(md||'').split(/` + "```" + `([\s\S]*?)` + "```" + `/g).map((p,i)=>i%2===1?'<pre class="code">'+esc(p.replace(/^[a-zA-Z0-9_-]+\n/,''))+'</pre>':'<div style="white-space:pre-wrap;word-break:break-word">'+esc(p.trim())+'</div>').join('')}
function provMeta(p){return p==='antigravity'?['Antigravity','A','#2563eb']:p==='claude'?['Claude','C','#c2613f']:p==='codex'?['Codex','X','#0f8a6a']:['Agent','AI','#52525b']}
function relTime(ts){if(!ts)return'';const d=Math.floor(Date.now()/1000)-ts;return d<45?'刚刚':d<3600?Math.floor(d/60)+'分钟前':d<86400?Math.floor(d/3600)+'小时前':Math.floor(d/86400)+'天前'}
async function doUnlockMac(pwd,save,verifyOnly){if(!pwd||S.ulkBusy)return;S.ulkBusy=true;S.ulkMsg='正在唤醒并解锁 Mac…';render();try{const res=await api('/api/mobile/unlock',{method:'POST',body:JSON.stringify({password:pwd,verify_only:!!verifyOnly})});S.ulkBusy=false;S.ulkMsg=res.message||'';if(res.success){if(save){S.macPwd=pwd;localStorage.setItem('ar_mac_pwd',pwd);localStorage.setItem('ar_auto_unlock',S.autoUnlock?'1':'0')}S.ulkOpen=false;S.host=await api('/api/mobile/verify')}else if(res.message&&res.message.indexOf('密码不正确')>=0){S.autoUnlock=false;localStorage.setItem('ar_auto_unlock','0')}}catch(e){S.ulkBusy=false;S.ulkMsg='解锁请求失败'}render()}
async function verifyAndLoad(){if(!S.pin){render();return}try{S.host=await api('/api/mobile/verify');S.authed=true;if(S.host&&S.host.screen_locked&&S.macPwd&&S.autoUnlock){doUnlockMac(S.macPwd,false,false)}await Promise.all([loadThreads(),loadDiff()])}catch(_){S.authed=false}render()}
async function loadThreads(){const d=await api('/api/mobile/threads');S.threads=d.threads||[];if(!S.diff.workspace&&S.threads[0]&&S.threads[0].workspace)S.diff.workspace=S.threads[0].workspace}
async function openThread(id,ws){S.activeId=id;if(ws)S.diff.workspace=ws;render();S.threadSnap=await api('/api/mobile/thread?id='+encodeURIComponent(id));render();const sc=document.getElementById('chat-scroll');if(sc)sc.scrollTop=sc.scrollHeight}
async function loadDiff(){S.diff=await api('/api/mobile/diff'+(S.diff.workspace?'?workspace='+encodeURIComponent(S.diff.workspace):''))}
async function sendPrompt(txt){const prompt=(txt!==undefined?txt:S.draft).trim();if(!prompt)return;S.draft='';const sum=(S.threadSnap&&S.threadSnap.summary)||{};const ack=await api('/api/mobile/send',{method:'POST',body:JSON.stringify({thread_id:S.activeId,provider:sum.provider||'',workspace:sum.workspace||S.diff.workspace||'',prompt})});S.note=ack.note||'已发送';if(S.activeId)S.threadSnap=await api('/api/mobile/thread?id='+encodeURIComponent(S.activeId));render();const sc=document.getElementById('chat-scroll');if(sc)sc.scrollTop=sc.scrollHeight}
async function gitAct(action,path){S.diff=await api('/api/mobile/git-action',{method:'POST',body:JSON.stringify({workspace:S.diff.workspace,action,path:path||'',commit_message:S.commitMsg})});if(action==='commit')S.commitMsg='';await loadThreads();render()}
function render(){
  const root=document.getElementById('app');
  if(!S.authed){root.innerHTML='<div class="auth-wrap"><div style="font-size:22px;font-weight:800">AnyRemote</div><div style="font-size:13px;color:var(--muted)">输入电脑端显示的 6 位配对口令：</div><input id="pin-in" class="input" type="tel" maxlength="8" placeholder="6 位数字口令" value="'+esc(S.pin)+'"><button class="btn btn-primary" style="height:42px" onclick="S.pin=document.getElementById(\'pin-in\').value.trim();localStorage.setItem(\'ar_pin\',S.pin);verifyAndLoad()">连接电脑</button></div>';return}
  let html='';
  if(S.tab==='chats'&&S.activeId){
    const sum=(S.threadSnap&&S.threadSnap.summary)||{title:'加载中…'},msgs=(S.threadSnap&&S.threadSnap.messages)||[];
    html+='<div class="topbar"><button class="btn" onclick="S.activeId=\'\';S.note=\'\';loadThreads().then(render)">‹ 会话</button><div style="flex:1;min-width:0;font-weight:700;font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">'+esc(sum.title)+'</div><button class="btn" style="color:var(--accent)" onclick="S.tab=\'diffs\';loadDiff().then(render)">变更'+(sum.changed_files?' ('+sum.changed_files+')':'')+'</button></div><div id="chat-scroll" class="scroll">';
    msgs.forEach(m=>{if(m.role==='user'){html+='<div class="msg-user">'+esc(m.text)+'</div>'}else{const thOpen=!!S.expandedThink[m.id];html+='<div class="msg-ai"><div style="font-size:11px;color:var(--muted);font-weight:700;margin-bottom:4px">'+esc(m.model||'AI 助手')+' · '+relTime(m.timestamp)+'</div>'+(m.thinking?'<div class="think-box" onclick="S.expandedThink[\''+esc(m.id)+'\']=!S.expandedThink[\''+esc(m.id)+'\'];render()">'+(thOpen?'▾ 思考过程<div style="margin-top:5px;white-space:pre-wrap">'+esc(m.thinking)+'</div>':'▸ 思考过程（点击展开）')+'</div>':'')+((m.tool_calls&&m.tool_calls.length)?'<div class="chips">'+m.tool_calls.slice(0,8).map(t=>'<span class="chip">'+esc(t.summary)+'</span>').join('')+'</div>':'')+(m.text?fmtBody(m.text):'')+'</div>'}});
    html+='</div><div class="composer"><div class="quick-strip"><button class="quick-pill" onclick="sendPrompt(\'请继续推进当前任务\')">继续推进</button><button class="quick-pill" onclick="sendPrompt(\'! go test ./...\')">! go test</button><button class="quick-pill" onclick="sendPrompt(\'! git status -sb\')">Git 状态</button><button class="quick-pill" onclick="sendPrompt(\'请简明总结目前的改动\')">总结改动</button></div>'+(S.note?'<div style="font-size:11px;color:var(--green);padding:0 2px 5px">'+esc(S.note)+'</div>':'')+'<div class="input-row"><input class="input" placeholder="发指令给 AI，或输入 ! 命令 直接执行…" value="'+esc(S.draft)+'" oninput="S.draft=this.value" onkeydown="if(event.key===\'Enter\')sendPrompt()"><button class="btn btn-primary" onclick="sendPrompt()">发送</button></div></div>';
    root.innerHTML=html;return;
  }
  html+='<div class="topbar"><div class="pill-host"><span class="dot" style="background:'+((S.host&&S.host.screen_locked)?'var(--amber)':'var(--green)')+'"></span><span>'+esc((S.host&&S.host.hostname)||'Mac')+((S.host&&S.host.screen_locked)?' · 已锁屏':'')+'</span></div><div style="flex:1"></div>'+(S.host&&S.host.can_unlock?'<button class="btn" onclick="S.ulkOpen=!S.ulkOpen;render()">'+(S.macPwd?'已存解锁':'锁屏密码')+'</button>':'')+'<button class="btn" onclick="Promise.all([api(\'/api/mobile/verify\').then(h=>S.host=h),loadThreads(),loadDiff()]).then(render)">刷新</button></div>';
  if(S.host&&S.host.can_unlock&&(S.host.screen_locked||S.ulkOpen||S.ulkMsg)){
    html+='<div style="padding:10px 14px;border-bottom:1px solid var(--border);background:var(--surface)">'+(S.ulkMsg?'<div style="font-size:12px;color:var(--amber);margin-bottom:6px">'+esc(S.ulkMsg)+'</div>':'')+((S.host.screen_locked&&S.macPwd&&!S.ulkOpen)?'<div class="row"><span style="font-size:13px;font-weight:600;flex:1">Mac 已锁屏</span><button class="btn btn-primary" onclick="doUnlockMac(S.macPwd,false,false)">一键唤醒解锁</button><button class="btn" onclick="S.ulkOpen=true;render()">改密码</button></div>':(S.ulkOpen||S.host.screen_locked)?'<div style="display:flex;flex-direction:column;gap:8px"><div class="input-row"><input id="mac-pwd-in" class="input" type="password" placeholder="输入 Mac 登录密码自动唤醒解锁…" value=""><button class="btn btn-primary" onclick="const v=document.getElementById(\'mac-pwd-in\').value;doUnlockMac(v,true,'+(!S.host.screen_locked)+')">'+(S.host.screen_locked?'保存并解锁':'验证并保存')+'</button>'+(S.macPwd?'<button class="btn btn-danger" onclick="S.macPwd=\'\';localStorage.removeItem(\'ar_mac_pwd\');S.ulkOpen=false;S.ulkMsg=\'已清除保存的密码\';render()">清除</button>':'')+'</div></div>':'')+'</div>';
  }
  if(S.tab==='chats'){
    html+='<div class="seg-bar">'+[['','全部'],['antigravity','Antigravity'],['claude','Claude'],['codex','Codex']].map(([id,lbl])=>'<button class="seg-btn '+(S.prov===id?'active':'')+'" onclick="S.prov=\''+id+'\';render()">'+lbl+'</button>').join('')+'</div>';
    const list=S.threads.filter(t=>!S.prov||t.provider===S.prov);
    html+='<div class="scroll">'+(list.length?list.map(t=>{const[pn,pm,pc]=provMeta(t.provider),wsName=(t.workspace||'').split('/').pop();return'<div class="card" onclick="openThread(\''+esc(t.thread_id)+'\',\''+esc(t.workspace||'')+'\')"><div class="row"><div class="avatar" style="background:'+pc+'">'+pm+'</div><div style="flex:1;min-width:0"><div style="display:flex;gap:6px;align-items:center"><div style="flex:1;font-weight:700;font-size:14px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">'+esc(t.title)+'</div><span style="font-size:11px;color:var(--muted)">'+relTime(t.updated_at)+'</span></div><div style="display:flex;gap:6px;align-items:center;margin-top:3px"><span style="font-size:11px;font-weight:700;color:'+pc+'">'+pn+'</span>'+(wsName?'<span style="font-size:11px;color:var(--muted)">· '+esc(wsName)+'</span>':'')+(t.changed_files?'<span class="badge">'+t.changed_files+' 处改动</span>':'')+'</div></div></div>'+(t.preview?'<div style="margin-top:8px;font-size:12.5px;color:var(--muted);display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden">'+esc(t.preview)+'</div>':'')+'</div>'}).join(''):'<div style="text-align:center;color:var(--muted);padding:48px 16px">暂无匹配的 AI 编程会话</div>')+'</div>';
  }else{
    const d=S.diff||{files:[]},wsName=(d.workspace||'默认工作区').split('/').pop();
    html+='<div style="padding:10px 14px;border-bottom:1px solid var(--border);background:var(--surface)"><div style="display:flex;align-items:center;gap:8px;margin-bottom:'+((d.files&&d.files.length)?'8px':'0')+'"><span style="font-weight:700;font-size:14px">'+esc(wsName)+'</span>'+(d.branch?'<span class="chip">'+esc(d.branch)+'</span>':'')+'<div style="flex:1"></div><span style="color:var(--green);font-size:12px;font-weight:700">+'+(d.total_add||0)+'</span><span style="color:var(--red);font-size:12px;font-weight:700">-'+(d.total_del||0)+'</span></div>'+((d.files&&d.files.length)?'<div class="input-row"><input class="input" placeholder="输入 Commit 说明…" value="'+esc(S.commitMsg)+'" oninput="S.commitMsg=this.value"><button class="btn" onclick="gitAct(\'stage_all\')">全暂存</button><button class="btn btn-primary" onclick="gitAct(\'commit\')">提交</button></div>':'')+'</div><div class="scroll">'+((d.files&&d.files.length)?d.files.map(f=>'<div class="card" style="padding:0;overflow:hidden"><div style="padding:11px 13px;display:flex;align-items:center;gap:8px"><span class="badge">'+esc(f.status)+'</span><span style="flex:1;font-weight:700;font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">'+esc(f.path)+'</span>'+(f.staged?'<span class="badge badge-green">已暂存</span>':'')+'<span style="font-size:11px;color:var(--muted)">+'+f.additions+' -'+f.deletions+'</span></div>'+((f.lines&&f.lines.length)?'<div class="diff-body">'+f.lines.slice(0,45).map(l=>'<div class="dl '+esc(l.kind)+'">'+esc(l.text)+'</div>').join('')+'</div>':'')+'<div style="display:flex;gap:8px;padding:9px 12px;border-top:1px solid var(--border)"><button class="btn btn-danger" style="flex:1" onclick="gitAct(\'discard\',\''+esc(f.path)+'\')">撤回改动</button><button class="btn btn-primary" style="flex:1.2" onclick="gitAct(\''+(f.staged?'unstage':'stage')+'\',\''+esc(f.path)+'\')">'+(f.staged?'取消暂存':'确认暂存')+'</button></div></div>').join(''):'<div style="text-align:center;color:var(--green);padding:48px 16px;font-weight:600">'+(d.is_repo?'工作区干净，暂无未提交改动':'当前目录尚未初始化 Git 仓库')+'</div>')+'</div>';
  }
  html+='<div class="tabbar"><button class="tab '+(S.tab==='chats'?'active':'')+'" onclick="S.tab=\'chats\';loadThreads().then(render)">对话 ('+S.threads.length+')</button><button class="tab '+(S.tab==='diffs'?'active':'')+'" onclick="S.tab=\'diffs\';loadDiff().then(render)">代码变更 ('+((S.diff.files&&S.diff.files.length)||0)+')</button></div>';
  root.innerHTML=html;
}
verifyAndLoad();
setInterval(()=>{if(!S.authed)return;if(S.tab==='chats'&&S.activeId){api('/api/mobile/thread?id='+encodeURIComponent(S.activeId)).then(d=>{S.threadSnap=d;render()}).catch(()=>{})}else if(S.tab==='chats'){loadThreads().then(render).catch(()=>{})}},2200);
</script>
</body>
</html>`
