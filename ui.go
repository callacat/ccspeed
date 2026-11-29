package main

// ui.html：内嵌 Web 控制台单页（原生 fetch，零 JS 依赖）。
const uiHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>ccspeed 控制台</title>
<style>
:root{--bg:#12141a;--card:#1a1d26;--line:#2a2f3d;--fg:#e6e9f0;--mut:#8b93a7;--acc:#4f8cff;--ok:#3fbf6f;--warn:#e6a23c;--pill:#222233;--sub:#151824;--input:#11141b;--logbg:#0d0f14;--logfg:#b9c2d4;--okbd:#26543a;--warnbd:#5b4526}
:root[data-theme="light"]{--bg:#f4f6fa;--card:#ffffff;--line:#d8dee9;--fg:#1b2230;--mut:#5a6478;--acc:#2563eb;--ok:#12805c;--warn:#a16207;--pill:#eef1f7;--sub:#eef1f7;--input:#ffffff;--logbg:#f7f8fb;--logfg:#3a4254;--okbd:#9fd8bf;--warnbd:#e6cf9a}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,"PingFang SC","Microsoft YaHei",sans-serif}
header{padding:14px 20px;border-bottom:1px solid var(--line);display:flex;align-items:center;gap:14px;flex-wrap:wrap}
header h1{font-size:16px;margin:0;font-weight:600}
.pill{padding:3px 10px;border-radius:999px;background:var(--pill);font-size:12px;color:var(--mut);border:1px solid var(--line)}
.pill.ok{color:var(--ok);border-color:var(--okbd)}
.pill.warn{color:var(--warn);border-color:var(--warnbd)}
#node{color:var(--acc)}
main{padding:20px;max-width:1100px;margin:0 auto;display:grid;gap:16px;grid-template-columns:1fr 1fr}
.card{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:14px 16px}
.card h2{margin:0 0 10px;font-size:13px;color:var(--mut);font-weight:600;letter-spacing:.05em}
.card.wide{grid-column:1/-1}
label{display:block;font-size:12px;color:var(--mut);margin:8px 0 4px}
input{width:100%;background:var(--input);border:1px solid var(--line);color:var(--fg);border-radius:6px;padding:7px 9px;font:inherit}
input:focus{outline:none;border-color:var(--acc)}
button{background:var(--acc);border:0;color:#fff;border-radius:6px;padding:7px 14px;font:inherit;cursor:pointer}
button.ghost{background:transparent;border:1px solid var(--line);color:var(--fg)}
button.sm{padding:3px 9px;font-size:12px}
.row{display:flex;gap:8px;align-items:center;flex-wrap:wrap}
.grow{flex:1}
.hint{font-size:12px;color:var(--mut);margin-top:8px}
.groups{display:grid;align-items:start;gap:12px;grid-template-columns:repeat(auto-fill,minmax(240px,1fr))}
.group{border:1px solid var(--line);border-radius:8px;overflow:hidden}
.group>summary{padding:8px 10px;background:var(--sub);cursor:pointer;font-weight:600;font-size:13px;list-style:none}
.group>summary::-webkit-details-marker{display:none}
.node{display:flex;align-items:center;gap:8px;padding:7px 10px;border-top:1px solid var(--line);font-size:12px}
.node .n{min-width:0;flex:1;line-height:1.35}
.node .n .nm{color:var(--fg);font-weight:500;overflow-wrap:anywhere}
.node .n .ad{color:var(--mut);font-size:11px;overflow-wrap:anywhere}
.node.cur .n{color:var(--acc)}
.node .ms{color:var(--mut);font-variant-numeric:tabular-nums;min-width:56px;text-align:right}
pre#logs{background:var(--logbg);border:1px solid var(--line);border-radius:8px;padding:10px;height:220px;overflow:auto;font:12px/1.6 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;color:var(--logfg);white-space:pre-wrap;word-break:break-all;margin:0}
.toast{position:fixed;right:16px;bottom:16px;background:var(--card);border:1px solid var(--acc);color:var(--fg);padding:10px 14px;border-radius:8px;box-shadow:0 6px 24px #0008;display:none;max-width:380px}
.toast.show{display:block}
.spin{display:inline-block;width:12px;height:12px;border:2px solid var(--mut);border-top-color:transparent;border-radius:50%;animation:r 1s linear infinite;vertical-align:-2px}
@keyframes r{to{transform:rotate(360deg)}}
.kv{display:grid;grid-template-columns:auto 1fr;gap:4px 12px;font-size:13px}
@media (max-width: 720px){
  .kv{grid-template-columns:76px 1fr;gap:8px 12px;font-size:14px}
  .kv dt{color:var(--mut);font-weight:500}
  .kv dd{margin:0;padding:0;border:0}
  header{gap:8px}
  .pill{font-size:11px;padding:2px 8px}
  main{padding:12px;gap:12px;grid-template-columns:1fr}
  .card{padding:12px}
  .groups{grid-template-columns:1fr}
  .node{font-size:13px;padding:8px 10px}
  button.sm{padding:5px 10px;font-size:12px}
}
.kv dt{color:var(--mut)}
.kv dd{margin:0;font-variant-numeric:tabular-nums;word-break:normal;overflow-wrap:anywhere}
</style>
<script>try{var _t=localStorage.getItem('theme');if(_t!=='light'&&_t!=='dark')_t=matchMedia('(prefers-color-scheme: light)').matches?'light':'dark';document.documentElement.dataset.theme=_t}catch(e){document.documentElement.dataset.theme='dark'}</script>
</head>
<body>
<header>
  <h1>ccspeed 控制台</h1>
  <span class="pill" id="pill-listen">listen …</span>
  <span class="pill" id="pill-auth">SOCKS5 无鉴权</span>
  <span class="pill" id="pill-rot">固定节点</span>
  <span class="pill" id="pill-ver" title="检查更新中…">v…</span>
  <button class="ghost sm" id="btn-theme" title="切换深浅色" style="margin-left:auto">☀</button>
</header>

<main>
  <section class="card">
    <h2>状态</h2>
    <dl class="kv" id="status">
      <dt>节点</dt><dd id="node">加载中…</dd>
      <dt>名称</dt><dd id="node_name">—</dd>
      <dt>分组</dt><dd id="node_group">—</dd>
      <dt>延迟</dt><dd id="latency">未测</dd>
      <dt>候选节点</dt><dd id="nodes_count">—</dd>
      <dt>节点来源</dt><dd id="nodes_source">—</dd>
      <dt>UDP 网关</dt><dd id="udp_node">—</dd>
    </dl>
    <div class="row" style="margin-top:10px">
      <button class="ghost sm" id="btn-refresh">刷新</button>
      <button class="ghost sm" id="btn-refast">重新测速选最快</button>
    </div>
  </section>

  <section class="card">
    <h2>凭据 / 控制台端口</h2>
    <div id="cred-state" class="hint">凭据状态检查中…</div>
    <label>Authorization（api_auth）</label>
    <input id="f-auth" placeholder="留空则不修改；当前未设置时填写" autocomplete="off">
    <label>comm（api_comm）</label>
    <input id="f-comm" placeholder="留空则不修改；当前未设置时填写" autocomplete="off">
    <label>SOCKS5 用户名（留空 = 关闭鉴权）</label>
    <input id="f-suser" autocomplete="off">
    <label>SOCKS5 口令</label>
    <input id="f-spass" type="password" autocomplete="new-password">
    <label>节点订阅 URL（可选，重启生效）</label>
    <input id="f-nodesurl" placeholder="https://example.com/nodes.json —— 支持 [&quot;ip:port&quot;] 或 [{addr,name}]">
    <div class="hint">订阅成功则完全替代内置节点与 API 拉取；失败自动回退，不影响使用</div>
    <label>上游 SOCKS5（可选，重启生效）</label>
    <input id="f-upstream" placeholder="socks5://user:pass@host:port —— 填了全部 TCP 走上游，UDP 不可用">
    <div class="hint">用于对接 ourplay-gw 等自建网关；留空 = CC 节点模式。清空并重启即恢复</div>
    <label>控制台端口（重启生效）</label>
    <input id="f-web" placeholder="127.0.0.1:28981">
    <div class="row" style="margin-top:12px">
      <button id="btn-save">保存</button>
      <span class="hint grow">API 凭据与 Web 端口需重启进程；SOCKS5 鉴权即时生效</span>
    </div>
    <div class="hint" id="save-note"></div>
  </section>

  <section class="card wide">
    <h2>节点 <span id="nodes-hint" class="pill"></span></h2>
    <div class="groups" id="groups"><div class="hint">首次拉取节点约 10–30s，请稍候…</div></div>
  </section>

  <section class="card wide">
    <h2>日志 <span class="pill" id="logs-tail">tail 200</span></h2>
    <pre id="logs">…</pre>
  </section>
</main>

<div class="toast" id="toast"></div>

<script>
const $=id=>document.getElementById(id);
function toast(msg){const t=$('toast');t.textContent=msg;t.classList.add('show');clearTimeout(t._t);t._t=setTimeout(()=>t.classList.remove('show'),3200)}
async function jget(p){const r=await fetch(p);if(!r.ok)throw new Error(p+' -> '+r.status);return r.json()}
function themeIcon(){const b=$('btn-theme');if(b)b.textContent=document.documentElement.dataset.theme==='light'?'🌙':'☀'}
$('btn-theme').onclick=()=>{const t=document.documentElement.dataset.theme==='light'?'dark':'light';document.documentElement.dataset.theme=t;try{localStorage.setItem('theme',t)}catch(e){}themeIcon()};
themeIcon();
async function refreshStatus(){
  try{
    const s=await jget('/api/status');
    $('pill-listen').textContent='listen '+s.listen;
    $('pill-listen').className='pill ok';
    $('pill-auth').textContent=s.socks_auth?'SOCKS5 需鉴权':'SOCKS5 无鉴权';
    $('pill-auth').className='pill '+(s.socks_auth?'ok':'warn');
    $('pill-rot').textContent=s.rotating?'每连接随机':'固定节点';
    $('node').textContent=s.node||'-';
    $('node_name').textContent=s.node_name||'-';
    $('node_group').textContent=s.node_group||'-';
    $('latency').textContent=s.latency_ms?s.latency_ms+' ms':'未测';
    $('nodes_count').textContent=s.nodes;
    const srcMap={builtin:'内置节点池',subscription:'自定义订阅',api:'CC API（你的凭据）'};
    $('nodes_source').textContent=srcMap[s.nodes_source]||s.nodes_source||'-';
    if(s.cred_state==='invalid')$('cred_state_hint')&&($('cred_state_hint').textContent='凭据无效：'+s.cred_error+'（已回退内置节点）');
    $('udp_node').textContent=s.udp_node||'-';
  }catch(e){$('pill-listen').textContent='离线';$('pill-listen').className='pill warn'}
}
async function refreshUpdate(){
  try{
    const u=await jget('/api/update');
    const pill=$('pill-ver');
    const cur='v'+String(u.current||'').replace(/^v/i,'');
    if(!u.has_update||!u.latest){
      pill.textContent=cur;
      pill.title=u.latest?'已是最新版本':'未能获取最新版本（不影响使用）';
      return;
    }
    const latest='v'+String(u.latest).replace(/^v/i,'');
    pill.textContent='';
    pill.append(cur+' → ');
    if(/^https?:\/\//.test(u.url||'')){
      const a=document.createElement('a');
      a.href=u.url;a.target='_blank';a.rel='noopener noreferrer';
      a.textContent=latest;a.style.color='var(--acc)';a.style.textDecoration='none';
      pill.appendChild(a);pill.title='有新版本 '+latest+'，点击查看';
    }else{
      pill.append(latest);pill.title='有新版本 '+latest;
    }
  }catch(e){}
}
let nodesSig='';
const latCache={};
async function refreshNodes(force){
  try{
    const list=await jget('/api/nodes');
    const sig=JSON.stringify(list.map(n=>n.addr+'|'+n.name+'|'+n.group));
    $('nodes-hint').textContent=list.length+' 个';
    // 无变化不重绘：重绘会重建 details，把用户展开的选择框收起
    if(!force && sig===nodesSig) return;
    nodesSig=sig;
    const openGroups=new Set(Array.from(document.querySelectorAll('details.group[open]')).map(d=>d.dataset.g));
    const g={};
    for(const n of list){(g[n.group]=g[n.group]||[]).push(n)}
    const box=$('groups');
    if(!list.length){box.innerHTML='<div class="hint">无节点</div>';return}
    box.innerHTML='';
    for(const grp of Object.keys(g).sort()){
      const d=document.createElement('details');
      d.className='group';
      d.dataset.g=grp;
      if(openGroups.has(grp)) d.open=true;
      const sum=document.createElement('summary');
      sum.textContent=grp+' ('+g[grp].length+')';
      d.appendChild(sum);
      for(const nd of g[grp]){
        const row=document.createElement('div');
        row.className='node'+(nd.addr===window.cur?' cur':'');
        const n=document.createElement('span');n.className='n';
        const nm=document.createElement('div');nm.className='nm';nm.textContent=nd.name;
        const ad=document.createElement('div');ad.className='ad';ad.textContent=nd.addr;
        n.append(nm,ad);
        row.append(n);
        const ms=document.createElement('span');ms.className='ms';
        const lc=latCache[nd.addr];
        ms.textContent=lc?(lc.ok?lc.ms+' ms':'超时'):'—';
        if(lc&&!lc.ok)ms.style.color='var(--warn)';
        row.appendChild(ms);
        const pb=document.createElement('button');
        pb.className='ghost sm';pb.textContent='测速';
        pb.onclick=()=>probeNode(nd.addr,pb,ms);
        row.appendChild(pb);
        const b=document.createElement('button');
        b.className='sm';b.textContent='选用';
        b.onclick=()=>selectNode(nd.addr,b);
        row.appendChild(b);
        d.appendChild(row);
      }
      box.appendChild(d);
    }
    $('nodes-hint').textContent=list.length+' 个';
  }catch(e){const d=document.createElement('div');d.className='hint';d.textContent='节点加载失败：'+e.message;$('groups').replaceChildren(d)}
}
async function selectNode(addr,btn){
  btn.disabled=true;const old=btn.textContent;btn.textContent='切…';
  try{
    const r=await fetch('/api/select',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({addr})});
    const d=await r.json();
    if(!r.ok)throw new Error(d.error||r.status);
    window.cur=addr;if(d.latency_ms)latCache[addr]={ok:true,ms:d.latency_ms};toast('已切到 '+addr+'（'+(d.latency_ms||'?')+' ms）；老连接不受影响');
    refreshStatus();refreshNodes(true);
  }catch(e){toast('切换失败：'+e.message)}
  finally{btn.disabled=false;btn.textContent=old}
}
async function probeNode(addr,btn,el){
  btn.disabled=true;const old=btn.textContent;btn.textContent='测速中';
  el.textContent='';el.innerHTML='<span class="spin"></span>';el.style.color='';
  try{
    const d=await jget('/api/latency?addr='+encodeURIComponent(addr));
    if(d.ok){latCache[addr]={ok:true,ms:d.latency_ms};el.textContent=d.latency_ms+' ms';el.style.color='var(--ok)'}
    else{latCache[addr]={ok:false};el.textContent='超时';el.style.color='var(--warn)'}
  }catch(e){latCache[addr]={ok:false};el.textContent='失败';el.style.color='var(--warn)'}
  finally{btn.disabled=false;btn.textContent=old}
}
async function refast(){
  try{
    const list=await jget('/api/nodes');
    if(!list.length){toast('无节点');return}
    toast('重新测速 '+list.length+' 个节点，约 10–30s…');
    let best=null,bestD=1e18;
    for(const n of list){
      const t0=Date.now();
      try{
        const r=await fetch('/api/select',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({addr:n.addr})});
        const d=await r.json();
        const ms=d.latency_ms||(Date.now()-t0);
        if(ms&&ms<bestD){bestD=ms;best=n.addr}
      }catch(e){}
    }
    if(best){const r=await fetch('/api/select',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({addr:best})});toast('最快 '+best+' ('+bestD+' ms)')}
    else toast('未能选出可用节点');
    refreshStatus();refreshNodes(true);
  }catch(e){toast('测速失败：'+e.message)}
}
async function refreshLogs(){
  try{const d=await jget('/api/logs');$('logs').textContent=(d.lines||[]).join('\n')}catch(e){}
}
async function refreshConfig(){
  try{
    const c=await jget('/api/config');
    $('cred-state').textContent=(c.api_auth_set?'API 凭据已设置':'API 凭据未设置 — 首次使用请在下方填写')+(c.from_file?'（来源：配置文件）':'（来源：flag/env）')+' · 路径 '+c.config_path;
    $('f-web').value=c.web_addr||'127.0.0.1:28981';
    if(c.nodes_url!==undefined)$('f-nodesurl').value=c.nodes_url||'';
    if(c.upstream!==undefined)$('f-upstream').value=c.upstream||'';
  }catch(e){}
}
async function saveCfg(){
  const body={
    api_auth:$('f-auth').value.trim(),
    api_comm:$('f-comm').value.trim(),
    socks_user:$('f-suser').value.trim(),
    socks_pass:$('f-spass').value,
    web_addr:$('f-web').value.trim(),
    nodes_url:$('f-nodesurl').value.trim(),
    upstream:$('f-upstream').value.trim()
  };
  try{
    const r=await fetch('/api/config',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});
    const d=await r.json();
    if(!r.ok)throw new Error(d.error||r.status);
    $('save-note').textContent='已保存 '+d.saved+'：'+d.note;
    $('f-auth').value='';$('f-comm').value='';$('f-spass').value='';
    toast('已保存');refreshConfig();refreshStatus();
  }catch(e){toast('保存失败：'+e.message)}
}
$('btn-refresh').onclick=()=>{refreshStatus();refreshNodes(true);refreshLogs();refreshUpdate()};
$('btn-refast').onclick=refast;
$('btn-save').onclick=saveCfg;
refreshStatus();refreshNodes(true);refreshConfig();refreshLogs();refreshUpdate();
setInterval(()=>{refreshStatus();refreshLogs()},3000);
setInterval(()=>refreshNodes(),15000);
</script>
</body>
</html>
`
