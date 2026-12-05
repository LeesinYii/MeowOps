//go:build wxhelper

package export

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// WriteChatHTML writes the per-session pages and the session index. The inline
// data shape is consumed both by the browser page and by internal/wechat's
// importer, so the `const D=..., M=...` separator must stay intact.
func WriteChatHTML(dir string, sessions []chatSession) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(sessions))
	for _, session := range sessions {
		filename := slugify(session.Meta.Name, session.Meta.User)
		if err := writeChatPage(filepath.Join(dir, filename), session); err != nil {
			return err
		}
		kind := "私聊"
		if session.Meta.Group {
			kind = "群聊"
		}
		span := ""
		if len(session.Meta.Start) >= 10 && len(session.Meta.End) >= 10 {
			span = session.Meta.Start[:10] + " ~ " + session.Meta.End[:10]
		}
		rows = append(rows, map[string]any{
			"name": session.Meta.Name, "u": session.Meta.User, "kind": kind,
			"n": session.Meta.Count, "span": span, "file": filename,
		})
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	total := 0
	for _, session := range sessions {
		total += session.Meta.Count
	}
	sub := formatInt(len(rows)) + " 个会话 · 合计 " + formatInt(total) + " 条消息"
	doc := strings.NewReplacer("__ROWS__", string(payload), "__SUB__", htmlEscape(sub)).Replace(chatIndexHTML)
	return os.WriteFile(filepath.Join(dir, "index.html"), []byte(doc), 0o600)
}

func writeChatPage(path string, session chatSession) error {
	if !strings.HasSuffix(path, ".html") {
		path += ".html"
	}
	data, err := json.Marshal(session.Messages)
	if err != nil {
		return err
	}
	meta, err := json.Marshal(session.Meta)
	if err != nil {
		return err
	}
	labels, err := json.Marshal(chatKindLabels)
	if err != nil {
		return err
	}
	kind := "私聊"
	if session.Meta.Group {
		kind = "群聊"
	}
	span := ""
	if len(session.Meta.Start) >= 10 && len(session.Meta.End) >= 10 {
		span = session.Meta.Start[:10] + " ~ " + session.Meta.End[:10]
	}
	doc := strings.NewReplacer(
		"__NAME__", htmlEscape(session.Meta.Name),
		"__KIND__", kind,
		"__N__", formatInt(session.Meta.Count),
		"__SPAN__", htmlEscape(span),
		"__META__", string(meta),
		"__KLABEL__", string(labels),
		"__DATA__", string(data),
	).Replace(chatPageHTML)
	return os.WriteFile(path, []byte(doc), 0o600)
}

var chatKindLabels = map[string]string{
	"text": "文本", "image": "图片", "voice": "语音", "video": "视频", "sticker": "表情",
	"file": "文件", "link": "链接", "quote": "引用", "mini": "卡片", "pay": "转账",
	"forward": "转发", "solan": "接龙", "pat": "拍一拍", "card": "名片", "location": "位置",
	"voip": "通话", "sys": "系统", "app": "卡片", "unknown": "其他",
}

