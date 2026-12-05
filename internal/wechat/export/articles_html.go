//go:build wxhelper

package export

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
)

// WriteArticlesHTML renders the same offline article index as the Python
// prototype: title/account search plus account, source and month filters.
func WriteArticlesHTML(path string, articles []article) error {
	accounts := map[string]int{}
	bySource := map[string]int{}
	years := map[string]int{}
	minTS, maxTS := int64(0), int64(0)
	for _, item := range articles {
		name := item.Account
		if name == "" {
			name = "未知公众号"
		}
		accounts[name]++
		for _, source := range item.sources {
			bySource[source]++
		}
		if item.YearMonth != "" {
			years[item.YearMonth[:4]]++
		}
		if minTS == 0 || item.TS < minTS {
			minTS = item.TS
		}
		if item.TS > maxTS {
			maxTS = item.TS
		}
	}
	accountRows := make([]map[string]any, 0, len(accounts))
	for name, count := range accounts {
		accountRows = append(accountRows, map[string]any{"n": name, "c": count})
	}
	sort.Slice(accountRows, func(i, j int) bool {
		left := accountRows[i]["c"].(int)
		right := accountRows[j]["c"].(int)
		if left != right {
			return left > right
		}
		return accountRows[i]["n"].(string) < accountRows[j]["n"].(string)
	})
	yearKeys := make([]string, 0, len(years))
	for year := range years {
		yearKeys = append(yearKeys, year)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(yearKeys)))
	yearParts := make([]string, 0, len(yearKeys))
	for _, year := range yearKeys {
		yearParts = append(yearParts, year+" 年 "+formatInt(years[year])+" 篇")
	}
	span := ""
	if minTS > 0 {
		span = formatTime(minTS)[:10] + " ~ " + formatTime(maxTS)[:10]
	}
	payload, err := json.Marshal(articles)
	if err != nil {
		return err
	}
	accountJSON, err := json.Marshal(accountRows)
	if err != nil {
		return err
	}
	replacer := strings.NewReplacer(
		"__TOTAL__", formatInt(len(articles)),
		"__N_ACCTS__", formatInt(len(accounts)),
		"__SPAN__", htmlEscape(span),
		"__N_PUSH__", formatInt(bySource["推送"]),
		"__N_HIST__", formatInt(bySource["浏览"]),
		"__N_FAV__", formatInt(bySource["收藏"]),
		"__N_CHAT__", formatInt(bySource["聊天分享"]),
		"__N_SNS__", formatInt(bySource["朋友圈"]),
		"__YEARS__", htmlEscape(strings.Join(yearParts, "、")),
		"__DATA__", string(payload),
		"__ACCTS_JSON__", string(accountJSON),
	)
	if err := os.MkdirAll(parentDir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(replacer.Replace(articlesHTMLTemplate)), 0o600)
}