const chatPageHTML = `<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>__NAME__ · 聊天记录</title>
<style>
*{box-sizing:border-box}
body{margin:0;background:#eef1f5;color:#14181f;font-family:"Segoe UI","PingFang SC","Microsoft YaHei",system-ui,sans-serif;font-size:14.5px}
.top{position:sticky;top:0;z-index:9;background:#fff;border-bottom:1px solid #dfe4ec;padding:12px 20px}
.hd{max-width:900px;margin:0 auto;display:flex;align-items:baseline;gap:12px;flex-wrap:wrap}
.hd h1{font-size:17px;margin:0;letter-spacing:-.2px}
.hd .m{color:#7b8593;font-size:12.5px}
.bar{max-width:900px;margin:10px auto 0;display:flex;gap:8px;flex-wrap:wrap}
input,select{font:inherit;font-size:13.5px;padding:6px 10px;border:1px solid #d6dce6;border-radius:7px;background:#fff;outline:none}
input[type=search]{flex:1;min-width:200px}
input:focus,select:focus{border-color:#1f5fd0;box-shadow:0 0 0 3px #e8f0fd}
#cnt{font-size:12.5px;color:#7b8593;align-self:center}
.wrap{max-width:900px;margin:0 auto;padding:18px 20px 70px}
.day{text-align:center;margin:26px 0 14px}
.day span{display:inline-block;background:#dfe5ee;color:#5a6675;font-size:12px;padding:2px 12px;border-radius:20px}
.msg{display:flex;gap:10px;margin:14px 0;align-items:flex-start}
.msg.me{flex-direction:row-reverse}
.av{width:34px;height:34px;border-radius:6px;flex:0 0 34px;display:flex;align-items:center;justify-content:center;color:#fff;font-size:13px;font-weight:600;background:#8fa3bf;user-select:none}
.msg.me .av{background:#3f7bd6}
.body{max-width:min(620px,78%);min-width:0}
.meta{font-size:11.5px;color:#8b95a3;margin:0 0 3px;display:flex;gap:8px;align-items:center}
.msg.me .meta{flex-direction:row-reverse}
.bub{background:#fff;border-radius:3px 10px 10px 10px;padding:9px 13px;box-shadow:0 1px 1px rgba(20,40,74,.06);white-space:pre-wrap;word-break:break-word;line-height:1.62}
.msg.me .bub{background:#d3e6ff;border-radius:10px 3px 10px 10px}
.bub .sub{font-size:11.5px;color:#78828f;margin-top:4px}
img.pic{display:block;max-width:min(340px,100%);max-height:380px;border-radius:6px;cursor:zoom-in;background:#f2f4f8}
img.pic.st{max-width:160px;max-height:160px}
video.pic{display:block;max-width:min(380px,100%);border-radius:6px;background:#000}
.card{border:1px solid #e3e8f0;border-radius:8px;padding:9px 11px;background:#fafbfd;min-width:200px}
.card .k{font-size:11px;color:#8b95a3;letter-spacing:.5px;margin-bottom:3px}
.card .ti{font-weight:600;color:#16283f;line-height:1.45;word-break:break-word}
.card .ds{font-size:12.5px;color:#6b7684;margin-top:4px;max-height:3.1em;overflow:hidden}
.card .ft{font-size:11.5px;color:#8b95a3;margin-top:6px}
.card a{color:#1f5fd0;text-decoration:none;word-break:break-all}
.card.fw{min-width:280px;max-width:100%}
.fw details>summary{cursor:pointer;color:#1f5fd0;font-size:12.5px;margin-top:7px;user-select:none;outline:none}
.fw details>summary:hover{text-decoration:underline}
.fwlist{margin-top:8px;border-top:1px solid #eef1f5;padding-top:4px;max-height:400px;overflow:auto}
.fwi{padding:6px 0;border-bottom:1px dashed #eef1f5}
.fwi:last-child{border-bottom:0}
.fwh{display:flex;gap:8px;font-size:11.5px;color:#8b95a3;margin-bottom:3px}
.fwn{color:#42506a;font-weight:600}
.fwd{font-size:13px;white-space:pre-wrap;word-break:break-word;color:#2a3444;line-height:1.55}
.fwph{font-size:12.5px;color:#77828f;background:#f4f7fb;border-radius:6px;padding:4px 8px;display:inline-block}
.fwf{font-size:12.8px;color:#2a3444}
.fwf i{font-style:normal;color:#8b95a3;font-size:12px}
.fwp{max-width:240px;max-height:170px;border-radius:6px;display:block;margin-top:4px}
.ph{display:flex;align-items:center;gap:10px;color:#5f6b7a}
.ph .ic{width:34px;height:34px;border-radius:6px;background:#e9eef6;display:flex;align-items:center;justify-content:center;font-size:11px}
.ph .t{font-weight:600}
.ph.vc{align-items:flex-start}
.ph.vc .ic{margin-top:2px}
.ph .du{font-weight:400;color:#8b95a3;font-size:12px;margin-left:2px}
.asr{font-size:13.5px;color:#2a3444;line-height:1.6;margin-top:3px;max-width:660px;word-break:break-word}
.asr.none{color:#9aa4b1;font-size:12.5px;font-style:italic}
.asr mark{background:#ffe8a3;color:inherit;padding:0 1px;border-radius:2px}
.ph .d{font-size:12px;color:#8b95a3}
.qt{border-left:3px solid #b9cdf0;background:#f2f6fc;padding:5px 9px;border-radius:0 5px 5px 0;font-size:12.5px;color:#5b6673;margin-bottom:6px;max-height:4.6em;overflow:hidden}
.qt b{color:#3a6bb5;font-weight:600}
.sys{text-align:center;margin:12px 0;color:#8b95a3;font-size:12.5px}
.sys span{background:#e3e8f0;padding:3px 12px;border-radius:20px;display:inline-block;max-width:80%}
.sys.rev span{background:#f6e3e3;color:#96504f}
mark{background:#ffe9a8;padding:0 1px;border-radius:2px}
.empty{text-align:center;color:#8b95a3;padding:50px 0}
footer{max-width:900px;margin:0 auto;padding:10px 20px 40px;color:#98a2ae;font-size:12px;border-top:1px solid #dfe4ec}
</style></head><body>
<div class="top">
  <div class="hd">
    <h1>__NAME__</h1>
    <span class="m">__KIND__ · __N__ 条 · __SPAN__</span>
  </div>
  <div class="bar">
    <input type="search" id="q" placeholder="搜索消息内容、发送者">
    <select id="kf"><option value="">全部类型</option></select>
    <select id="who"><option value="">全部人</option><option value="me">只看我</option></select>
    <span id="cnt"></span>
  </div>
</div>
<div class="wrap" id="list"></div>
<footer>本地静态页面，不联网。由 Motty 微信助手从本机导出。</footer>
<script>
const D=__DATA__, M=__META__;
const q=document.getElementById('q'), kf=document.getElementById('kf'), who=document.getElementById('who');
const list=document.getElementById('list'), cnt=document.getElementById('cnt');
const KL=__KLABEL__;
Object.keys(M.stats||{}).sort((a,b)=>M.stats[b]-M.stats[a]).forEach(k=>{
  const o=document.createElement('option'); o.value=k; o.textContent=(KL[k]||k)+' ('+M.stats[k]+')'; kf.appendChild(o);
});
function esc(s){return (s||'').replace(/[&<>"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]))}
function hi(s,k){if(!k)return esc(s);const i=(s||'').toLowerCase().indexOf(k.toLowerCase());if(i<0)return esc(s);
 return esc(s.slice(0,i))+'<mark>'+esc(s.slice(i,i+k.length))+'</mark>'+esc(s.slice(i+k.length))}
function hhmm(t){const d=new Date(t*1000);return ('0'+d.getHours()).slice(-2)+':'+('0'+d.getMinutes()).slice(-2)}
function day(t){const d=new Date(t*1000);const w='日一二三四五六'[d.getDay()];
 return d.getFullYear()+'-'+('0'+(d.getMonth()+1)).slice(-2)+'-'+('0'+d.getDate()).slice(-2)+' 周'+w}
function fwItem(it){
  const who=esc(it.n||''), tm=it.t?hhmm(it.t):'';
  let b='';
  if(it.ty===2){
    b = it.src ? '<a href="'+esc(it.src)+'" target="_blank" rel="noopener"><img class="fwp" src="'+esc(it.src)+'" loading="lazy" alt="图片"></a>'
               : '<span class="fwph">图片'+(it.sz?' · '+esc(it.sz):'')+' · 本地无原件</span>';
  } else if(it.ty===8){
    b = '<span class="fwf">文件 '+(it.href?'<a href="'+esc(it.href)+'" target="_blank" rel="noopener">'+esc(it.ti||'文件')+'</a>':esc(it.ti||'文件'))
      +(it.sz?' <i>· '+esc(it.sz)+'</i>':'')+(it.href?' <i>· 已存到本地</i>':' <i>· 本地无原件</i>')+'</span>';
  } else if(it.ty===3){
    b = '<span class="fwph">语音'+(it.sz?' · '+esc(it.sz):'')+'</span>';
  } else if(it.ty===4){
    b = it.src ? '<video class="fwp" controls preload="metadata"><source src="'+esc(it.src)+'"></video>'
               : '<span class="fwph">视频'+(it.sz?' · '+esc(it.sz):'')+' · 本地无原件</span>';
  } else {
    b = '<div class="fwd">'+esc(it.x||'')+'</div>';
  }
  return '<div class="fwi"><div class="fwh"><span class="fwn">'+who+'</span><span class="fwt">'+tm+'</span></div>'+b+'</div>';
}
function card(m,k){
  const e=m.e||{}; let inner='';
  if(m.k==='text'){ inner=hi(m.x,k); }
  else if(m.k==='image'){
      if(e.src){ inner='<a href="'+esc(e.src)+'" target="_blank" rel="noopener"><img class="pic" src="'+esc(e.src)+'" loading="lazy" alt="图片"></a>'
        +(e.w&&e.h?'<div class="sub">'+e.w+'×'+e.h+(e.size?' · '+e.size:'')+'</div>':''); }
      else{ inner='<div class="ph"><div class="ic">图片</div><div><div class="t">图片</div><div class="d">'
        +(e.w&&e.h?e.w+'×'+e.h:'尺寸未知')+(e.size?' · '+e.size:'')+' · 本地无原件</div></div></div>'; } }
  else if(m.k==='voice'){
      const vt=e.asr?('<div class="asr">'+hi(e.asr,k)+'</div>'):'<div class="asr none">（该条无转写）</div>';
      inner='<div class="ph vc"><div class="ic">语音</div><div><div class="t">语音'
        +(e.dur?' <span class="du">'+e.dur+'秒</span>':'')+'</div>'+vt+'</div></div>'; }
  else if(m.k==='video'){
      if(e.src){ inner='<video class="pic" controls preload="metadata"'+(e.poster?' poster="'+esc(e.poster)+'"':'')+'>'+'<source src="'+esc(e.src)+'"></video>'
        +'<div class="sub">'+(e.dur?e.dur+' 秒':'')+(e.size?' · '+e.size:'')+'</div>'; }
      else{ inner='<div class="ph"><div class="ic">视频</div><div><div class="t">视频</div><div class="d">'
        +[e.dur?e.dur+' 秒':'',e.size||'','本地无原件'].filter(Boolean).join(' · ')+'</div></div></div>'; } }
  else if(m.k==='sticker'){
      if(e.src){ inner='<img class="pic st" src="'+esc(e.src)+'" loading="lazy" alt="表情">'; }
      else{ inner='<div class="ph"><div class="ic">表情</div><div><div class="t">表情</div><div class="d">'+esc(e.md5||'')+'</div></div></div>'; } }
  else if(m.k==='card'){ inner='<div class="card"><div class="k">个人名片</div><div class="ti">'+esc(e.nick||'')+'</div>'+(e.alias?'<div class="ds">'+esc(e.alias)+'</div>':'')+'</div>'; }
  else if(m.k==='location'){ inner='<div class="card"><div class="k">位置</div><div class="ti">'+esc(e.poi||e.label||'')+'</div>'+(e.label&&e.poi?'<div class="ds">'+esc(e.label)+'</div>':'')+'</div>'; }
  else if(m.k==='voip'){ inner='<div class="ph"><div class="ic">通话</div><div><div class="t">语音通话</div><div class="d">'+esc((m.x||'').replace('[语音通话] ',""))+'</div></div></div>'; }
  else if(m.k==='file'){ inner='<div class="card"><div class="k">文件'+(e.ext?' · '+esc(e.ext):'')+'</div><div class="ti">'+esc(e.title||m.x)+'</div><div class="ft">'+(e.size||'')+'</div></div>'; }
  else if(m.k==='link'){ inner='<div class="card"><div class="k">链接'+(e.src?' · '+esc(e.src):'')+'</div><div class="ti">'+esc(e.title||m.x)+'</div>'+(e.desc?'<div class="ds">'+esc(e.desc)+'</div>':'')+(e.url?'<div class="ft"><a href="'+esc(e.url)+'" target="_blank" rel="noopener">'+esc(e.url.slice(0,70))+'</a></div>':'')+'</div>'; }
  else if(m.k==='quote'){ const r=e.quote||{};
      inner=(r.name||r.text?'<div class="qt"><b>'+esc(r.name||'')+'</b> '+esc(r.text||'')+'</div>':'')+hi(m.x,k); }
  else if(m.k==='pay'){ inner='<div class="card"><div class="k">转账</div><div class="ti">'+esc(e.amount||m.x)+'</div>'+(e.desc?'<div class="ds">'+esc(e.desc)+'</div>':'')+'</div>'; }
  else if(m.k==='forward'){ const its=e.items||[];
      inner='<div class="card fw"><div class="k">聊天记录'+(its.length?' · '+its.length+' 条':'')+'</div><div class="ti">'+esc(e.title||m.x)+'</div>'
      +(its.length?'<details'+(its.length<=3?' open':'')+'><summary>展开全部 '+its.length+' 条</summary><div class="fwlist">'+its.map(fwItem).join('')+'</div></details>'
        :(e.desc?'<div class="ds">'+esc(e.desc)+'</div>':'')+'<div class="ft">（本机未保存明细）</div>')+'</div>'; }
  else if(m.k==='solan'||m.k==='mini'||m.k==='app'||m.k==='pat'){ inner='<div class="card"><div class="k">'+esc(KL[m.k]||'卡片')+'</div><div class="ti">'+esc(e.title||m.x)+'</div>'+(e.desc?'<div class="ds">'+esc(e.desc)+'</div>':'')+(e.src?'<div class="ft">'+esc(e.src)+'</div>':'')+'</div>'; }
  else { inner=hi(m.x,k); }
  const el=document.createElement('div');
  if(m.k==='sys'){
    el.className='sys'+(e.revoke?' rev':'');
    el.innerHTML='<span>'+esc(m.x)+'</span>';
    return el;
  }
  el.className='msg'+(m.me?' me':'');
  el.innerHTML='<div class="av">'+esc((m.a||'?').slice(0,1))+'</div>'
    +'<div class="body"><div class="meta"><span>'+esc(m.a||'')+'</span><span>'+hhmm(m.t)+'</span></div>'
    +'<div class="bub">'+inner+'</div></div>';
  return el;
}
function render(){
  const k=q.value.trim().toLowerCase(), kk=kf.value, w=who.value;
  const f=D.filter(m=>(!kk||m.k===kk)&&(!w||(w==='me'&&m.me))
    &&(!k||(m.x||'').toLowerCase().includes(k)||(m.a||'').toLowerCase().includes(k)
       ||((m.e&&m.e.title||'').toLowerCase().includes(k))
       ||((m.e&&m.e.asr||'').toLowerCase().includes(k))
       ||((m.e&&m.e.items)||[]).some(it=>((it.x||'')+(it.ti||'')+(it.n||'')).toLowerCase().includes(k))));
  cnt.textContent='匹配 '+f.length+' / '+D.length;
  list.innerHTML='';
  if(!f.length){ list.innerHTML='<div class="empty">没有匹配的消息</div>'; return; }
  const frag=document.createDocumentFragment(); let last='';
  f.forEach(m=>{ const d=day(m.t); if(d!==last){ const s=document.createElement('div'); s.className='day';
      s.innerHTML='<span>'+d+'</span>'; frag.appendChild(s); last=d; }
    frag.appendChild(card(m,q.value.trim())); });
  list.appendChild(frag);
}
let tm; q.addEventListener('input',()=>{clearTimeout(tm);tm=setTimeout(render,140)});
kf.addEventListener('change',render); who.addEventListener('change',render);
render();
</script></body></html>`