const articlesHTMLTemplate = `<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="UTF-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>公众号文章归档</title>
<style>
*{box-sizing:border-box}
body{margin:0;background:#f5f6f8;color:#1a1f29;font-family:"Segoe UI","PingFang SC","Microsoft YaHei",system-ui,sans-serif;line-height:1.7}
.wrap{max-width:1080px;margin:0 auto;padding:30px 24px 60px}
h1{font-size:23px;margin:0 0 6px;letter-spacing:-.3px}
.sub{color:#6b7684;font-size:13.5px;margin:0 0 16px}
.bar{position:sticky;top:0;background:#f5f6f8;padding:12px 0;z-index:5;border-bottom:1px solid #e2e6ec;display:flex;gap:10px;flex-wrap:wrap;align-items:center}
input,select{font:inherit;font-size:14px;padding:8px 12px;border:1px solid #d5dbe3;border-radius:8px;background:#fff;color:#1a1f29;outline:none}
input[type=search]{flex:1;min-width:240px}
input:focus,select:focus{border-color:#1f5fd0;box-shadow:0 0 0 3px #e8f0fd}
.count{font-size:13px;color:#6b7684;margin:12px 0 6px;display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px}
.item{background:#fff;border:1px solid #e6eaf0;border-radius:10px;padding:12px 15px;margin-bottom:8px;display:block;text-decoration:none;color:inherit}
.item:hover{border-color:#b9cdf0;box-shadow:0 2px 10px rgba(31,95,208,.07)}
.ttl{font-size:14.5px;font-weight:600;margin-bottom:4px;color:#14284a}
.meta{font-size:12.5px;color:#78828f;display:flex;gap:12px;flex-wrap:wrap;align-items:center}
.acct{color:#1f5fd0}
.tag{font-size:11px;padding:1px 7px;border-radius:20px;background:#eef2f7;color:#5b6673}
.tag.t0{background:#e8f0fd;color:#1f5fd0}
.tag.t1{background:#fdf0e6;color:#b4610d}
.tag.t2{background:#eaf7ee;color:#1c7a43}
.tag.t3{background:#f4ecfd;color:#6b34a8}
.tag.t4{background:#e6f6fb;color:#0b6b8a}
mark{background:#fff3b8;padding:0 2px;border-radius:2px}
.empty{color:#78828f;text-align:center;padding:50px 0;font-size:14px}
.more{display:block;margin:18px auto;padding:10px 22px;border:1px solid #cdd6e2;background:#fff;border-radius:8px;font:inherit;font-size:14px;color:#1f5fd0;cursor:pointer}
.cov{margin-top:34px;border-top:1px solid #e2e6ec;padding-top:16px;font-size:12.5px;color:#6b7684}
.cov b{color:#3a4553}
.cov table{border-collapse:collapse;margin:8px 0 12px;font-size:12.5px}
.cov td{padding:3px 14px 3px 0;color:#5b6673}
.cov td:first-child{color:#3a4553}
footer{margin-top:26px;font-size:12px;color:#98a2ae}
</style></head><body><div class="wrap">
<h1>公众号文章归档</h1>
<p class="sub">共 __TOTAL__ 篇 · __N_ACCTS__ 个公众号 · __SPAN__</p>
<div class="bar">
  <input type="search" id="q" placeholder="搜索标题或公众号名" autofocus>
  <select id="acct"><option value="">全部公众号</option></select>
  <select id="src"><option value="">全部来源</option></select>
  <select id="ym"><option value="">全部时间</option></select>
</div>
<div class="count"><span id="cnt"></span><span id="hint"></span></div>
<div id="list"></div>
<button class="more" id="more" style="display:none">加载更多</button>
<div class="cov">
  <b>数据来源与覆盖边界</b>
  <table>
    <tr><td>公众号推送（本地消息库）</td><td>__N_PUSH__ 篇</td></tr>
    <tr><td>内置浏览器浏览记录</td><td>__N_HIST__ 篇</td></tr>
    <tr><td>微信收藏</td><td>__N_FAV__ 篇</td></tr>
    <tr><td>聊天 / 群分享</td><td>__N_CHAT__ 篇</td></tr>
    <tr><td>朋友圈分享</td><td>__N_SNS__ 篇</td></tr>
  </table>
  <div>年份分布：__YEARS__</div>
</div>
<footer>本地静态归档，不联网。点击条目用系统浏览器打开原文。</footer>
</div>
<script>
const DATA=__DATA__, ACCTS=__ACCTS_JSON__;
const PAGE=200;
let shown=PAGE, filtered=DATA;
const q=document.getElementById('q'), ac=document.getElementById('acct'), ym=document.getElementById('ym'), sr=document.getElementById('src');
const list=document.getElementById('list'), cnt=document.getElementById('cnt'), more=document.getElementById('more'), hint=document.getElementById('hint');
ACCTS.forEach(a=>{const o=document.createElement('option');o.value=a.n;o.textContent=a.n+' ('+a.c+')';ac.appendChild(o)});
const srcs=[...new Set(DATA.flatMap(d=>(d.s||'').split('、')).filter(Boolean))];
srcs.forEach(s=>{const o=document.createElement('option');o.value=s;o.textContent=s;sr.appendChild(o)});
const months=[...new Set(DATA.map(d=>d.y||'').filter(Boolean))].sort().reverse();
months.forEach(m=>{const o=document.createElement('option');o.value=m;o.textContent=m;ym.appendChild(o)});
function esc(s){return (s||'').replace(/[&<>"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]))}
function hi(s,k){if(!k)return esc(s);const i=(s||'').toLowerCase().indexOf(k.toLowerCase());if(i<0)return esc(s);
 return esc(s.slice(0,i))+'<mark>'+esc(s.slice(i,i+k.length))+'</mark>'+esc(s.slice(i+k.length))}
const cls={'推送':'t0','收藏':'t1','聊天分享':'t2','朋友圈':'t3','浏览':'t4'};
function card(d,k){
  const el=document.createElement('a');
  el.className='item'; el.href=d.u; el.target='_blank'; el.rel='noopener';
  const tags=(d.s||'').split('、').filter(Boolean).map(x=>'<span class="tag '+(cls[x]||'')+'">'+esc(x)+'</span>').join('');
  const dd=(d.pd && d.pd!==(d.d||'').slice(0,10))?('<span>'+d.d+' · 发布 '+d.pd+'</span>'):('<span>'+d.d+'</span>');
  el.innerHTML='<div class="ttl">'+hi(d.t,k)+'</div><div class="meta"><span class="acct">'+esc(d.a||'未知公众号')+'</span>'+dd+tags+'</div>';
  return el;
}
function apply(){
  const k=q.value.trim().toLowerCase(), a=ac.value, m=ym.value, s=sr.value;
  filtered=DATA.filter(d=>(!a||d.a===a)&&(!m||d.y===m)&&(!s||(d.s||'').split('、').includes(s))&&
    (!k||(d.t||'').toLowerCase().includes(k)||(d.a||'').toLowerCase().includes(k)));
  shown=PAGE; render();
}
function render(){
  cnt.textContent='匹配 '+filtered.length+' 篇';
  hint.textContent=filtered.length>shown?('已显示 '+shown+' 篇'):'';
  const frag=document.createDocumentFragment();
  filtered.slice(0,shown).forEach(d=>frag.appendChild(card(d,q.value.trim())));
  list.innerHTML=''; list.appendChild(frag);
  if(!filtered.length){list.innerHTML='<div class="empty">没有匹配的文章</div>'}
  more.style.display=filtered.length>shown?'block':'none';
}
let timer; q.addEventListener('input',()=>{clearTimeout(timer);timer=setTimeout(apply,120)});
ac.addEventListener('change',apply); ym.addEventListener('change',apply); sr.addEventListener('change',apply);
more.addEventListener('click',()=>{shown+=PAGE;render()});
apply();
</script></body></html>`