const chatIndexHTML = `<!DOCTYPE html><html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>聊天记录索引</title>
<style>
body{margin:0;background:#f5f6f8;font-family:"Segoe UI","PingFang SC","Microsoft YaHei",system-ui,sans-serif;color:#14181f}
.w{max-width:900px;margin:0 auto;padding:34px 22px 70px}
h1{font-size:22px;margin:0 0 6px}
.sub{color:#77828f;font-size:13px;margin:0 0 18px}
input{width:100%;font:inherit;padding:9px 13px;border:1px solid #d6dce6;border-radius:8px;margin-bottom:14px}
table{border-collapse:collapse;width:100%;background:#fff;font-size:13.8px;box-shadow:0 1px 2px rgba(20,40,74,.06)}
th,td{padding:9px 12px;text-align:left;border-bottom:1px solid #eef1f5}
th{background:#f4f7fb;color:#42506a;font-weight:600;font-size:12.5px}
tr:hover td{background:#fafcff}
a{color:#1f5fd0;text-decoration:none}
td.n{text-align:right;color:#5b6673;font-variant-numeric:tabular-nums}
.tag{font-size:11px;background:#eef2f7;color:#5b6673;padding:1px 7px;border-radius:20px}
</style></head><body><div class="w">
<h1>聊天记录索引</h1><p class="sub">__SUB__</p>
<input id="q" placeholder="搜索会话名 / username">
<table><thead><tr><th>会话</th><th>类型</th><th>消息</th><th>时间范围</th><th></th></tr></thead>
<tbody id="tb"></tbody></table></div>
<script>
const S=__ROWS__;
const tb=document.getElementById('tb'), q=document.getElementById('q');
function render(){
  const k=q.value.trim().toLowerCase();
  tb.innerHTML='';
  S.filter(s=>!k||s.name.toLowerCase().includes(k)||(s.u||'').toLowerCase().includes(k)).forEach(s=>{
    const tr=document.createElement('tr');
    tr.innerHTML='<td>'+s.name+'</td><td><span class="tag">'+s.kind+'</span></td>'
      +'<td class="n">'+s.n.toLocaleString()+'</td><td>'+s.span+'</td>'
      +'<td>'+(s.file?'<a href="'+s.file+'">打开</a>':'')+'</td>';
    tb.appendChild(tr);
  });
}
q.addEventListener('input',render); render();
</script></body></html>`
