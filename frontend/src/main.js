import './styles.css';
import {
  $, $$, setHTML, esc, clamp,
  fmtN, fmtB, fmtDur, fmtDate, fmtTime, fmtEta, ts,
  HEARTBEAT_TTL_MS, fmtUptime, niceMax,
} from './lib/format.js';
import { STATUS_RU, eventText, fmtFiles, plural } from './lib/text.js';
/* ================= helpers ================= */
const THEME_KEY='kfarm.theme';
const THEME_LABEL={dark:'Тёмная',light:'Светлая',auto:'Системная'};
const lightQuery=window.matchMedia?window.matchMedia('(prefers-color-scheme: light)'):null;
function themeMode(){return localStorage.getItem(THEME_KEY)||'dark'}
function applyTheme(mode,notify){mode=THEME_LABEL[mode]?mode:'dark';localStorage.setItem(THEME_KEY,mode);
  const resolved=mode==='auto'?(lightQuery&&lightQuery.matches?'light':'dark'):mode;
  document.documentElement.dataset.theme=resolved;
  $$('.theme-select').forEach(sel=>{sel.value=mode});
  if(notify)toast('Тема: '+THEME_LABEL[mode].toLowerCase(),{type:'info',duration:2200})}
if(lightQuery){const onScheme=()=>{if(themeMode()==='auto')applyTheme('auto')};if(lightQuery.addEventListener)lightQuery.addEventListener('change',onScheme);else if(lightQuery.addListener)lightQuery.addListener(onScheme)}
const ICONS={
grid:'<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
server:'<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01M11 7.5h2M11 16.5h2"/>',
activity:'<path d="M3 12h4l3-8 4 16 3-8h4"/>',
tasks:'<path d="M9 6h11M9 12h11M9 18h11"/><path d="m3.5 5.5 1 1 2-2M3.5 11.5l1 1 2-2M3.5 17.5l1 1 2-2"/>',
db:'<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5"/><path d="M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3"/>',
film:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 4v16M17 4v16M3 9h4M3 15h4M17 9h4M17 15h4"/>',
plus:'<path d="M12 5v14M5 12h14"/>',
search:'<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
term:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="m7 9 3 3-3 3M13 15h4"/>',
trash:'<path d="M4 7h16M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M6 7l1 13h10l1-13M10 11v6M14 11v6"/>',
pause:'<path d="M9 5v14M15 5v14" stroke-width="2.4"/>',
stop:'<rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" stroke="none"/>',
play:'<path d="M8 5v14l11-7z" fill="currentColor" stroke="none"/>',
x:'<path d="M6 6l12 12M18 6 6 18"/>',
chevL:'<path d="m14 6-6 6 6 6"/>',chevR:'<path d="m10 6 6 6-6 6"/>',
grip:'<path d="M9 6h.01M9 12h.01M9 18h.01M15 6h.01M15 12h.01M15 18h.01" stroke-width="3"/>',
sound:'<path d="M4 9v6h4l5 4V5L8 9H4z"/><path d="M16 9a4 4 0 0 1 0 6M18.5 6.5a8 8 0 0 1 0 11"/>',
mute:'<path d="M4 9v6h4l5 4V5L8 9H4z"/><path d="m17 9 5 5M22 9l-5 5"/>',
cloud:'<path d="M7 18a5 5 0 1 1 .8-9.9A6 6 0 0 1 19 10a4 4 0 0 1-1 8H7z"/>',
cpu:'<rect x="6" y="6" width="12" height="12" rx="2"/><rect x="10" y="10" width="4" height="4"/><path d="M9 3v3M15 3v3M9 18v3M15 18v3M3 9h3M3 15h3M18 9h3M18 15h3"/>',
ram:'<rect x="3" y="7" width="18" height="10" rx="2"/><path d="M7 11v2M11 11v2M15 11v2M19 11v2M6 17v2M18 17v2"/>',
hdd:'<rect x="3" y="8" width="18" height="8" rx="2"/><path d="M7 12h.01M11 12h6"/>',
net:'<path d="M2 9a15 15 0 0 1 20 0M5.5 12.5a10 10 0 0 1 13 0M9 16a5 5 0 0 1 6 0M12 19.5h.01"/>',
clock:'<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 3"/>',
check:'<path d="m4.5 12.5 5 5 10-11"/>',
alert:'<path d="M12 3 2.5 20h19L12 3z"/><path d="M12 10v4M12 17.5h.01"/>',
download:'<path d="M12 3v12m0 0 4.5-4.5M12 15l-4.5-4.5M4 19h16"/>',
save:'<path d="M5 3h11l5 5v13H5V3z"/><path d="M8 3v5h7V3M8 21v-7h8v7"/>',
refresh:'<path d="M20 12a8 8 0 1 1-2.3-5.6M20 3v5h-5"/>',
key:'<circle cx="8" cy="14" r="4.5"/><path d="m11.5 10.5 8-8M17 5l2.5 2.5M14.5 7.5 17 10"/>',
globe:'<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/>',
zap:'<path d="M13 2 4 14h6l-1 8 9-12h-6l1-8z"/>',
eye:'<path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7z"/><circle cx="12" cy="12" r="3"/>',
copy:'<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>',
menu:'<path d="M4 7h16M4 12h16M4 17h16"/>',
filter:'<path d="M4 5h16l-6 8v6l-4-2v-4L4 5z"/>',
folder:'<path d="M3 7a2 2 0 0 1 2-2h4l2 3h8a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7z"/>',
image:'<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="m5 19 6-6 4 4 3-3 3 3"/>'
};
const icon=(n,s=18)=>'<svg width="'+s+'" height="'+s+'" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+(ICONS[n]||'')+'</svg>';
/* ================= sound ================= */
const Sound={ctx:null,on:true,
  init(){if(!this.ctx){try{this.ctx=new (window.AudioContext||window.webkitAudioContext)()}catch(e){}}if(this.ctx&&this.ctx.state==='suspended')this.ctx.resume()},
  tone(f,d,type,g,when){if(!this.on||!this.ctx)return;const t=this.ctx.currentTime+(when||0);const o=this.ctx.createOscillator(),v=this.ctx.createGain();o.type=type||'sine';o.frequency.value=f;v.gain.setValueAtTime(0,t);v.gain.linearRampToValueAtTime(g||.04,t+.015);v.gain.exponentialRampToValueAtTime(.0001,t+d);o.connect(v).connect(this.ctx.destination);o.start(t);o.stop(t+d+.05)},
  success(){this.tone(660,.14,'sine',.045);this.tone(880,.2,'sine',.04,.1)},
  online(){this.tone(523,.12,'sine',.04);this.tone(659,.12,'sine',.04,.09);this.tone(784,.22,'sine',.045,.18)},
  error(){this.tone(170,.22,'square',.028);this.tone(120,.25,'square',.022,.08)},
  tick(){this.tone(1200,.05,'sine',.02)}
};
document.addEventListener('pointerdown',()=>Sound.init(),{once:true});
/* ================= state ================= */
const NOW=Date.now();
const state={servers:[],videos:[],tasks:[],events:[],views:[],agg:{cpu:[],mem:[],io:[],ni:[],no:[]},
  ui:{page:'dashboard',sound:true,autoQueue:true,monServer:'all',monRange:60,chartsPaused:false,pausedAt:0,focusTerm:false,
      ev:{q:'',level:'all',result:'all',job:'all',server:'all',period:'all'},evRows:[],
      vQuery:'',vStatus:'all',vServer:'all',vSort:'published_desc',vPage:1,vSel:new Set(),
      tQuery:'',tFilter:'all',tSel:new Set(),dragging:false,tDownloadsOpen:null,
      gQuery:'',gSort:'new'}};
let serverIndex=new Map(),videoIndex=new Map(),taskIndex=new Map();
const srv=id=>serverIndex.get(id)||state.servers.find(s=>s.id===id);
const vid=id=>videoIndex.get(id)||state.videos.find(v=>v.id===id);
const task=id=>taskIndex.get(id)||state.tasks.find(t=>t.id===id);
function isServerOnline(s){return !!s&&s.status!=='offline'&&s.status!=='provisioning'&&!!s.lastHeartbeat&&Date.now()-s.lastHeartbeat<=HEARTBEAT_TTL_MS}
function serverUptime(s){if(!isServerOnline(s))return 0;const base=Number(s.uptimeBase)||0;const at=Number(s.uptimeAt)||0;return base+(at>0?Math.max(0,Date.now()-at)/1000:0)}

const onlineSrvs=()=>state.servers.filter(isServerOnline)
/* ================= auth & API ================= */
const API_BASE='/api';
const TOKEN_KEYS={access:'kfarm.access',refresh:'kfarm.refresh'};
const Auth={access:localStorage.getItem(TOKEN_KEYS.access)||'',refresh:localStorage.getItem(TOKEN_KEYS.refresh)||'',
  user:null,refreshing:null,
  set(access,refresh){this.access=access;this.refresh=refresh;localStorage.setItem(TOKEN_KEYS.access,access);localStorage.setItem(TOKEN_KEYS.refresh,refresh)},
  clear(){this.access='';this.refresh='';this.user=null;localStorage.removeItem(TOKEN_KEYS.access);localStorage.removeItem(TOKEN_KEYS.refresh)},
  claims(){try{const raw=this.access.split('.')[1];const pad=raw.replace(/-/g,'+').replace(/_/g,'/');const padded=pad+'='.repeat((4-pad.length%4)%4);const bin=atob(padded);const bytes=Uint8Array.from(bin,c=>c.charCodeAt(0));return JSON.parse(new TextDecoder().decode(bytes))}catch(e){return null}},
  async doRefresh(){if(!this.refresh)return false;
    if(!this.refreshing)this.refreshing=fetch(API_BASE+'/users/refresh',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({refresh_token:this.refresh})})
      .then(async r=>{if(!r.ok)return false;const d=await r.json();this.set(d.access_token,d.refresh_token);return true})
      .catch(()=>false).finally(()=>{this.refreshing=null});
    return this.refreshing}
};
class ApiError extends Error{constructor(status,message){super(message);this.status=status}}
function apiErrorMessage(body,fallback){if(!body||typeof body!=='object')return fallback;
  const list=Array.isArray(body.errors)?body.errors.filter(Boolean).join('; '):'';
  return list||body.error||body.message||body.detail||fallback}
function showAuth(){const el=$('#auth-root');if(el)el.hidden=false;document.body.classList.add('auth-lock')}
function hideAuth(){const el=$('#auth-root');if(el)el.hidden=true;document.body.classList.remove('auth-lock')}
async function apiFetch(path,opts){
  opts=opts||{};
  const send=()=>{const headers=new Headers(opts.headers||{});
    if(opts.body!==undefined&&!(opts.body instanceof FormData))headers.set('Content-Type','application/json');
    if(Auth.access)headers.set('Authorization','Bearer '+Auth.access);
    return fetch(API_BASE+path,{...opts,headers})};
  let res=await send();
  if(res.status===401&&Auth.refresh){(await Auth.doRefresh())&&(res=await send())}
  if(res.status===401){Auth.clear();showAuth();throw new ApiError(401,'Требуется вход в систему')}
  if(!res.ok){let msg='Ошибка запроса ('+res.status+')';try{const b=await res.json();msg=apiErrorMessage(b,msg)}catch(e){}throw new ApiError(res.status,msg)}
  if(res.status===204)return null;
  const ct=(res.headers.get('content-type')||'').toLowerCase();
  if(!ct.includes('json')){const t=await res.text();return t||null}
  const text=await res.text();
  return text?JSON.parse(text):null;
}
const safe=(path,fallback)=>apiFetch(path).catch(()=>fallback);
function syncUI(){const el=$('#tb-sync');if(!el)return;el.classList.toggle('busy',api.pending>0);if(!el.firstElementChild)el.innerHTML=icon('cloud',17)}
const api={pending:0,call(){return Promise.resolve({ok:true})}};
/* ================= backend mapping ================= */
const SERVER_STATUS={idle:'online',working:'online',upgrading:'provisioning',off:'offline'};
const TASK_STATUS={created:'queued',validating:'queued',running:'running',pausing:'paused',paused:'paused',stopping:'stopped',stopped:'stopped',completed:'done',failed:'failed'};
function eventKind(e){if(e.level==='Error')return'error';if(e.level==='Warning')return'warn';if(e.result==='fail')return'error';if(String(e.operation||e.operation_type||'').includes('complete'))return'success';return'info'}
function mapEvent(e){return{t:ts(e.time)||Date.now(),kind:eventKind(e),msg:eventText(e),jobId:e.job_id?('tsk-'+e.job_id):null,raw:e}}
function recordServerMetrics(s,m,now){if(!m)return;
  // Keep heartbeat freshness and the uptime baseline current even when the
  // numeric snapshot is identical to the previous one.
  const reportedAt=ts(m.updated_at)||now;
  s.lastHeartbeat=reportedAt;
  s.uptimeBase=Number(m.worker_uptime)||0;
  s.uptimeAt=reportedAt;
  s.netRate=Number(m.bytes_per_second)||0;
  const sig=[m.cpu_load,m.memory_load,m.disk_load,m.network_load,m.free_space_bytes,m.worker_uptime,m.identifiers_per_second,m.bytes_per_second,m.active_downloads,m.download_queue_size,m.final_errors,m.requests,m.found_materials].join('|');
  if(s.mSig===sig)return;s.mSig=sig;
  const pts=[['cpu',clamp((m.cpu_load||0)*100,0,100)],['mem',clamp((m.memory_load||0)*100,0,100)],
    ['io',clamp((m.disk_load||0)*100,0,100)],['ni',clamp((m.network_load||0)*60,0,100)],['no',clamp((m.network_load||0)*90,0,100)]];
  pts.forEach(p=>{const buf=s.m[p[0]];buf.push({t:now,v:p[1]});if(buf.length>1800)buf.shift()});
  if(m.free_space_bytes>0)s.diskUsed=Math.max(0,s.disk-m.free_space_bytes)}
function mapServer(w,m,prev){
  const cfg=w.config||{};const free=(m&&m.free_space_bytes)||0;const diskLoad=(m&&m.disk_load)||0;
  let disk=prev?prev.disk:Math.max(1e11,(cfg.min_free_space_gb||10)*4e9);
  if(free>0)disk=Math.max(free,diskLoad<.99?free/(1-diskLoad):free*2);
  const hostParts=(cfg.host||'').split('.');const lastPart=hostParts[hostParts.length-1]||'';
  const region=hostParts.length>1&&!/^\d+$/.test(lastPart)?lastPart.toUpperCase():'LAN';
  const s={id:'srv-'+w.id,nid:w.id,label:cfg.name||('worker-'+w.id),host:cfg.host||'',port:cfg.ssh_port||22,user:cfg.ssh_user||'root',
    version:w.version||'—',
    region,cpu:Math.max(1,cfg.threads||1),minFree:Math.max(0,cfg.min_free_space_gb||0),disk,
    base:prev?prev.base:{cpu:0,mem:0},status:SERVER_STATUS[w.status]||'offline',diskUsed:0,
    lastHeartbeat:(m&&ts(m.updated_at))||(prev?prev.lastHeartbeat:0),mSig:prev?prev.mSig:null,
uptimeBase:prev?prev.uptimeBase:0,uptimeAt:prev?prev.uptimeAt:0,netRate:prev?prev.netRate:0,
    m:prev?prev.m:{cpu:[],mem:[],io:[],ni:[],no:[]},provLog:[]};
  s.diskUsed=Math.max(0,Math.min(s.disk,free>0?s.disk-free:(prev?prev.diskUsed:0)));
  recordServerMetrics(s,m,Date.now());return s}
const EXPECTED_AGENT_VERSION='2.0.0';
function serverAlerts(s){
  const out=[];
  if(s.status==='offline')out.push('сервер недоступен');
  else if(s.lastHeartbeat&&Date.now()-s.lastHeartbeat>30000)out.push('heartbeat не приходит');
  if(s.version&&s.version!=='—'&&s.version!==EXPECTED_AGENT_VERSION)out.push('версия агента '+s.version+' не совпадает с '+EXPECTED_AGENT_VERSION);
  if(s.disk>0&&s.disk-s.diskUsed<s.minFree*1e9)out.push('свободное место ниже порога');
  if(last(s.m.cpu)>90)out.push('высокая загрузка CPU');
  if(last(s.m.mem)>90)out.push('высокая загрузка RAM');
  return out;
}
function mapVideo(v){
  const meta=v.metadata||{},sm=v.storage_metadata||{};const size=meta.file_size||0;
  const match=String(meta.source_url||'').match(/(\d{3,})(?!.*\d)/);const kid=match?+match[1]:v.id;
  const raw=String(meta.status||'').toLowerCase();let baseStatus='found';
  if(raw==='done'||raw==='downloaded'||raw==='completed')baseStatus='done';
  else if(raw==='downloading'||raw==='in_progress')baseStatus='downloading';
  else if(raw==='missing'||raw==='not_found')baseStatus='missing';
  else if(raw==='error'||raw==='failed')baseStatus='error';
  else if(sm.local_path&&ts(meta.downloaded_at))baseStatus='done';
  const found=ts(meta.found_at)||Date.now();
  const downloaded=ts(meta.downloaded_at)||0;
  const duration=Number(meta.duration_seconds||meta.duration)||null;
  return{id:'vid-'+v.id,nid:v.id,kid,title:meta.title||('Видео '+kid),duration,publishedAt:found,
    size,status:baseStatus,serverId:null,path:sm.local_path||null,addedAt:found,downloadUrl:meta.download_url||null,
    thumb:sm.thumbnail_key?API_BASE+'/service/video/'+v.id+'/thumbnail?v='+encodeURIComponent(sm.thumbnail_key):null,
    dlBytes:0,dlSpeed:0,finishedAt:baseStatus==='done'&&downloaded?downloaded:null,jobId:v.job_id||null,raw:v,
    baseStatus,downloaded}}
// A video stays "found" in its own metadata until a worker finishes the file.
// Refresh the dynamic fields from indexes built in rebuildCore so the cost is
// O(videos + jobs) instead of scanning every job for every video.
function refreshVideo(v,downloads,serverById,videoServers,serverByName){
  const download=downloads.get(v.nid);
  const status=download?'downloading':v.baseStatus;
  v.status=status;
  const meta=v.raw&&v.raw.storage_metadata||{};
  // A worker name can be reused after deletion, while job items retain the
  // actual worker id that downloaded the video. Prefer the id and fall back
  // to the legacy server_name only when the job no longer records one.
  const assigned=videoServers.get(v.nid);
  const server=assigned?serverById.get(assigned):serverByName.get(meta.server_name);
  v.serverId=server?server.id:null;
  v.dlBytes=download?(Number(download.bytes)||0):0;
  v.dlSpeed=download?(Number(download.speed)||0):0;
  v.finishedAt=status==='done'&&v.downloaded?v.downloaded:null;
}
function jobLog(job,events){
  const lines=events.filter(e=>e.raw&&e.raw.job_id===job.id).slice(0,20).reverse();
  if(!lines.length)return['[ok] задача '+(STATUS_RU[job.status]||job.status||'создана')];
  return lines.map(e=>(e.raw.result==='success'?'[ok] ':'[warn] ')+eventText(e.raw));
}
function mapTask(job,jm,events,videoMap,foundByJob){
  const cfg=job.config||{},range=cfg.range||{},ranges=job.ranges||[];
  const type=cfg.type||'parse';
  let status=taskStatusFor(job.status);
  const scanned=type==='parse'?ranges.reduce((a,r)=>a+clamp((r.next_id||0)-r.range_start,0,r.range_end-r.range_start+1),0):0;
  const open=type==='parse'&&!(range.to>0);
  const total=type==='parse'?(open?0:Math.max(0,range.to-range.from+1)):(cfg.items||[]).length;
  const found=Math.max(job.found||0,(foundByJob&&foundByJob.get(job.id))||0);
  const jobActive=job.status==='running'||job.status==='created'||job.status==='pausing';
  const items=(cfg.items||[]).map(it=>{
    const v=videoMap.get(Number(it.video_id));
    const itemStatus=String(it.status||'');
    const terminal=itemStatus==='done'||itemStatus==='missing'||itemStatus==='error';
    // A stopped/paused job may still carry a stale "downloading" item from its
    // worker lease. Do not keep painting it as active once the job is stopped.
    let realStatus;
    if(terminal)realStatus=itemStatus;
    else if(job.status==='paused'||job.status==='pausing')realStatus='paused';
    else if(job.status==='stopped'||job.status==='stopping'||job.status==='failed')realStatus='stopped';
    else if(itemStatus==='downloading'&&jobActive)realStatus='downloading';
    else realStatus=(v&&v.status==='downloading'&&jobActive)?'downloading':(v?v.status:'pending');
    return{videoId:'vid-'+it.video_id,nid:Number(it.video_id),status:realStatus,bytes:it.bytes||(v?v.size:0),speed:jobActive?(it.speed||0):0,
      serverId:it.server_id?('srv-'+it.server_id):null};
  });
  const done=items.filter(it=>it.status==='done'||it.status==='missing'||it.status==='error').length;
  // A download job is created in the running state, but it only actually runs
  // once a worker leases its item. Showing all of them as active made the
  // dashboard look stuck at "22 active tasks" while two files were transferring.
  if(type==='download'&&status==='running'&&!items.some(it=>it.status==='downloading'))status='queued';
  const active=items.filter(it=>it.status==='downloading').length;
  const itemSpeed=type==='download'?items.reduce((a,it)=>a+(it.speed||0),0)/1e6:0;
  const speed=type==='parse'?(jm?(jm.identifiers_per_second||0):0):(itemSpeed||(jm?(jm.bytes_per_second||0)/1e6:0));
  const remaining=type==='parse'?(open?0:Math.max(0,total-scanned)):items.reduce((a,it)=>{const v=videoMap.get(it.nid);return a+(v?Math.max(0,v.size-it.bytes):0)},0)/1e6;
  let title;
  if(type==='parse')title=open?('Парсинг от '+fmtN(range.from)):('Парсинг '+fmtN(range.from)+' – '+fmtN(range.to));
  else{
    const ids=(cfg.items||[]).map(it=>it.video_id);
    const single=ids.length===1?videoMap.get(Number(ids[0])):null;
    title=single?single.title:'Скачивание · '+ids.length+' видео';
  }
  return{id:'tsk-'+job.id,nid:job.id,type,title,
    params:{from:range.from,to:range.to,strategy:cfg.strategy||'all'},status,order:cfg.priority||0,total,scanned,found,open,rate:speed,speed,eta:speed>0?remaining/speed:0,
    errors:jm?(jm.final_errors||0):0,retries:jm?(jm.repeated_attempts||0):0,requests:jm?(jm.requests||0):0,alerts:[],
    items,done,active,createdAt:ts(job.created_at)||NOW,startedAt:ts(job.started_at),
    finishedAt:ts(job.finished_at),lastLog:0,rr:0,log:jobLog(job,events),rawStatus:job.status,raw:job}}
function mapView(v){return{id:'vw-'+v.id,nid:v.id,name:v.name,filters:{q:(v.filters&&v.filters.q)||'',status:(v.filters&&v.filters.status)||'all',server:(v.filters&&v.filters.server)||'all',sort:(v.filters&&v.filters.sort)||'published_desc'}}}
/* ================= data loading ================= */
async function tryGet(path){try{return await apiFetch(path)}catch(e){if(e.status===401)stopLive();return undefined}}
/* Cached coordinator data, refreshed by REST snapshots and patched by SSE */
const dataCache={workers:[],workerMetrics:{},jobs:[],jobMetrics:{},events:[]};
const taskWatch={};
function annotateTasks(){
  const now=Date.now();
  state.tasks.forEach(t=>{
    const w=taskWatch[t.nid]||(taskWatch[t.nid]={at:now,scanned:t.scanned,done:t.done,peak:t.speed});
    w.peak=Math.max(w.peak,t.speed);
    
    // Track progress based on job type
    if(t.type==='parse' && t.scanned!==w.scanned){
        w.scanned=t.scanned; 
        w.at=now;
    } else if(t.type==='download' && t.done!==w.done){
        w.done=t.done; 
        w.at=now;
    }

    t.alerts=[];
    if(t.status!=='running')return;
    
    if(now-w.at>90000)t.alerts.push('задание не продвигается');
    if(w.peak>1&&t.speed<w.peak*0.25)t.alerts.push('скорость обработки снизилась');
    if(t.errors>0)t.alerts.push('ошибок: '+t.errors);
    if(t.retries>0)t.alerts.push('повторов: '+t.retries);
  });
}
function rebuildCore(){
  const prev={};state.servers.forEach(s=>{prev[s.nid]=s});
  state.servers=dataCache.workers.map(w=>mapServer(w,dataCache.workerMetrics[w.id],prev[w.id]));
  serverIndex=new Map(state.servers.map(s=>[s.id,s]));
  const serverById=new Map(state.servers.map(s=>[s.nid,s]));
  const serverByName=new Map();
  state.servers.forEach(s=>{if(!serverByName.has(s.label))serverByName.set(s.label,s);if(!serverByName.has(s.host))serverByName.set(s.host,s)});
  const downloads=new Map();
  const videoServers=new Map();
  for(const j of dataCache.jobs){
    const cfg=j.config||{};
    if(cfg.type!=='download')continue;
    for(const it of cfg.items||[]){
      const videoId=Number(it.video_id);
      if(it.status==='downloading')downloads.set(videoId,it);
      if(it.server_id)videoServers.set(videoId,Number(it.server_id));
    }
  }
  const videoMap=new Map();
  state.videos.forEach(v=>{refreshVideo(v,downloads,serverById,videoServers,serverByName);videoMap.set(v.nid,v)});
  const foundByJob=new Map();
  state.videos.forEach(v=>{if(v.jobId)foundByJob.set(v.jobId,(foundByJob.get(v.jobId)||0)+1)});
  state.events=dataCache.events.map(mapEvent);
  state.tasks=dataCache.jobs.map(j=>mapTask(j,dataCache.jobMetrics[j.id],state.events,videoMap,foundByJob));
  taskIndex=new Map(state.tasks.map(t=>[t.id,t]));
  videoIndex=new Map(state.videos.map(v=>[v.id,v]));
  annotateTasks();
  delete dashboardEvents.jobs;
  if(state.servers.length)pushAgg(Date.now());
}
async function loadCoreData(){
  api.pending++;syncUI();
  try{
    const [workers,jobs,workerMetrics,jobMetrics,events]=await Promise.all([
      tryGet('/workers'),tryGet('/jobs'),tryGet('/metrics/workers'),tryGet('/metrics/jobs'),tryGet('/events?limit=80')]);
    if(Array.isArray(events))dataCache.events=events.slice(0,80);
    if(Array.isArray(workers))dataCache.workers=workers;
    if(Array.isArray(workerMetrics)){dataCache.workerMetrics={};workerMetrics.forEach(m=>{dataCache.workerMetrics[m.worker_id]=m})}
    if(Array.isArray(jobs))dataCache.jobs=jobs;
    if(Array.isArray(jobMetrics)){dataCache.jobMetrics={};jobMetrics.forEach(m=>{dataCache.jobMetrics[m.job_id]=m})}
    rebuildCore();
  }finally{api.pending--;syncUI()}
}
async function loadVideos(){
  const page=await tryGet('/service/recommended?limit=1000&offset=0');
  if(page&&Array.isArray(page.items)){state.videos=page.items.map(mapVideo);rebuildCore()}
}
async function loadViews(){
  const views=await tryGet('/views');
  if(Array.isArray(views))state.views=views.map(mapView);
}
function softRefresh(){if(!page)return;if(page.update)page.update();drawerTick();updateTopbar()}
async function loadUser(){
  const claims=Auth.claims();if(!claims)return;
  const user=await safe('/users/'+claims.user_id,null);
  if(user){Auth.user=user;const el=$('#sb-user');if(el)el.textContent=user.username||user.email}
}
async function bootData(){
  await loadCoreData();
  await Promise.all([loadVideos(),loadViews(),loadUser()]);
  if(!location.hash)location.hash='#/dashboard';
  navigate();hideAuth();startPolling();
}
async function login(email,password){
  const res=await fetch(API_BASE+'/users/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({email,password})});
  if(!res.ok){let msg='Не удалось войти';try{const b=await res.json();msg=apiErrorMessage(b,msg)}catch(e){}throw new ApiError(res.status,msg)}
  const data=await res.json();Auth.set(data.access_token,data.refresh_token);await bootData();toast('Добро пожаловать в KFARM',{type:'success'});Sound.online()}
async function register(username,email,password){
  const res=await fetch(API_BASE+'/users/register',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({username,email,password})});
  if(!res.ok){let msg='Не удалось зарегистрироваться';try{const b=await res.json();msg=apiErrorMessage(b,msg)}catch(e){}throw new ApiError(res.status,msg)}
  await login(email,password)
}
/* ================= events / toasts / undo ================= */
function addEvent(kind,msg){state.events.unshift({t:Date.now(),kind,msg});if(state.events.length>60)state.events.pop()}
const EV_COLORS={success:'var(--green)',info:'var(--cyan)',warn:'var(--amber)',error:'var(--red)'};
function toast(msg,opt){opt=opt||{};const life=opt.duration||4500;const el=document.createElement('div');
  el.className='toast '+(opt.type||'info');el.style.setProperty('--life',life+'ms');
  const ic={success:'check',error:'alert',warn:'alert',info:'zap'}[opt.type||'info'];
  el.innerHTML='<span class="tic">'+icon(ic,16)+'</span><span>'+esc(msg)+'</span>'+
    (opt.action?'<button class="tact">'+esc(opt.action.label)+'</button>':'')+
    '<button class="ibtn" style="width:26px;height:26px;border:none;background:none" aria-label="Закрыть">'+icon('x',13)+'</button>';
  $('#toasts').appendChild(el);
  const kill=()=>{el.classList.add('out');setTimeout(()=>el.remove(),240)};
  const tm=setTimeout(kill,life);
  el.querySelector('.ibtn').onclick=()=>{clearTimeout(tm);kill()};
  if(opt.action)el.querySelector('.tact').onclick=()=>{clearTimeout(tm);opt.action.fn();kill()};
}
function undoToast(msg,restore){toast(msg,{type:'warn',duration:6000,action:{label:'Отменить',fn:()=>{restore();refresh();toast('Действие отменено',{type:'success'})}}})}
function removeByIds(arr,ids){const removed=[];ids.forEach(id=>{const i=arr.findIndex(x=>x.id===id);if(i>-1)removed.push({item:arr[i],index:i})});
  removed.sort((a,b)=>b.index-a.index).forEach(r=>arr.splice(r.index,1));
  return()=>removed.sort((a,b)=>a.index-b.index).forEach(r=>arr.splice(Math.min(r.index,arr.length),0,r.item))}
/* ================= metrics & polling ================= */
let lastAggAt=0;
function pushAgg(now){if(now-lastAggAt<400)return;lastAggAt=now;
  const on=onlineSrvs();const sum=k=>on.reduce((a,s)=>{const b=s.m[k];return a+(b.length?b[b.length-1].v:0)},0);
  [['cpu',on.length?sum('cpu')/on.length:0],['mem',on.length?sum('mem')/on.length:0],['io',sum('io')],['ni',sum('ni')],['no',sum('no')]]
  .forEach(p=>{const buf=state.agg[p[0]];buf.push({t:now,v:p[1]});if(buf.length>1800)buf.shift()})}
let lastMetricAt=0;
function advanceMetrics(now){if(now-lastMetricAt<500)return;lastMetricAt=now;
  let any=false;
state.servers.forEach(s=>{if(s.status!=='online')return;
    ['cpu','mem','io','ni','no'].forEach(k=>{const buf=s.m[k];const last=buf[buf.length-1];if(!last||now-last.t<400)return;
      buf.push({t:now,v:last.v});if(buf.length>1800)buf.shift();any=true})});
  if(any)pushAgg(now)}
let pollTimer=null,slowTimer=null,tickTimer=null,autoStarting=false,coreBusy=false,slowBusy=false;
let liveSources=null,liveRetry=0,liveRetryTimer=null;
function mergeWorker(w){const i=dataCache.workers.findIndex(x=>x.id===w.id);if(i<0)dataCache.workers.push(w);else dataCache.workers[i]=w}
function mergeJob(j){const i=dataCache.jobs.findIndex(x=>x.id===j.id);if(i<0)dataCache.jobs.push(j);else dataCache.jobs[i]=j}
function patchRange(rangeId,nextId,jobId){
  if(!(rangeId>0)||!(nextId>0))return;
  dataCache.jobs.forEach(j=>{
    if(jobId&&j.id!==jobId)return;
    (j.ranges||[]).forEach(r=>{if(r.id===rangeId&&nextId>r.next_id)r.next_id=nextId})})}
let liveRefreshQueued=false;
function queueLiveRefresh(){
  if(liveRefreshQueued)return;liveRefreshQueued=true;
  const flush=()=>{liveRefreshQueued=false;rebuildCore();softRefresh()};
  if(typeof requestAnimationFrame==='function')requestAnimationFrame(flush);else setTimeout(flush,0);
}
function handleLive(name,data){
  const snapshot=Array.isArray(data),rows=snapshot?data:[data];
  if(name==='worker.update'){if(snapshot)dataCache.workers=rows.slice();else rows.forEach(mergeWorker)}
  else if(name==='worker.delete')rows.forEach(x=>{dataCache.workers=dataCache.workers.filter(w=>w.id!==x.id);delete dataCache.workerMetrics[x.id]});
  else if(name==='job.update'||name==='job.create'){if(snapshot)dataCache.jobs=rows.slice();else rows.forEach(mergeJob)}
  else if(name==='job.delete'){const ids=rows.reduce((a,x)=>a.concat([x.id,x.job_id].filter(Boolean)),[]);dataCache.jobs=dataCache.jobs.filter(j=>!ids.includes(j.id))}
  else if(name==='worker.metrics'||name==='job.metrics'){
    if(snapshot){
      if(name==='worker.metrics')dataCache.workerMetrics={};
      else dataCache.jobMetrics={};
    }
    rows.forEach(m=>{
      if(name==='worker.metrics'&&m.worker_id)dataCache.workerMetrics[m.worker_id]=m;
      if(name==='job.metrics'&&m.job_id)dataCache.jobMetrics[m.job_id]=m;
      patchRange(m.range_id,m.next_id,m.job_id)})}
  else if(name==='event'){if(snapshot)dataCache.events=rows.slice(0,80);else{dataCache.events.unshift(rows[0]);dataCache.events=dataCache.events.slice(0,80)}}
  else if(name==='video.update'){const mapped=rows.map(mapVideo);
    if(snapshot)state.videos=mapped;else mapped.forEach(mv=>{const i=state.videos.findIndex(v=>v.nid===mv.nid);if(i<0)state.videos.unshift(mv);else state.videos[i]=mv})}
  else if(name==='video.delete'){const gone=rows.reduce((a,x)=>a.concat(x.ids||[x.id]),[]);
    state.videos=state.videos.filter(v=>!gone.includes(v.nid))}
  else return;
  queueLiveRefresh()}
function scheduleLiveRetry(){
  if(liveRetryTimer||!Auth.access)return;
  const wait=Math.min(30000,1000*Math.pow(2,liveRetry++));
  liveRetryTimer=setTimeout(async()=>{liveRetryTimer=null;
    if(Auth.refresh)await Auth.doRefresh();
    startLive()},wait)}
function stopLive(){
  if(liveRetryTimer){clearTimeout(liveRetryTimer);liveRetryTimer=null}
  if(liveSources){liveSources.forEach(es=>{try{es.close()}catch(e){}});liveSources=null}}
function startLive(){
  if(liveRetryTimer||!Auth.access)return;
  stopLive();liveSources=[];
  const token='token='+encodeURIComponent(Auth.access);
  // One EventSource carries every live feed. Separate connections used to
  // exhaust the browser's six HTTP/1.1 sockets per origin and stall all API
  // calls once the sixth stream opened.
  const es=new EventSource(API_BASE+'/stream/updates?'+token);
  ['worker.update','worker.delete','worker.metrics','job.update','job.create','job.delete','job.metrics','video.update','video.delete','event']
    .forEach(n=>es.addEventListener(n,e=>{try{handleLive(n,JSON.parse(e.data))}catch(err){}}));
  es.onopen=()=>{liveRetry=0};
  es.onerror=()=>{es.close();stopLive();scheduleLiveRetry()};
  liveSources.push(es)}
async function request(path,opts,msg){
  api.pending++;api.lastError=null;syncUI();
  try{const res=await apiFetch(path,opts);if(msg)toast(msg,{type:'success'});
    // Successful empty responses (204/200 without a body, e.g. job lifecycle
    // actions and deletes) return null from apiFetch. Treat them as success so
    // callers do not mistake them for failed requests.
    return res===null?{}:res}
  catch(e){api.lastError=e;if(e.status!==401)toast(e.message||'Ошибка запроса',{type:'error'});return null}
  finally{api.pending--;syncUI()}
}
async function reload(msg){
  await loadCoreData();
  await Promise.all([loadVideos(),loadViews()]);
  softRefresh();if(msg)toast(msg,{type:'success'})}
function uiTick(){if(document.hidden||!Auth.access)return;
  advanceMetrics(Date.now());updateTopbar();if(page&&page.tick)page.tick();drawerTick()}
function startPolling(){
  if(pollTimer)return;
  startLive();
  // Slow safety net, live data arrives over SSE
  pollTimer=setInterval(async()=>{if(document.hidden||!Auth.access||coreBusy)return;coreBusy=true;
    try{await loadCoreData();softRefresh();autoQueueTick()}finally{coreBusy=false}},30000);
  slowTimer=setInterval(async()=>{if(document.hidden||!Auth.access||slowBusy)return;slowBusy=true;
    try{await loadVideos();await loadViews();softRefresh()}finally{slowBusy=false}},6000);
  if(!tickTimer)tickTimer=setInterval(uiTick,500)}
function stopPolling(){stopLive();if(pollTimer){clearInterval(pollTimer);pollTimer=null}if(slowTimer){clearInterval(slowTimer);slowTimer=null}if(tickTimer){clearInterval(tickTimer);tickTimer=null}}
document.addEventListener('visibilitychange',()=>{if(document.hidden||!Auth.access)return;
  if(!liveSources)startLive();
  loadCoreData().then(()=>{softRefresh();uiTick()})});
function autoQueueTick(){
  if(!state.ui.autoQueue||autoStarting||!Auth.access)return;
  if(state.tasks.filter(t=>t.status==='running').length>=2)return;
  const q=state.tasks.filter(t=>t.status==='queued'&&t.rawStatus==='created').sort((a,b)=>a.order-b.order)[0];
  if(!q)return;autoStarting=true;
  request('/jobs/'+q.nid+'/start',{method:'POST'})
    .then(()=>loadCoreData().then(softRefresh))
    .finally(()=>{autoStarting=false})}
async function setPriority(t,priority){
  if(!t||!t.raw)return null;
  const cfg=JSON.parse(JSON.stringify(t.raw.config||{}));cfg.priority=Math.max(0,priority);
  return request('/jobs/'+t.nid,{method:'PATCH',body:JSON.stringify({config:cfg})})}
function taskStatusFor(status){return TASK_STATUS[status]||'queued'}
/* ================= charts ================= */

function createChart(canvas,cfg){const ctx=canvas.getContext('2d');let W=0,H=0,hover=null;
  function resize(){const dpr=Math.min(window.devicePixelRatio||1,2);W=canvas.clientWidth;H=canvas.clientHeight;canvas.width=Math.max(1,W*dpr);canvas.height=Math.max(1,H*dpr);ctx.setTransform(dpr,0,0,dpr,0,0)}
  resize();const ro=new ResizeObserver(resize);ro.observe(canvas);
  const mm=e=>{const r=canvas.getBoundingClientRect();hover={x:e.clientX-r.left}};
  const ml=()=>hover=null;canvas.addEventListener('mousemove',mm);canvas.addEventListener('mouseleave',ml);
  return{destroy(){ro.disconnect();canvas.removeEventListener('mousemove',mm);canvas.removeEventListener('mouseleave',ml)},
  draw(now){if(W<10)return;const win=(state.ui.monRange||60)*1000;const right=state.ui.chartsPaused?state.ui.pausedAt:now;const left=right-win;
    const padL=44,padR=12,padT=10,padB=20;const iw=W-padL-padR,ih=H-padT-padB;
    ctx.clearRect(0,0,W,H);
    const series=cfg.series.map(s=>({...s,pts:s.data().filter(p=>p.t>=left-1500)}));
    let mx=cfg.max||0;series.forEach(s=>s.pts.forEach(p=>{if(p.v>mx)mx=p.v}));mx=cfg.max||niceMax(mx*1.15);
    ctx.font='600 9.5px JetBrains Mono,monospace';ctx.textBaseline='middle';
    for(let i=0;i<=4;i++){const y=padT+ih*i/4;ctx.strokeStyle='rgba(125,155,225,.1)';ctx.beginPath();ctx.moveTo(padL,y);ctx.lineTo(W-padR,y);ctx.stroke();
      ctx.fillStyle='#5b6580';ctx.textAlign='right';const val=mx*(1-i/4);ctx.fillText(cfg.fmt?cfg.fmt(val):Math.round(val),padL-7,y)}
    ctx.textAlign='center';ctx.fillStyle='#5b6580';
    [['−'+Math.round(win/1000)+'с',left],['−'+Math.round(win/2000)+'с',left+win/2],['сейчас',right]].forEach(p=>{ctx.fillText(p[0],padL+(p[1]-left)/win*iw,H-8)});
    const X=t=>padL+(t-left)/win*iw,Y=v=>padT+ih-(v/mx)*ih;
    series.forEach((s,si)=>{if(s.pts.length<2)return;
      if(cfg.fill){const g=ctx.createLinearGradient(0,padT,0,padT+ih);g.addColorStop(0,s.color+'38');g.addColorStop(1,s.color+'00');
        ctx.beginPath();ctx.moveTo(X(s.pts[0].t),Y(s.pts[0].v));s.pts.forEach(p=>ctx.lineTo(X(p.t),Y(p.v)));
        ctx.lineTo(X(s.pts[s.pts.length-1].t),padT+ih);ctx.lineTo(X(s.pts[0].t),padT+ih);ctx.closePath();ctx.fillStyle=g;ctx.fill()}
      ctx.beginPath();ctx.moveTo(X(s.pts[0].t),Y(s.pts[0].v));s.pts.forEach(p=>ctx.lineTo(X(p.t),Y(p.v)));
      ctx.strokeStyle=s.color;ctx.lineWidth=2;ctx.lineJoin='round';ctx.shadowColor=s.color;ctx.shadowBlur=6;ctx.stroke();ctx.shadowBlur=0;
      const lp=s.pts[s.pts.length-1];ctx.beginPath();ctx.arc(X(lp.t),Y(lp.v),3,0,7);ctx.fillStyle=s.color;ctx.fill()});
    if(hover&&hover.x>padL&&hover.x<W-padR){const t=left+(hover.x-padL)/iw*win;
      ctx.strokeStyle='rgba(233,238,251,.25)';ctx.setLineDash([4,4]);ctx.beginPath();ctx.moveTo(hover.x,padT);ctx.lineTo(hover.x,padT+ih);ctx.stroke();ctx.setLineDash([]);
      const rows=series.map(s=>{let best=null,bd=1e15;s.pts.forEach(p=>{const d=Math.abs(p.t-t);if(d<bd){bd=d;best=p}});return{s,v:best?best.v:0}});
      const bw=132,bh=16+rows.length*15;let bx=hover.x+12;if(bx+bw>W-6)bx=hover.x-bw-12;const by=padT+6;
      ctx.fillStyle='rgba(8,12,24,.94)';ctx.strokeStyle='rgba(125,155,225,.35)';ctx.beginPath();ctx.roundRect(bx,by,bw,bh,8);ctx.fill();ctx.stroke();
      ctx.textAlign='left';rows.forEach((r,i)=>{const y=by+13+i*15;ctx.fillStyle=r.s.color;ctx.fillRect(bx+9,y-3,8,3);
        ctx.fillStyle='#c6d2ee';ctx.fillText(r.s.label+': '+(cfg.fmt?cfg.fmt(r.v):r.v.toFixed(1))+(cfg.unit||''),bx+23,y)})}
  }}}
function spark(buf,color,w,h){w=w||110;h=h||34;const pts=buf.slice(-40);if(pts.length<2)return'';
  const mx=Math.max(...pts.map(p=>p.v),1);const d=pts.map((p,i)=>(i/(pts.length-1)*w).toFixed(1)+','+(h-2-p.v/mx*(h-5)).toFixed(1)).join(' ');
  return'<svg class="spark" width="'+w+'" height="'+h+'" viewBox="0 0 '+w+' '+h+'"><polyline points="'+d+'" fill="none" stroke="'+color+'" stroke-width="1.8" stroke-linejoin="round" opacity=".9"/></svg>'}
/* ================= video thumbnails ================= */
function posterImg(v,style,alt){const hue=Number(v.kid)%360;const label=String(v.kid).slice(-5);
  const svg='<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 180"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl('+hue+',45%,16%)"/><stop offset="1" stop-color="hsl('+((hue+70)%360)+',55%,8%)"/></linearGradient></defs><rect width="320" height="180" fill="url(#g)"/><path d="M160 52l38 22v44l-38 22-38-22V74z" fill="none" stroke="#22d3ee" stroke-width="3"/><path d="M152 82v28l22-14z" fill="#22d3ee"/><text x="160" y="160" text-anchor="middle" font-family="monospace" font-size="13" fill="#8f9ab8">'+label+'</text></svg>';
  const fallback='data:image/svg+xml,'+encodeURIComponent(svg);
  const attrs=(style?' style="'+style+'"':'')+' alt="'+esc(alt||('Видео '+v.kid))+'" loading="lazy"';
  if(v.thumb)return '<img src="'+esc(v.thumb)+'"'+attrs+' data-fallback="'+esc(fallback)+'" onerror="if(this.dataset.fallback){this.onerror=null;this.src=this.dataset.fallback}">';
  return '<img src="'+fallback+'"'+attrs+'>'}
/* ================= router / shell ================= */
const NAV=[['dashboard','Обзор','grid','системная сводка'],['servers','Серверы','server','пул агентов'],['monitoring','Мониторинг','activity','метрики · ssh'],['tasks','Задачи','tasks','парсинг · скачивание'],['videos','База видео','db','метаданные kinescope'],['gallery','Галерея','film','листалка']];
let page=null,navSig='';
function renderNav(){const nav=$('#nav');if(!nav)return;
  const counts={servers:state.servers.length,tasks:state.tasks.filter(t=>t.status==='running'||t.status==='queued').length,videos:state.videos.length,gallery:state.videos.filter(v=>v.status==='done').length};
  const sig=state.ui.page+'|'+counts.servers+'|'+counts.tasks+'|'+counts.videos+'|'+counts.gallery;
  if(sig===navSig)return;navSig=sig;
  // Build the menu once. Counts and the active item are patched in place so
  // live data updates never replace the links or replay their hover styles.
  if(!nav.childElementCount){
    nav.innerHTML=NAV.map(n=>'<a href="#/'+n[0]+'" data-nav="'+n[0]+'">'+icon(n[2],18)+'<span>'+n[1]+'</span>'+(counts[n[0]]!=null?'<span class="cnt" data-nav-cnt="'+n[0]+'"></span>':'')+'</a>').join('');
  }
  NAV.forEach(n=>{
    const a=nav.querySelector('[data-nav="'+n[0]+'"]');if(!a)return;
    const on=state.ui.page===n[0];
    if(a.classList.contains('on')!==on)a.classList.toggle('on',on);
    const cnt=a.querySelector('[data-nav-cnt]');
    if(cnt)setText(cnt,String(counts[n[0]]));
  })}
function updateTopbar(){const n=NAV.find(x=>x[0]===state.ui.page)||NAV[0];

  setText($('#tb-title'),n[1]);setText($('#tb-sub'),n[3]);
  setText($('#tb-clock'),fmtTime(Date.now()));

  const on=onlineSrvs().length;
  const agentsEl=$('#tb-agents');
  if(agentsEl){
    if(!agentsEl.querySelector('b'))agentsEl.innerHTML=icon('server',14)+' агенты <b></b>';
    setText(agentsEl.querySelector('b'),on+'/'+state.servers.length);
  }
  const liveChip=$('#tb-live'),liveLabel=$('#tb-live-label'),liveTime=$('#tb-uptime');
  if(liveChip&&liveLabel&&liveTime){
    const online=onlineSrvs();
    const live=online.length>0;
    liveChip.classList.toggle('off',!live);
    const text=live?'ONLINE':'OFFLINE';
    setText(liveLabel,text);
    const uptime=live?fmtUptime(Math.max(...online.map(serverUptime))):'0';
    setText(liveTime,uptime);
    liveChip.title=live?'Аптайм фермы: '+uptime:'Нет онлайн-агентов';
  }
  const sbAgents=$('#sb-agents');if(sbAgents)setText(sbAgents,on+'/'+state.servers.length);
  const sbCore=$('#sb-core');if(sbCore)setText(sbCore,Auth.access?'healthy':'offline');
  const netRate=onlineSrvs().reduce((a,s)=>a+(s.netRate||0),0)/1e6;
  const netEl=$('#tb-net');
  if(netEl){
    if(!netEl.querySelector('b'))netEl.innerHTML=icon('download',14)+' <b></b> МБ/с';
    setText(netEl.querySelector('b'),netRate.toFixed(1));
  }
  const snd=$('#snd-btn');if(snd&&snd.dataset.on!==String(state.ui.sound)){snd.dataset.on=String(state.ui.sound);snd.innerHTML=icon(state.ui.sound?'sound':'mute',17)}
  renderNav()}
function navigate(){const h=(location.hash||'#/dashboard').slice(2);const name=h.split('?')[0];
  state.ui.page=Pages[name]?name:'dashboard';document.body.classList.remove('nav-open');
  const hb=$('.hamb');if(hb)hb.setAttribute('aria-expanded','false');
  if(page&&page.destroy)page.destroy();page=Pages[state.ui.page];
  const el=$('#page');el.innerHTML='';page.render(el);if(page.mount)page.mount();updateTopbar();window.scrollTo(0,0)}
function refresh(){if(!page)return;if(page.destroy)page.destroy();const el=$('#page');el.innerHTML='';page.render(el);if(page.mount)page.mount();updateTopbar()}
window.addEventListener('hashchange',navigate);
function go(p){if(state.ui.page===p)refresh();else location.hash='#/'+p}
/* ================= shared UI bits ================= */
const badge=s=>'<span class="badge b-'+s+'"><i></i>'+(STATUS_RU[s]||s)+'</span>';
const srvTag=s=>'<span class="srv-tag">'+icon('server',12)+esc(s.label)+'</span>';
const last=(buf)=>buf.length?buf[buf.length-1].v:0;
function loadRows(s){const cpu=last(s.m.cpu),mem=last(s.m.mem),dp=s.diskUsed/s.disk*100;
  return'<div class="loadrow"><span>CPU</span><div class="bar"><i style="width:'+cpu+'%"></i></div><span class="val">'+Math.round(cpu)+'%</span></div>'+
  '<div class="loadrow"><span>MEM</span><div class="bar m"><i style="width:'+mem+'%"></i></div><span class="val">'+Math.round(mem)+'%</span></div>'+
  '<div class="loadrow"><span>Диск</span><div class="bar a"><i style="width:'+dp+'%"></i></div><span class="val">'+Math.round(dp)+'%</span></div>'}
function patchLoadRows(root,s){
  const vals=[last(s.m.cpu),last(s.m.mem),s.diskUsed/s.disk*100];
  root.querySelectorAll('.loadrow').forEach((row,i)=>{
    const bar=row.querySelector('.bar>i');const w=vals[i]+'%';
    if(bar&&bar.style.width!==w)bar.style.width=w;
    const val=row.querySelector('.val');if(val)setText(val,Math.round(vals[i])+'%');
  });
}
function setBadge(el,status){
  if(!el||el.dataset.status===status)return;
  el.dataset.status=status;el.className='badge b-'+status;
  el.innerHTML='<i></i>'+(STATUS_RU[status]||status);
}
function taskProgress(t){return t.type==='parse'?(t.total?t.scanned/t.total*100:(t.open?0:0)):(t.total?t.done/t.total*100:0)}
function taskIndeterminate(t){return t.status==='running'&&(t.type==='download'?t.done<t.total:!(t.total>0))}
function taskSub(t){return t.type==='parse'?(t.open?fmtN(t.scanned)+' ID · найдено '+t.found:fmtN(t.scanned)+' / '+fmtN(t.total)+' ID · найдено '+t.found):t.done+' / '+fmtFiles(t.total)}
function taskSpeed(t){if(t.status!=='running')return'—';if(t.type==='parse')return t.speed>0?fmtN(t.speed)+' ID/с':'—';return t.speed>0?t.speed.toFixed(1)+' МБ/с':'—'}
const sizeText=b=>Number(b)>0?fmtB(b):'—';
const durText=s=>Number(s)>0?fmtDur(s):'—';
function setText(el,v){if(el&&el.textContent!==v)el.textContent=v}
function setHidden(el,h){if(el&&el.hidden!==h)el.hidden=h}
function setClass(el,c){if(el&&el.className!==c)el.className=c}
function taskRowHtml(t){
  return '<div class="card trow" data-action="task-open" data-id="'+t.id+'" data-tid="'+t.id+'">'+
   '<input type="checkbox" data-change="t-check" data-id="'+t.id+'" aria-label="Выбрать">'+
   '<span class="grip" data-f="grip"></span>'+
   '<span class="ttype '+t.type+'">'+icon(t.type==='parse'?'search':'download',18)+'</span>'+
   '<div style="min-width:0"><div class="name" data-f="name"></div><div class="params" data-f="params"></div><div class="trow-alert" data-f="alerts" style="display:none"></div></div>'+
   '<div class="prog"><div class="bar" data-f="barwrap"><i data-f="bar"></i></div><div class="sub"><span data-f="sub"></span><span data-f="pct"></span></div></div>'+
   '<div class="speed"><span data-f="speed"></span><small data-f="eta"></small></div>'+
   '<div class="acts"><span class="badge" data-f="badge"></span>'+
    '<button class="ibtn" data-action="task-start" data-id="'+t.id+'" data-f="act-start" title="Запустить">'+icon('play',15)+'</button>'+
    '<button class="ibtn" data-action="task-pause" data-id="'+t.id+'" data-f="act-pause" title="Пауза">'+icon('pause',15)+'</button>'+
    '<button class="ibtn danger" data-action="task-stop" data-id="'+t.id+'" data-f="act-stop" title="Остановить">'+icon('stop',14)+'</button>'+
    '<button class="ibtn" data-action="task-repeat" data-id="'+t.id+'" data-f="act-repeat" title="Повторить">'+icon('refresh',15)+'</button>'+
    '<button class="ibtn danger" data-action="task-del" data-id="'+t.id+'" data-f="act-del" title="Удалить">'+icon('trash',15)+'</button>'+
   '</div></div>';
}
function patchTaskRow(row,t){
  const q=f=>row.querySelector('[data-f="'+f+'"]');
  const sel=state.ui.tSel.has(t.id);
  setClass(row,'card trow'+(sel?' sel':''));
  const drag=String(t.status==='queued'&&t.rawStatus==='created');
  if(row.getAttribute('draggable')!==drag)row.setAttribute('draggable',drag);
  const cb=row.querySelector('input[type=checkbox]');
  if(cb&&cb.checked!==sel)cb.checked=sel;
  const grip=q('grip');
  const gtitle=t.status==='queued'?'Перетащите для смены приоритета':'';
  if(grip){if(grip.title!==gtitle)grip.title=gtitle;
    const gstate=t.status==='queued'&&t.rawStatus==='created'?'on':'off';
    if(grip.dataset.on!==gstate){grip.dataset.on=gstate;grip.innerHTML=gstate==='on'?icon('grip',15):''}}
  setText(q('name'),t.title);
  setText(q('params'),t.type==='parse'?fmtN(t.params.from)+' → '+fmtN(t.params.to)+' · '+t.params.strategy:'стратегия: '+t.params.strategy+' · '+fmtFiles(t.total));
  const al=q('alerts');
  if(al){const sig=(t.alerts||[]).join('|');
    if(al.dataset.sig!==sig){al.dataset.sig=sig;al.innerHTML=t.alerts.length?icon('alert',11)+' '+t.alerts.map(esc).join(' · '):''}
    setHidden(al,!t.alerts.length)}
  const pct=taskProgress(t);const ind=taskIndeterminate(t);
  const wrap=q('barwrap');if(wrap)setClass(wrap,'bar'+(t.status==='running'?' run':'')+(ind?' indeterminate':''));
  const bar=q('bar');if(bar){const w=pct+'%';if(bar.style.width!==w)bar.style.width=w}
  setText(q('sub'),taskSub(t));
  setText(q('pct'),ind?'качается':Math.round(pct)+'%');
  setText(q('speed'),taskSpeed(t));
  setText(q('eta'),'ETA '+fmtEta(t.eta));
  const badgeEl=q('badge');
  if(badgeEl&&badgeEl.dataset.status!==t.status){badgeEl.dataset.status=t.status;badgeEl.className='badge b-'+t.status;badgeEl.innerHTML='<i></i>'+(STATUS_RU[t.status]||t.status)}
  const canStart=t.status==='paused'||(t.status==='queued'&&t.rawStatus==='created');
  const start=q('act-start');setHidden(start,!canStart);
  if(start&&start.title!==(t.status==='paused'?'Продолжить':'Запустить'))start.title=t.status==='paused'?'Продолжить':'Запустить';
  setHidden(q('act-pause'),t.status!=='running');
  setHidden(q('act-stop'),!(t.status==='running'||t.status==='paused'));
  setHidden(q('act-repeat'),!['done','stopped','failed'].includes(t.status));
  setHidden(q('act-del'),false);
}
function downloadPctLabel(t){
  const pct=taskProgress(t);
  const dlBytes=t.items.reduce((a,it)=>a+(it.bytes||0),0);
  const live=t.active>0;
  return t.status==='error'?'ошибка':live?(dlBytes>0?fmtB(dlBytes):'качается'):Math.round(pct)+'%';
}
function downloadRowHtml(t){
  const id=t.id;
  return '<div class="dlrow" data-action="task-open" data-id="'+id+'" data-dlid="'+id+'">'+
   '<span class="dl-dot" data-f="dldot"></span>'+
   '<span class="dl-title" data-f="dltitle"></span>'+
   '<span class="badge" data-f="dlbadge"></span>'+
   '<span class="dl-pct mono" data-f="dlpct"></span>'+
   '<span class="dl-speed mono" data-f="dlspeed"></span>'+
   '<span class="dl-acts">'+
    '<button class="ibtn" data-action="task-pause" data-id="'+id+'" data-f="dl-pause" title="Пауза">'+icon('pause',13)+'</button>'+
    '<button class="ibtn danger" data-action="task-stop" data-id="'+id+'" data-f="dl-stop" title="Остановить">'+icon('stop',12)+'</button>'+
    '<button class="ibtn" data-action="task-start" data-id="'+id+'" data-f="dl-start" title="Запустить">'+icon('play',13)+'</button>'+
    '<button class="ibtn" data-action="task-repeat" data-id="'+id+'" data-f="dl-repeat" title="Повторить">'+icon('refresh',13)+'</button>'+
    '<button class="ibtn danger" data-action="task-del" data-id="'+id+'" data-f="dl-del" title="Удалить">'+icon('trash',13)+'</button>'+
   '</span></div>';
}
function patchDownloadRow(row,t){
  const q=f=>row.querySelector('[data-f="'+f+'"]');
  setClass(q('dldot'),'dl-dot '+t.status);
  const title=q('dltitle');if(title&&title.textContent!==t.title)title.textContent=t.title;
  if(title&&title.title!==t.title)title.title=t.title;
  const badgeEl=q('dlbadge');
  if(badgeEl&&badgeEl.dataset.status!==t.status){badgeEl.dataset.status=t.status;badgeEl.className='badge b-'+t.status;badgeEl.innerHTML='<i></i>'+(STATUS_RU[t.status]||t.status)}
  setText(q('dlpct'),downloadPctLabel(t));
  setText(q('dlspeed'),taskSpeed(t));
  setHidden(q('dl-pause'),t.status!=='running');
  setHidden(q('dl-stop'),!(t.status==='running'||t.status==='paused'));
  const start=q('dl-start');
  const canStart=t.status==='paused'||(t.status==='queued'&&t.rawStatus==='created');
  setHidden(start,!canStart);
  if(start){const title=t.status==='paused'?'Продолжить':'Запустить';if(start.title!==title)start.title=title}
  setHidden(q('dl-repeat'),!['done','stopped','failed'].includes(t.status));
  setHidden(q('dl-del'),false);
}
function downloadSummary(dls){
  const total=dls.reduce((a,t)=>a+t.total,0);
  // "error" is terminal too. Excluding it left the header stuck at "32/47"
  // with a loading bar even after every file had finished or failed.
  const completed=dls.reduce((a,t)=>a+t.items.filter(it=>it.status==='done'||it.status==='missing'||it.status==='error').length,0);
  const failed=dls.reduce((a,t)=>a+t.items.filter(it=>it.status==='error').length,0);
  const pct=total?completed/total*100:0;
  const running=dls.filter(t=>t.status==='running');
  const queued=dls.filter(t=>t.status==='queued').length;
  const stopped=dls.filter(t=>t.status==='stopped').length;
  const paused=dls.filter(t=>t.status==='paused').length;
  const pending=dls.some(t=>t.items.some(it=>!['done','missing','error'].includes(it.status)));
  const speed=running.reduce((a,t)=>a+t.speed,0);
  const activeBytes=running.reduce((a,t)=>a+t.items.reduce((b,it)=>b+(it.bytes||0),0),0);
  const open=state.ui.tDownloadsOpen===null?dls.length<=8:state.ui.tDownloadsOpen;
  const canPause=running.length>0||queued>0;
  const canResume=paused>0;
  const canStop=canPause||canResume;
  const stateText=running.length?'качается '+running.length:queued?'ожидает агента '+queued:paused?'на паузе '+paused:stopped?'остановлено '+stopped:'завершено';
  const subText=pending?(running.length?'в процессе':queued?'ожидает агента':paused?'на паузе':stopped?'остановлено':'в процессе'):'завершено';
  return {total,completed,failed,pct,running,queued,stopped,paused,pending,speed,activeBytes,open,canPause,canResume,canStop,stateText,subText};
}
function downloadGroupHtml(){
  return '<div class="card dlg" data-f="dlg">'+
   '<div class="dlg-head">'+
    '<span class="ttype download">'+icon('download',18)+'</span>'+
    '<div class="dlg-name"><b>Автоскачивание</b><small data-f="dlsummary"></small></div>'+
    '<div class="dlg-prog"><div class="bar" data-f="dlbarwrap"><i data-f="dlbar"></i></div><div class="sub"><span data-f="dlcount"></span><span data-f="dlstate"></span></div></div>'+
    '<div class="dlg-speed"><span data-f="dlspeedall"></span><small data-f="dlsub"></small></div>'+
    '<div class="dlg-acts">'+
      '<button class="btn sm dlg-pause" data-action="t-dl-pause" data-f="dl-pause" title="Приостановить все загрузки">'+icon('pause',12)+'<span>Пауза</span></button>'+
      '<button class="btn sm dlg-resume" data-action="t-dl-resume" data-f="dl-resume" title="Продолжить все загрузки">'+icon('play',12)+'<span>Дальше</span></button>'+
      '<button class="btn sm danger dlg-stop" data-action="t-dl-stop" data-f="dl-stop" title="Остановить автоскачивание">'+icon('stop',12)+'<span>Стоп</span></button>'+
      '<button class="ibtn" data-action="t-dl-toggle" data-f="dl-toggle"><span data-f="chevL">'+icon('chevL',15)+'</span><span data-f="chevR">'+icon('chevR',15)+'</span></button>'+
    '</div>'+
   '</div>'+
   '<div class="dlg-rows" data-f="dlrows"></div>'+
  '</div>';
}
function patchDownloadGroup(dlg,dls,rowMap){
  const g=downloadSummary(dls);
  const q=f=>dlg.querySelector('[data-f="'+f+'"]');
  setText(q('dlsummary'),dls.length+' видео · '+g.stateText+(g.activeBytes?' · '+fmtB(g.activeBytes):'')+(g.queued?' · в очереди '+g.queued:'')+(g.failed?' · ошибок '+g.failed:''));
  const wrap=q('dlbarwrap');if(wrap)setClass(wrap,'bar'+(g.running.length?' run indeterminate':''));
  const bar=q('dlbar');if(bar){const w=g.pct+'%';if(bar.style.width!==w)bar.style.width=w}
  setText(q('dlcount'),g.completed+' / '+fmtFiles(g.total));
  setText(q('dlstate'),g.running.length?'качается':g.paused?'пауза':g.pending?'ожидает':Math.round(g.pct)+'%');
  setText(q('dlspeedall'),g.speed>0?g.speed.toFixed(1)+' МБ/с':'—');
  setText(q('dlsub'),g.subText);
  setHidden(q('dl-pause'),!g.canPause);
  setHidden(q('dl-resume'),!g.canResume);
  setHidden(q('dl-stop'),!g.canStop);
  const toggle=q('dl-toggle');if(toggle){const title=g.open?'Свернуть':'Развернуть';if(toggle.title!==title)toggle.title=title}
  setHidden(q('chevL'),!g.open);setHidden(q('chevR'),g.open);
  const rowsBox=q('dlrows');
  if(rowsBox){
    const boxDisplay=g.open?'':'none';if(rowsBox.style.display!==boxDisplay)rowsBox.style.display=boxDisplay;
    if(!g.open){
      if(rowMap.size){for(const row of rowMap.values())row.remove();rowMap.clear()}
      if(rowsBox.childElementCount)rowsBox.innerHTML='';
    }else{
      const ids=new Set(dls.map(t=>t.id));
      for(const [id,row] of rowMap){if(!ids.has(id)){row.remove();rowMap.delete(id)}}
      dls.forEach((t,i)=>{
        let row=rowMap.get(t.id);
        if(!row){const tmp=document.createElement('div');tmp.innerHTML=downloadRowHtml(t);row=tmp.firstElementChild;patchDownloadRow(row,t);rowMap.set(t.id,row)}
        else patchDownloadRow(row,t);
        if(rowsBox.children[i]!==row)rowsBox.insertBefore(row,rowsBox.children[i]||null);
      });
    }
  }
}
/* ================= PAGE: dashboard ================= */
function dashboardEvents(){
  return state.events.filter(e=>{
    const raw=e.raw||{};
    const op=String(raw.operation||'');
    const job=raw.job_id?(dashboardEvents.jobs||(dashboardEvents.jobs=new Map(dataCache.jobs.map(j=>[j.id,j])))).get(raw.job_id):null;
    // Individual auto-download jobs produce a created/started pair each.
    // Keep those in the journal, but do not flood the live feed with them.
    if(job&&job.config&&job.config.type==='download'&&['create','running'].includes(op))return false;
    return true;
  }).slice(0,14);
}
const Pages={};
Pages.dashboard={charts:[],
render(el){const done=state.videos.filter(v=>v.status==='done');const bytes=done.reduce((a,v)=>a+v.size,0);
  const run=state.tasks.filter(t=>t.status==='running').length;const on=onlineSrvs().length;
  el.innerHTML=
  '<div class="stats">'+
   [['server','Агенты онлайн',on+'<span class="dim" style="font-size:18px"> / '+state.servers.length+'</span>','var(--cyan)','rgba(34,211,238,.13)',state.agg.cpu,'#22d3ee'],
    ['db','Видео в базе',fmtN(state.videos.length),'var(--violet)','rgba(167,139,250,.13)',state.agg.mem,'#a78bfa'],
    ['hdd','Скачано данных',fmtB(bytes),'var(--green)','rgba(52,211,153,.13)',state.agg.io,'#34d399'],
    ['zap','Активные задачи',run,'var(--amber)','rgba(251,191,36,.13)',state.agg.no,'#fbbf24']]
   .map((s,i)=>'<div class="card stat reveal" style="--d:'+(i*.07)+'s"><span class="ic" style="background:'+s[4]+';color:'+s[3]+'">'+icon(s[0],19)+'</span><div class="v" data-stat="'+i+'">'+s[2]+'</div><div class="l">'+s[1]+'</div>'+spark(s[5],s[6])+'</div>').join('')+
  '</div>'+
  '<div class="dash-grid">'+
   '<div class="card reveal" style="--d:.2s"><div class="card-h">'+icon('activity',17)+'<h3>Совокупный трафик фермы</h3><div class="legend" style="margin-left:auto"><span><i style="background:#34d399"></i>входящий</span><span><i style="background:#f472b6"></i>исходящий (раздача)</span></div></div>'+
    '<div class="card-b"><div class="chart-box" style="height:250px"><canvas id="ch-agg"></canvas></div></div></div>'+
   '<div class="card reveal" style="--d:.28s"><div class="card-h">'+icon('zap',16)+'<h3>Живые события</h3><span class="live-dot" style="margin-left:auto"></span></div>'+
    '<div class="card-b"><div class="feed" id="dash-feed"></div></div></div>'+
  '</div>'+
  '<div class="card reveal" style="--d:.34s;margin-top:16px"><div class="card-h">'+icon('server',17)+'<h3>Пул агентов</h3>'+
   '<div style="margin-left:auto;display:flex;gap:8px"><button class="btn sm" data-action="quick-term">'+icon('term',14)+' Терминал</button><button class="btn sm" data-action="add-server">'+icon('plus',14)+' Сервер</button><button class="btn sm" data-action="new-task">'+icon('plus',14)+' Задача</button></div></div>'+
   '<div class="card-b"><div class="agrow" id="dash-agents"></div></div></div>';
  this.charts=[createChart($('#ch-agg'),{fill:true,unit:' МБ/с',fmt:v=>v.toFixed(0),series:[
    {label:'in',color:'#34d399',data:()=>state.agg.ni},{label:'out',color:'#f472b6',data:()=>state.agg.no}]})];
  this.update()},
update(){const feed=$('#dash-feed');const evs=dashboardEvents();
  const feedSig=evs.map(e=>e.t+e.msg).join('|');if(feed&&feed._sig!==feedSig){feed._sig=feedSig;feed.innerHTML=evs.length?evs.map(e=>'<div class="ev"><i style="background:'+(EV_COLORS[e.kind]||'var(--cyan)')+'"></i><span>'+esc(e.msg)+'</span><time>'+fmtTime(e.t)+'</time></div>').join(''):'<div class="feed-empty">Пока нет событий — они появятся при работе агентов.</div>'}
  const ag=$('#dash-agents');
  if(ag){
    const rows=ag._rows||(ag._rows=new Map());
    const ids=new Set(state.servers.map(s=>s.id));
    for(const [id,node] of rows){if(!ids.has(id)){node.remove();rows.delete(id)}}
    state.servers.forEach((s,i)=>{
      let node=rows.get(s.id);
      if(!node){
        const tmp=document.createElement('div');
        tmp.innerHTML='<div class="card agmini" data-action="srv-open" data-id="'+s.id+'"><div class="t"><span class="badge" data-f="badge"></span><b data-f="label"></b><span class="dim mono" style="margin-left:auto;font-size:10px" data-f="region"></span></div>'+loadRows(s)+'</div>';
        node=tmp.firstElementChild;rows.set(s.id,node);
      }
      const q=f=>node.querySelector('[data-f="'+f+'"]');
      setBadge(q('badge'),s.status);
      setText(q('label'),s.label);
      setText(q('region'),s.region);
      patchLoadRows(node,s);
      if(ag.children[i]!==node)ag.insertBefore(node,ag.children[i]||null);
    });
  }
  const done=state.videos.filter(v=>v.status==='done');const bytes=done.reduce((a,v)=>a+v.size,0);
  const vals=[onlineSrvs().length+'<span class="dim" style="font-size:18px"> / '+state.servers.length+'</span>',fmtN(state.videos.length),fmtB(bytes),state.tasks.filter(t=>t.status==='running').length];
  vals.forEach((v,i)=>{const e=$('[data-stat="'+i+'"]');if(e&&e.innerHTML!==v)e.innerHTML=v})},
tick(){this.update()},
destroy(){this.charts.forEach(c=>c.destroy());this.charts=[]}};
/* ================= PAGE: servers ================= */
function serverCardHtml(s,reveal){
  return '<div class="card srv'+reveal+'" data-action="srv-open" data-id="'+s.id+'">'+
   '<div class="head"><span class="badge" data-f="badge"></span><b data-f="label"></b><span style="margin-left:auto;color:var(--cyan)">'+icon('server',16)+'</span></div>'+
   '<div class="host" data-f="host"></div>'+
   '<div class="specs" data-f="specs"></div>'+
   loadRows(s)+
   '<div class="srv-alert" data-f="alerts" style="display:none"></div>'+
   '<div class="provlog" data-f="provlog" style="display:none"></div>'+
   '<div class="foot"><span class="meta" data-f="meta"></span>'+
   '<button class="ibtn" data-action="srv-term" data-id="'+s.id+'" title="SSH-терминал">'+icon('term',15)+'</button>'+
   '<button class="ibtn" data-action="srv-restart" data-id="'+s.id+'" title="Перезапустить агент">'+icon('refresh',15)+'</button>'+
   '<button class="ibtn danger" data-action="srv-del" data-id="'+s.id+'" title="Удалить из пула">'+icon('trash',15)+'</button></div></div>';
}
function patchServerCard(card,s){
  const q=f=>card.querySelector('[data-f="'+f+'"]');
  setBadge(q('badge'),s.status);
  setText(q('label'),s.label);
  setText(q('host'),s.user+'@'+s.host+':'+s.port+' · '+s.region);
  setHTML(q('specs'),'<span>'+icon('cpu',13)+s.cpu+' потоков</span><span>'+icon('hdd',13)+'мин. свободно '+s.minFree+' ГБ</span>');
  patchLoadRows(card,s);
  const alerts=serverAlerts(s);const al=q('alerts');
  if(al){
    const sig=alerts.join('|');
    if(al.dataset.sig!==sig){al.dataset.sig=sig;al.innerHTML=alerts.length?icon('alert',13)+' '+alerts.map(esc).join(' · '):''}
    al.style.display=alerts.length?'':'none';
  }
  const prov=q('provlog');
  if(prov){
    if(s.status==='provisioning'){
      setHTML(prov,s.provLog.map(l=>'<div class="'+(l.c||'')+'">'+esc(l.text)+'</div>').join('')+'<div><span class="spin"></span> выполняется…</div>');
      prov.style.display='';
    }else{
      prov.style.display='none';
      if(prov.childElementCount)prov.innerHTML='';
    }
  }
  const vids=state.videos.filter(v=>v.serverId===s.id&&v.status==='done').length;
  setText(q('meta'),vids+' видео · '+fmtB(s.diskUsed)+' занято');
}
Pages.servers={
render(el){el.innerHTML='<div class="toolbar reveal"><div class="grow mut" style="font-size:13px">Бэкенд подключается по SSH и устанавливает агент через Ansible — сервер попадает в пул исполнителей.</div><button class="btn pri" data-action="add-server">'+icon('plus',15)+' Добавить сервер</button></div><div class="srv-grid" id="srv-grid"></div>';this._seen=false;this._rows=new Map();this.update()},
update(){const g=$('#srv-grid');if(!g)return;const reveal=this._seen?'':' reveal';this._seen=true;
  const rows=this._rows||(this._rows=new Map());
  const ids=new Set(state.servers.map(s=>s.id));
  for(const [id,node] of rows){if(!ids.has(id)){node.remove();rows.delete(id)}}
  state.servers.forEach((s,i)=>{
    let node=rows.get(s.id);
    if(!node){const tmp=document.createElement('div');tmp.innerHTML=serverCardHtml(s,reveal);node=tmp.firstElementChild;rows.set(s.id,node)}
    patchServerCard(node,s);
    if(g.children[i]!==node)g.insertBefore(node,g.children[i]||null);
  });
},
tick(){this.update()},
};
/* ================= PAGE: monitoring ================= */
function monTaskHtml(t){
  return '<div class="atask" data-action="task-open" data-id="'+t.id+'" data-mtid="'+t.id+'" style="cursor:pointer">'+
   '<div class="t"><span class="badge b-'+t.type+'"><i></i>'+t.type+'</span><b data-f="title"></b><span class="pct" data-f="pct"></span></div>'+
   '<div class="bar" data-f="barwrap"><i data-f="bar"></i></div>'+
   '<div class="mut mono" style="font-size:10.5px;margin-top:6px" data-f="sub"></div></div>';
}
function patchMonTask(node,t){
  const q=f=>node.querySelector('[data-f="'+f+'"]');
  const pct=taskProgress(t);const ind=taskIndeterminate(t);
  setText(q('title'),t.title);
  setText(q('pct'),ind?'качается':Math.round(pct)+'%');
  const wrap=q('barwrap');if(wrap)setClass(wrap,'bar'+(t.status==='running'?' run':'')+(ind?' indeterminate':''));
  const bar=q('bar');if(bar){const w=pct+'%';if(bar.style.width!==w)bar.style.width=w}
  setText(q('sub'),taskSub(t)+' · '+taskSpeed(t));
}
Pages.monitoring={charts:[],
render(el){const sid=state.ui.monServer;const s=sid==='all'?null:srv(sid);
  const src=k=>s?s.m[k]:state.agg[k];
  el.innerHTML='<div class="toolbar reveal"><div class="chips" id="mon-chips">'+
   '<button class="chip '+(sid==='all'?'on':'')+'" data-action="mon-server" data-id="all">'+icon('globe',13)+' Вся ферма</button>'+
state.servers.map(x=>'<button class="chip '+(sid===x.id?'on':'')+'" data-action="mon-server" data-id="'+x.id+'"><i style="width:7px;height:7px;border-radius:50%;background:'+(x.status==='online'?'var(--green)':'var(--red)')+'"></i>'+x.label+'</button>').join('')+'</div>'+
   '<div class="grow"></div><select id="mon-range" data-change="mon-range" style="width:130px"><option value="60"'+(state.ui.monRange===60?' selected':'')+'>окно · 60 с</option><option value="300"'+(state.ui.monRange===300?' selected':'')+'>окно · 5 мин</option><option value="900"'+(state.ui.monRange===900?' selected':'')+'>окно · 15 мин</option></select>'+
   '<button class="btn sm" data-action="mon-pause" id="mon-pause">'+icon(state.ui.chartsPaused?'play':'pause',14)+(state.ui.chartsPaused?' Продолжить':' Пауза')+'</button></div>'+
  '<div class="mon-grid">'+
   [['CPU','cpu','ch-cpu',[['CPU %','#22d3ee','cpu']],100,'%'],
    ['Память','mem','ch-mem',[['MEM %','#a78bfa','mem']],100,'%'],
    ['Диск · загрузка','io','ch-io',[['загрузка','#fbbf24','io']],100,'%'],
    ['Сеть','no','ch-net',[['входящий','#34d399','ni'],['исходящий','#f472b6','no']],0,' МБ/с']]
   .map((c,i)=>'<div class="card chart-card reveal" style="--d:'+(i*.06)+'s"><div class="card-h">'+icon(c[1]==='cpu'?'cpu':c[1]==='mem'?'ram':c[1]==='io'?'hdd':'net',16)+'<h3>'+c[0]+'</h3><span class="cur" id="cur-'+c[1]+'" style="color:'+c[3][0][1]+'"></span></div>'+
    '<div class="card-b"><div class="legend">'+c[3].map(l=>'<span><i style="background:'+l[1]+'"></i>'+l[0]+'</span>').join('')+'</div><div class="chart-box"><canvas id="'+c[2]+'"></canvas></div></div></div>').join('')+
  '</div>'+
  '<div class="mon-split">'+
   '<div class="card reveal" style="--d:.25s"><div class="card-h">'+icon('tasks',16)+'<h3>Задачи агента</h3></div><div class="card-b"><div class="agent-tasks" id="mon-tasks"></div></div></div>'+
   '<div class="reveal" style="--d:.3s" id="term-holder"></div>'+
  '</div>'+
  '<div class="card reveal" style="--d:.35s" id="ev-card"><div class="card-h">'+icon('tasks',16)+'<h3>Журнал событий</h3><span class="dim mono" id="ev-count" style="margin-left:auto;font-size:11px"></span></div>'+
   '<div class="card-b"><div class="toolbar" style="margin:0 0 12px">'+
    '<input id="ev-q" data-input="ev-q" placeholder="Поиск по сообщению, компоненту, операции" value="'+esc(state.ui.ev.q)+'" style="max-width:300px">'+
    '<select data-change="ev-level" style="width:150px"><option value="all">Все уровни</option>'+['Error','Warning','Info','Debug'].map(v=>'<option value="'+v+'"'+(state.ui.ev.level===v?' selected':'')+'>'+v+'</option>').join('')+'</select>'+
    '<select data-change="ev-result" style="width:150px"><option value="all">Все результаты</option>'+['success','fail'].map(v=>'<option value="'+v+'"'+(state.ui.ev.result===v?' selected':'')+'>'+v+'</option>').join('')+'</select>'+
    '<select data-change="ev-job" style="width:170px"><option value="all">Все задания</option>'+state.tasks.map(t=>'<option value="'+t.nid+'"'+(String(state.ui.ev.job)===String(t.nid)?' selected':'')+'>'+esc(t.title)+'</option>').join('')+'</select>'+
    '<select data-change="ev-server" style="width:160px"><option value="all">Все серверы</option>'+state.servers.map(s=>'<option value="'+s.nid+'"'+(String(state.ui.ev.server)===String(s.nid)?' selected':'')+'>'+esc(s.label)+'</option>').join('')+'</select>'+
    '<select data-change="ev-period" style="width:150px"><option value="all"'+(state.ui.ev.period==='all'?' selected':'')+'>Всё время</option><option value="1h"'+(state.ui.ev.period==='1h'?' selected':'')+'>Последний час</option><option value="24h"'+(state.ui.ev.period==='24h'?' selected':'')+'>Сутки</option><option value="7d"'+(state.ui.ev.period==='7d'?' selected':'')+'>Неделя</option></select>'+
   '</div><div class="evlist" id="ev-list"></div></div></div>';
  const mk=(id,series,max,unit,fmt)=>createChart($(id),{fill:true,max,unit,fmt,series:series.map(x=>({label:x[0],color:x[1],data:()=>{const cur=state.ui.monServer==='all'?null:srv(state.ui.monServer);return cur?cur.m[x[2]]:state.agg[x[2]]}}))});
  this.charts=[mk('#ch-cpu',[['CPU','#22d3ee','cpu']],100,'%',v=>Math.round(v)),
    mk('#ch-mem',[['MEM','#a78bfa','mem']],100,'%',v=>Math.round(v)),
    mk('#ch-io',[['загрузка','#fbbf24','io']],100,'%',v=>Math.round(v)),
    mk('#ch-net',[['in','#34d399','ni'],['out','#f472b6','no']],0,' МБ/с',v=>v.toFixed(0))];
  Term.mount($('#term-holder'),s||onlineSrvs()[0]||state.servers[0]);
  this._evAt=Date.now();this.loadEvents();
  this.update()},
update(){const sid=state.ui.monServer;const s=sid==='all'?null:srv(sid);const src=k=>s?s.m[k]:state.agg[k];
  [['cpu','%'],['mem','%'],['io','%'],['no',' МБ/с']].forEach(p=>{const e=$('#cur-'+p[0]);if(e)e.textContent=last(src(p[0])).toFixed(p[0]==='io'?0:(p[0]==='cpu'||p[0]==='mem'?0:1))+p[1]});
  const mt=$('#mon-tasks');
  if(mt){
    const ts=state.tasks.filter(t=>t.status==='running'||(t.status==='paused'&&t.type==='parse')).filter(t=>!s||t.type==='parse'||(t.items&&t.items.some(i=>i.serverId===s.id)));
    const rows=mt._rows||(mt._rows=new Map());
    const ids=new Set(ts.map(t=>t.id));
    for(const [id,node] of rows){if(!ids.has(id)){node.remove();rows.delete(id)}}
    const empty=mt.querySelector(':scope > .empty');
    if(!ts.length){
      for(const node of rows.values())node.remove();rows.clear();
      if(!empty)mt.innerHTML='<div class="empty" style="padding:26px">'+icon('check',26)+'<div>Нет активных задач на этом агенте</div></div>';
    }else{
      if(empty)empty.remove();
      ts.forEach((t,i)=>{
        let node=rows.get(t.id);
        if(!node){const tmp=document.createElement('div');tmp.innerHTML=monTaskHtml(t);node=tmp.firstElementChild;rows.set(t.id,node)}
        patchMonTask(node,t);
        if(mt.children[i]!==node)mt.insertBefore(node,mt.children[i]||null);
      });
    }
  }
  if(Date.now()-(this._evAt||0)>4000){this._evAt=Date.now();this.loadEvents()}},
loadEvents(){const f=state.ui.ev;const qs=new URLSearchParams({limit:'200'});
  if(f.q)qs.set('q',f.q);if(f.level!=='all')qs.set('level',f.level);if(f.result!=='all')qs.set('result',f.result);
  if(f.job!=='all')qs.set('job_id',f.job);if(f.server!=='all')qs.set('worker_id',f.server);
  if(f.period&&f.period!=='all'){const ms={'1h':3600e3,'24h':86400e3,'7d':604800e3}[f.period]||0;if(ms)qs.set('from',new Date(Date.now()-ms).toISOString())}
  apiFetch('/events?'+qs.toString()).then(rows=>{state.ui.evRows=Array.isArray(rows)?rows:[];this.renderEvents()}).catch(()=>{state.ui.evRows=[];this.renderEvents()})},
renderEvents(){const box=$('#ev-list');if(!box)return;const rows=state.ui.evRows;
  const cnt=$('#ev-count');if(cnt)cnt.textContent=rows.length+' записей';
  if(!rows.length){
    if(box._rows){for(const node of box._rows.values())node.remove();box._rows.clear()}
    if(!box.querySelector(':scope > .empty'))box.innerHTML='<div class="empty" style="padding:26px">'+icon('search',24)+'<div>Ничего не найдено</div></div>';
    return;
  }
  const empty=box.querySelector(':scope > .empty');if(empty)empty.remove();
  const map=box._rows||(box._rows=new Map());
  const seen={};
  const items=rows.map(e=>{
    const base=[e.time,e.level,e.component,e.job_id,e.worker_id,e.range_id,e.resource_id,e.operation||e.operation_type,e.result,e.error_code,e.message].join('|');
    seen[base]=(seen[base]||0)+1;
    const key=base+'#'+seen[base];
    const lvl=String(e.level||'Info').toLowerCase();
    const html='<div class="evrow"><time class="mono">'+fmtDate(e.time)+' '+fmtTime(e.time)+'</time><span class="lvl l-'+lvl+'">'+esc(e.level)+'</span>'+
     '<span class="cmp mono">'+esc(e.component||'—')+'</span>'+
     '<span class="meta">'+[e.job_id?'задача '+e.job_id:'',e.worker_id?'агент '+e.worker_id:'',e.range_id?'блок '+e.range_id:'',e.resource_id?'id '+e.resource_id:''].filter(Boolean).map(esc).join(' · ')+'</span>'+
     '<span class="op">'+esc(e.operation||e.operation_type||'')+' <b class="'+(e.result==='success'?'ok':'bad')+'">'+esc(e.result||'')+'</b>'+(e.error_code?' ('+e.error_code+')':'')+'</span>'+
     '<span class="msg">'+esc(eventText(e))+'</span></div>';
    return{key,html};
  });
  const ids=new Set(items.map(x=>x.key));
  for(const [id,node] of map){if(!ids.has(id)){node.remove();map.delete(id)}}
  items.forEach((x,i)=>{
    let node=map.get(x.key);
    if(!node){const tmp=document.createElement('div');tmp.innerHTML=x.html;node=tmp.firstElementChild;map.set(x.key,node)}
    if(box.children[i]!==node)box.insertBefore(node,box.children[i]||null);
  });
},
tick(){this.update()},
mount(){if(state.ui.focusTerm){state.ui.focusTerm=false;const i=$('#term-input');if(i){i.focus();i.scrollIntoView({block:'center',behavior:'smooth'})}}},
destroy(){this.charts.forEach(c=>c.destroy());this.charts=[];Term.closeAll()}};
/* ================= terminal ================= */
const Term={sessions:{},
mount(holder,s){if(!s){holder.innerHTML='<div class="card"><div class="empty">Нет серверов</div></div>';return}
  if(!this.sessions[s.id])this.sessions[s.id]={lines:[],hist:[],hi:0,ws:null,text:'',gen:0};
  const ses=this.sessions[s.id];if(ses.ws){try{ses.ws.close()}catch(e){};ses.ws=null}
  ses.gen=(ses.gen||0)+1;const gen=ses.gen;
  holder.innerHTML='<div class="term"><div class="term-h"><span class="dots"><i style="background:#fb7185"></i><i style="background:#fbbf24"></i><i style="background:#34d399"></i></span>'+icon('term',14)+' ssh '+esc(s.user)+'@'+esc(s.host)+'<span class="live-dot" style="margin-left:auto"></span><button class="ibtn" style="width:26px;height:26px" data-action="term-clear" title="Очистить (Ctrl+L)">'+icon('trash',13)+'</button></div>'+
   '<div class="term-b" id="term-b"></div>'+
   '<div class="term-in"><span class="t-prompt">'+esc(s.user)+'@'+esc(s.label)+'</span><span class="t-dim">:</span><span class="t-path">~</span><span class="t-dim">$&nbsp;</span><input id="term-input" autocomplete="off" spellcheck="false" aria-label="Команда"></div></div>';
  const inp=$('#term-input'),body=$('#term-b');
  // PTY output uses CRLF (and bare CR for in-place redraws). Browsers do not
  // reliably treat a bare CR as a visual line break, so normalise it to LF.
  const nl=txt=>String(txt).replace(/\r\n?/g,'\n');
  body.textContent=nl(ses.text||'');
  const append=txt=>{if(!body||ses.gen!==gen)return;ses.text=nl((ses.text||'')+txt);if(ses.text.length>120000)ses.text=ses.text.slice(-80000);body.textContent=ses.text;body.scrollTop=body.scrollHeight};
  const strip=txt=>nl(String(txt).replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g,'').replace(/\x1b\][^\x07]*\x07/g,''));
  const connect=()=>{if(ses.ws&&ses.ws.readyState<2)return;
    const proto=location.protocol==='https:'?'wss:':'ws:';
    const ws=new WebSocket(proto+'//'+location.host+'/api/ssh/'+s.nid+'?token='+encodeURIComponent(Auth.access));
    ses.ws=ws;ws.binaryType='arraybuffer';
    ws.onopen=()=>append('\r\n[kfarm] SSH '+s.user+'@'+s.host+' — соединение установлено\r\n');
    ws.onmessage=e=>{const raw=typeof e.data==='string'?e.data:new TextDecoder().decode(e.data);append(strip(raw))};
    ws.onclose=()=>append('\r\n[kfarm] соединение закрыто\r\n');
    ws.onerror=()=>append('\r\n[kfarm] ошибка SSH-соединения\r\n')};
  if(!ses.ws||ses.ws.readyState>1)connect();
  inp.addEventListener('keydown',e=>{
    if(e.key==='Enter'){const cmd=inp.value;inp.value='';append(cmd+'\r\n');
      if(ses.ws&&ses.ws.readyState===1)ses.ws.send(cmd+'\n');
      if(cmd.trim()){ses.hist.push(cmd);ses.hi=ses.hist.length}e.preventDefault()}
    else if(e.key==='ArrowUp'){if(ses.hi>0){ses.hi--;inp.value=ses.hist[ses.hi]||''}e.preventDefault()}
    else if(e.key==='ArrowDown'){if(ses.hi<ses.hist.length){ses.hi++;inp.value=ses.hist[ses.hi]||''}e.preventDefault()}
    else if(e.key==='c'&&e.ctrlKey){if(ses.ws&&ses.ws.readyState===1)ses.ws.send('\x03');append('^C\r\n');e.preventDefault()}
    else if(e.key==='l'&&e.ctrlKey){this._clear();e.preventDefault()}});
  this._clear=()=>{ses.lines=[];ses.text='';body.textContent='';inp.focus()};
  setTimeout(()=>inp.focus(),60)},
close(s){const ses=this.sessions[s.id];if(!ses)return;ses.gen=(ses.gen||0)+1;if(ses.ws){try{ses.ws.close()}catch(e){};ses.ws=null}},
closeAll(){Object.keys(this.sessions).forEach(id=>{const ses=this.sessions[id];if(!ses)return;ses.gen=(ses.gen||0)+1;if(ses.ws){try{ses.ws.close()}catch(e){};ses.ws=null}})}
};
/* ================= PAGE: tasks ================= */
Pages.tasks={
render(el){el.innerHTML='<div class="toolbar reveal">'+
  '<div class="chips" id="t-chips">'+[['all','Все'],['running','Выполняются'],['queued','В очереди'],['done','Завершённые'],['stopped','Остановленные']].map(f=>'<button class="chip '+(state.ui.tFilter===f[0]?'on':'')+'" data-action="t-filter" data-id="'+f[0]+'">'+f[1]+'</button>').join('')+'</div>'+
  '<div class="search grow">'+icon('search',15)+'<input data-input="t-q" placeholder="Поиск по задачам…" value="'+esc(state.ui.tQuery)+'"></div>'+
  '<label class="switch"><input type="checkbox" data-change="autoqueue"'+(state.ui.autoQueue?' checked':'')+'><i></i>Автоочередь</label>'+
  '<button class="btn pri" data-action="new-task">'+icon('plus',15)+' Новая задача</button></div>'+
  '<div id="t-bulk"></div><div class="tlist" id="t-list"></div>'+
  '<div class="mut reveal" style="--d:.2s;font-size:12px;margin-top:14px">'+icon('grip',13)+' Задачи в очереди можно перетаскивать — порядок определяет приоритет автозапуска.</div>';
  this._painted=false;this._sig='';this._bulkSig=null;this._rows=new Map();this._dlRows=new Map();this._dlg=null;
  this.update()},
filtered(){let ts=[...state.tasks].sort((a,b)=>{const ra=a.status==='running'?0:a.status==='queued'?1:2;const rb=b.status==='running'?0:b.status==='queued'?1:2;return ra-rb||a.order-b.order});
  if(state.ui.tFilter!=='all')ts=ts.filter(t=>state.ui.tFilter==='stopped'?(t.status==='stopped'||t.status==='failed'||t.status==='paused'):t.status===state.ui.tFilter);
  if(state.ui.tQuery)ts=ts.filter(t=>t.title.toLowerCase().includes(state.ui.tQuery.toLowerCase()));return ts},
update(){if(state.ui.dragging)return;const list=$('#t-list');if(!list)return;const ts=this.filtered();
  const parses=ts.filter(t=>t.type==='parse');
  // Download jobs outlive the videos they were created for: deleting a video
  // leaves a finished/errored job that still points at the old id. Such jobs
  // made the group claim "32 / 47 files" while every existing video was done.
  const downloads=ts.filter(t=>t.type==='download').filter(t=>{
    if(['running','queued','paused','pausing','stopping'].includes(t.status))return true;
    return t.items.some(it=>vid(it.videoId))});
  if(!this._rows)this._rows=new Map();
  if(!this._dlRows)this._dlRows=new Map();
  // Keyed, in-place reconciliation: existing rows, badges and action buttons
  // are never replaced while their task lives. Only fields whose value changed
  // are written to the DOM.
  const parseIds=new Set(parses.map(t=>t.id));
  for(const [id,row] of this._rows){if(!parseIds.has(id)){row.remove();this._rows.delete(id)}}
  const empty=list.querySelector(':scope > .empty');
  if(!parses.length&&!downloads.length){
    if(this._dlg){this._dlg.remove();this._dlg=null}
    for(const row of this._dlRows.values())row.remove();this._dlRows.clear();
    if(!empty)list.innerHTML='<div class="card empty">'+icon('tasks',34)+'<h3>Задач не найдено</h3><p>Создайте задачу парсинга диапазона или скачивания из базы.</p><br><button class="btn pri" data-action="new-task">'+icon('plus',15)+' Новая задача</button></div>';
    list.classList.add('live');this._painted=true;
    this._bulk=null;
  }else{
    if(empty)empty.remove();
    let index=0;
    for(const t of parses){
      let row=this._rows.get(t.id);
      if(!row){const tmp=document.createElement('div');tmp.innerHTML=taskRowHtml(t);row=tmp.firstElementChild;patchTaskRow(row,t);this._rows.set(t.id,row)}
      else patchTaskRow(row,t);
      if(list.children[index]!==row)list.insertBefore(row,list.children[index]||null);
      index++;
    }
    let dlg=this._dlg&&this._dlg.isConnected?this._dlg:null;
    if(!downloads.length){
      if(dlg){dlg.remove();this._dlg=null}
      for(const row of this._dlRows.values())row.remove();this._dlRows.clear();
    }else{
      if(!dlg){const tmp=document.createElement('div');tmp.innerHTML=downloadGroupHtml();dlg=tmp.firstElementChild;this._dlg=dlg;this._dlRows.clear()}
      patchDownloadGroup(dlg,downloads,this._dlRows);
      if(list.children[index]!==dlg)list.insertBefore(dlg,list.children[index]||null);
    }
    list.classList.add('live');this._painted=true;
  }
  const bulk=$('#t-bulk');const n=state.ui.tSel.size;
  if(this._bulkSig!==n||(bulk.childElementCount>0)!==(n>0)){this._bulkSig=n;
    bulk.innerHTML=n?'<div class="bulkbar">'+icon('check',15)+' Выбрано: <b>'+n+'</b><div class="grow"></div><button class="btn sm" data-action="bulk-t-stop">'+icon('stop',13)+' Остановить</button><button class="btn sm danger" data-action="bulk-t-del">'+icon('trash',13)+' Удалить</button><button class="ibtn" data-action="bulk-t-clear">'+icon('x',14)+'</button></div>':''}},
tick(){this.update()},
mount(){const list=$('#t-list');let dragId=null;
  list.addEventListener('dragstart',e=>{const row=e.target.closest('[data-tid]');if(!row||row.getAttribute('draggable')!=='true'){e.preventDefault();return}
    dragId=row.dataset.tid;state.ui.dragging=true;row.classList.add('dragging');e.dataTransfer.effectAllowed='move'});
  list.addEventListener('dragend',()=>{state.ui.dragging=false;$$('.trow').forEach(r=>r.classList.remove('dragging','drop-target'))});
  list.addEventListener('dragover',e=>{const row=e.target.closest('[data-tid]');if(!row||row.dataset.tid===dragId)return;
    const t=task(row.dataset.tid);if(t&&t.status==='queued'){e.preventDefault();$$('.trow').forEach(r=>r.classList.remove('drop-target'));row.classList.add('drop-target')}});
  list.addEventListener('drop',async e=>{const row=e.target.closest('[data-tid]');if(!row||!dragId)return;e.preventDefault();
    const from=task(dragId),to=task(row.dataset.tid);if(from&&to&&to.status==='queued'){const fp=from.order,tp=to.order;
      const a=await setPriority(from,tp),b=await setPriority(to,fp);
      await loadCoreData();softRefresh()}})}
};
/* ================= PAGE: videos ================= */
const V_PER=12;
function videoRowHtml(v){
  return '<tr data-action="v-open" data-id="'+v.id+'" data-vid="'+v.id+'">'+
   '<td><input type="checkbox" data-change="v-check" data-id="'+v.id+'" aria-label="Выбрать"></td>'+
   '<td class="mono" style="color:var(--cyan)" data-f="kid"></td>'+
   '<td style="max-width:340px"><div style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:500" data-f="title"></div></td>'+
   '<td class="mono mut" data-f="duration"></td>'+
   '<td class="mono mut" data-f="published"></td>'+
   '<td><span class="badge" data-f="badge"></span><div class="dl-prog mono" data-f="prog" style="display:none"></div></td>'+
   '<td class="mono mut" data-f="server"></td>'+
   '<td class="mono mut" data-f="size"></td>'+
   '<td><div style="display:flex;gap:5px;justify-content:flex-end" data-f="actions"></div></td></tr>';
}
function patchVideoRow(row,v,sel){
  const q=f=>row.querySelector('[data-f="'+f+'"]');
  if(row.classList.contains('sel')!==sel)row.classList.toggle('sel',sel);
  const cb=row.querySelector('input[type=checkbox]');if(cb&&cb.checked!==sel)cb.checked=sel;
  setText(q('kid'),String(v.kid));
  setText(q('title'),v.title);
  setText(q('duration'),durText(v.duration));
  setText(q('published'),fmtDate(v.publishedAt));
  setBadge(q('badge'),v.status);
  const prog=q('prog');
  if(prog){
    if(v.status==='downloading'){
      setText(prog,(v.dlBytes>0?fmtB(v.dlBytes):'загрузка')+(v.dlSpeed>0?' · '+(v.dlSpeed/1e6).toFixed(1)+' МБ/с':''));
      prog.style.display='';
    }else{
      if(prog.style.display!=='none')prog.style.display='none';
      if(prog.textContent)prog.textContent='';
    }
  }
  const s=srv(v.serverId);const serverEl=q('server');
  if(serverEl){
    const sig=s?s.id+'|'+s.label:'none';
    if(serverEl.dataset.sig!==sig){serverEl.dataset.sig=sig;serverEl.innerHTML=s?srvTag(s):'—'}
  }
  setText(q('size'),v.status==='downloading'&&v.dlBytes>0?'≈'+fmtB(v.dlBytes):sizeText(v.size));
  const act=q('actions');
  if(act){
    const sig=(v.status==='found'||v.status==='error'?'dl':'')+'|'+(v.status==='done'?'play':'');
    if(act.dataset.sig!==sig){
      act.dataset.sig=sig;
      act.innerHTML=(v.status==='found'||v.status==='error'?'<button class="ibtn" data-action="v-download" data-id="'+v.id+'" title="Скачать">'+icon('download',14)+'</button>':'')+
       (v.status==='done'?'<button class="ibtn" data-action="v-play" data-id="'+v.id+'" title="Открыть в галерее">'+icon('play',14)+'</button>':'')+
       '<button class="ibtn danger" data-action="v-del" data-id="'+v.id+'" title="Удалить">'+icon('trash',14)+'</button>';
    }
  }
}
Pages.videos={
render(el){el.innerHTML='<div class="toolbar reveal">'+
  '<div class="search grow">'+icon('search',15)+'<input data-input="v-q" placeholder="Поиск по названию или Kinescope ID…" value="'+esc(state.ui.vQuery)+'"></div>'+
  '<select data-change="v-status" style="width:160px">'+[['all','Все статусы'],['found','Найдено'],['downloading','Качается'],['done','Готово'],['missing','Нет в источнике'],['error','Ошибка']].map(o=>'<option value="'+o[0]+'"'+(state.ui.vStatus===o[0]?' selected':'')+'>'+o[1]+'</option>').join('')+'</select>'+
  '<select data-change="v-server" style="width:150px"><option value="all">Все серверы</option>'+state.servers.map(s=>'<option value="'+s.id+'"'+(state.ui.vServer===s.id?' selected':'')+'>'+s.label+'</option>').join('')+'</select>'+
  '<button class="btn" data-action="view-save">'+icon('save',14)+' Сохранить вид</button></div>'+
  '<div class="chips reveal" style="--d:.06s;margin-bottom:14px" id="views-row"></div>'+
  '<div id="v-bulk"></div>'+
  '<div class="tbl-wrap reveal" style="--d:.1s"><table><thead><tr>'+
   '<th style="width:36px"><input type="checkbox" data-change="v-check-all" id="v-all" aria-label="Выбрать все"></th>'+
   '<th class="sortable" data-action="v-sort" data-key="kid">ID '+this.arrow('kid')+'</th>'+
   '<th class="sortable" data-action="v-sort" data-key="title">Название '+this.arrow('title')+'</th>'+
   '<th class="sortable" data-action="v-sort" data-key="duration">Длительность '+this.arrow('duration')+'</th>'+
   '<th class="sortable" data-action="v-sort" data-key="published">Добавлено '+this.arrow('published')+'</th>'+
   '<th>Статус</th><th>Сервер</th>'+
   '<th class="sortable" data-action="v-sort" data-key="size">Размер '+this.arrow('size')+'</th><th style="width:110px"></th></tr></thead>'+
   '<tbody id="v-tbody"></tbody></table></div><div class="pager" id="v-pager"></div>';
  this.update()},
arrow(k){const map={kid:'kid',title:'title',duration:'duration',published:'published',size:'size'};
  const cur=state.ui.vSort;const key=Object.keys(map).find(x=>cur.startsWith(x));
  return key===k?(cur.endsWith('_asc')?'↑':'↓'):''},
filtered(){let vs=[...state.videos];const u=state.ui;
  if(u.vStatus!=='all')vs=vs.filter(v=>v.status===u.vStatus);
  if(u.vServer!=='all')vs=vs.filter(v=>v.serverId===u.vServer);
  if(u.vQuery){const q=u.vQuery.toLowerCase();vs=vs.filter(v=>v.title.toLowerCase().includes(q)||String(v.kid).includes(q))}
  const [k,dir]=u.vSort.split('_');const mul=dir==='asc'?1:-1;
  vs.sort((a,b)=>{const av=k==='published'?a.publishedAt:k==='title'?a.title.toLowerCase():a[k];const bv=k==='published'?b.publishedAt:k==='title'?b.title.toLowerCase():b[k];return av<bv?-mul:av>bv?mul:0});
  return vs},
update(){const tb=$('#v-tbody');if(!tb)return;const vs=this.filtered();const u=state.ui;
  const pages=Math.max(1,Math.ceil(vs.length/V_PER));u.vPage=clamp(u.vPage,1,pages);
  const slice=vs.slice((u.vPage-1)*V_PER,u.vPage*V_PER);
  const rows=tb._rows||(tb._rows=new Map());
  const ids=new Set(slice.map(v=>v.id));
  for(const [id,row] of rows){if(!ids.has(id)){row.remove();rows.delete(id)}}
  if(!slice.length){
    for(const row of rows.values())row.remove();rows.clear();
    if(!tb.querySelector(':scope > tr.keyed-empty'))tb.innerHTML='<tr class="keyed-empty"><td colspan="9"><div class="empty">'+icon('db',30)+'<h3>Ничего не найдено</h3><p>Измените фильтры или запустите парсинг диапазона.</p></div></td></tr>';
  }else{
    const empty=tb.querySelector(':scope > tr.keyed-empty');if(empty)empty.remove();
    slice.forEach((v,i)=>{
      let row=rows.get(v.id);
      if(!row){const tmp=document.createElement('tbody');tmp.innerHTML=videoRowHtml(v);row=tmp.firstElementChild;rows.set(v.id,row)}
      patchVideoRow(row,v,u.vSel.has(v.id));
      if(tb.children[i]!==row)tb.insertBefore(row,tb.children[i]||null);
    });
  }
  const all=$('#v-all');if(all){const ids=slice.map(v=>v.id);const n=ids.filter(id=>u.vSel.has(id)).length;all.checked=n>0&&n===ids.length;all.indeterminate=n>0&&n<ids.length}
  setHTML($('#v-pager'),'<span>'+fmtN(vs.length)+' записей · стр. '+u.vPage+'/'+pages+'</span><button class="ibtn" data-action="v-prev"'+(u.vPage<=1?' disabled':'')+'>'+icon('chevL',15)+'</button><button class="ibtn" data-action="v-next"'+(u.vPage>=pages?' disabled':'')+'>'+icon('chevR',15)+'</button>');
  const n=u.vSel.size;setHTML($('#v-bulk'),n?'<div class="bulkbar">'+icon('check',15)+' Выбрано: <b>'+n+'</b><div class="grow"></div><button class="btn sm pri" data-action="bulk-v-download">'+icon('download',13)+' Скачать выбранные</button><button class="btn sm danger" data-action="bulk-v-del">'+icon('trash',13)+' Удалить</button><button class="ibtn" data-action="bulk-v-clear">'+icon('x',14)+'</button></div>':'');
  setHTML($('#views-row'),'<span class="dim mono" style="font-size:10.5px;align-self:center">'+icon('filter',12)+' ВИДЫ:</span>'+
   state.views.map(v=>'<span class="chip" data-action="view-apply" data-id="'+v.id+'">'+esc(v.name)+'<button class="x" data-action="view-del" data-id="'+v.id+'" title="Удалить вид">×</button></span>').join('')+
   (state.views.length?'':'<span class="dim" style="font-size:12px">сохранённых видов пока нет</span>'));
},
};
/* ================= PAGE: gallery ================= */
function galleryThumb(v){
  return posterImg(v)+(v.duration>0?'<span class="dur">'+fmtDur(v.duration)+'</span>':'')+'<span class="playov"><span>'+icon('play',20)+'</span></span>';
}
function galleryCardHtml(v,i){
  return '<div class="card gcard reveal" style="--d:'+Math.min(i*.03,.4)+'s" data-action="g-open" data-id="'+v.id+'">'+
   '<div class="thumb" data-f="thumb">'+galleryThumb(v)+'</div>'+
   '<div class="inf"><b data-f="title"></b><div class="m"><span style="color:var(--cyan)" data-f="kid"></span><span data-f="server"></span><span style="margin-left:auto" data-f="size"></span></div></div></div>';
}
function patchGalleryCard(card,v){
  const q=f=>card.querySelector('[data-f="'+f+'"]');
  setText(q('title'),v.title);
  setText(q('kid'),String(v.kid));
  setText(q('size'),sizeText(v.size));
  const s=srv(v.serverId);const serverEl=q('server');
  if(serverEl){
    const sig=s?s.id+'|'+s.label:'none';
    if(serverEl.dataset.sig!==sig){serverEl.dataset.sig=sig;serverEl.innerHTML=s?srvTag(s):'—'}
  }
  const thumb=q('thumb');
  if(thumb){
    const sig=(v.thumb||'')+'|'+(v.duration||0);
    if(thumb.dataset.sig!==sig){thumb.dataset.sig=sig;thumb.innerHTML=galleryThumb(v)}
  }
}
Pages.gallery={
render(el){el.innerHTML='<div class="toolbar reveal"><div class="grow mut" style="font-size:13px" id="g-count"></div>'+
  '<div class="search" style="width:260px">'+icon('search',15)+'<input data-input="g-q" placeholder="Поиск в галерее…" value="'+esc(state.ui.gQuery)+'"></div>'+
  '<select data-change="g-sort" style="width:190px"><option value="new"'+(state.ui.gSort==='new'?' selected':'')+'>Сначала новые</option><option value="old"'+(state.ui.gSort==='old'?' selected':'')+'>Сначала старые</option><option value="long"'+(state.ui.gSort==='long'?' selected':'')+'>По длительности ↓</option><option value="size"'+(state.ui.gSort==='size'?' selected':'')+'>По размеру ↓</option></select></div>'+
  '<div class="g-grid" id="g-grid"></div>';this.update()},
list(){let vs=state.videos.filter(v=>v.status==='done');
  if(state.ui.gQuery){const q=state.ui.gQuery.toLowerCase();vs=vs.filter(v=>v.title.toLowerCase().includes(q)||String(v.kid).includes(q))}
  const s=state.ui.gSort;vs.sort((a,b)=>s==='old'?(a.finishedAt||0)-(b.finishedAt||0):s==='long'?(b.duration||0)-(a.duration||0):s==='size'?b.size-a.size:(b.finishedAt||0)-(a.finishedAt||0));return vs},
update(){const vs=this.list();const grid=$('#g-grid');if(!grid)return;
  setHTML($('#g-count'),icon('film',15)+' <b style="color:var(--ink)">'+vs.length+'</b> видео · файлы хранятся на серверах-агентах, стриминг через nginx (Range)');
  const rows=grid._rows||(grid._rows=new Map());
  const ids=new Set(vs.map(v=>v.id));
  for(const [id,node] of rows){if(!ids.has(id)){node.remove();rows.delete(id)}}
  if(!vs.length){
    for(const node of rows.values())node.remove();rows.clear();
    const html='<div class="card empty keyed-empty" style="grid-column:1/-1">'+icon('film',36)+'<h3>Галерея пуста</h3><p>'+(state.videos.length?'Видео найдены, но ещё не скачаны. Прогресс — на странице задач.':'Скачайте видео из базы — они появятся здесь автоматически.')+'</p><br>'+
     (state.videos.length?'<button class="btn pri" data-action="g-go-db">'+icon('db',15)+' Открыть базу видео</button>':'<button class="btn pri" data-action="new-task">'+icon('plus',15)+' Создать задачу парсинга</button>')+'</div>';
    if(grid._emptySig!==html){grid._emptySig=html;grid.innerHTML=html}
  }else{
    grid._emptySig='';
    const empty=grid.querySelector(':scope > .keyed-empty');if(empty)empty.remove();
    vs.forEach((v,i)=>{
      let node=rows.get(v.id);
      if(!node){const tmp=document.createElement('div');tmp.innerHTML=galleryCardHtml(v,i);node=tmp.firstElementChild;rows.set(v.id,node)}
      patchGalleryCard(node,v);
      if(grid.children[i]!==node)grid.insertBefore(node,grid.children[i]||null);
    });
  }
  if(grid._rows)grid._rows=rows;
}
};
/* ================= drawer ================= */
let drawerState=null,drawerSig='';
function openDrawer(kind,id){drawerState={kind,id};drawerSig='';
  $('#drawer-root').innerHTML='<div class="scrim" data-action="drawer-close"></div><aside class="drawer" role="dialog"><div class="drawer-h" id="dw-h"></div><div class="drawer-b" id="dw-b"></div><div class="drawer-f" id="dw-f"></div></aside>';
  requestAnimationFrame(()=>$('.drawer').classList.add('in'));drawerTick()}
function closeDrawer(){drawerState=null;drawerSig='';$('#drawer-root').innerHTML=''}
function drawerTick(){if(!drawerState)return;const{kind,id}=drawerState;const h=$('#dw-h'),b=$('#dw-b'),f=$('#dw-f');if(!h)return;
  let sig='';
  if(kind==='server'){const s=srv(id);if(!s){closeDrawer();return}sig=['s',s.status,s.label,s.diskUsed,s.lastHeartbeat,s.version,serverAlerts(s).join(','),Math.round(last(s.m.cpu)),Math.round(last(s.m.mem)),state.videos.filter(v=>v.serverId===s.id&&v.status==='done').length].join(':')}
  else if(kind==='task'){const t=task(id);if(!t){closeDrawer();return}sig=['t',t.status,t.scanned,t.found,t.speed,t.done,(t.alerts||[]).join(','),(t.log||[]).join('|'),(t.items||[]).map(i=>i.status+i.bytes).join('|')].join(':')}
  else if(kind==='video'){const v=vid(id);if(!v){closeDrawer();return}sig=['v',v.status,v.size,v.serverId,v.path,v.title].join(':')}
  if(sig&&sig===drawerSig)return;drawerSig=sig;
  if(kind==='server'){const s=srv(id);
    h.innerHTML=badge(s.status)+'<h3>'+esc(s.label)+'</h3><button class="ibtn" data-action="drawer-close">'+icon('x',16)+'</button>';
    b.innerHTML='<div class="mono dim" style="font-size:12px">'+esc(s.user)+'@'+esc(s.host)+':'+s.port+' · '+s.region+'</div>'+
     (serverAlerts(s).length?'<div class="srv-alert" style="margin-top:12px">'+icon('alert',13)+' '+serverAlerts(s).map(esc).join(' · ')+'</div>':'')+
     '<div class="sec-t">Нагрузка</div>'+loadRows(s)+
     '<dl class="kv"><dt>Потоки</dt><dd>'+s.cpu+'</dd>'+
     '<dt>Мин. свободно</dt><dd>'+s.minFree+' ГБ</dd>'+
     '<dt>Агент</dt><dd class="mono">kfarm-agent '+esc(s.version)+' · python3 stdlib</dd>'+
     '<dt>Heartbeat</dt><dd class="mono">'+fmtTime(s.lastHeartbeat)+'</dd>'+
     '<dt>Видео на диске</dt><dd>'+state.videos.filter(v=>v.serverId===s.id&&v.status==='done').length+' файлов · '+fmtB(s.diskUsed)+'</dd></dl>';
    f.innerHTML='<button class="btn pri" data-action="srv-term" data-id="'+s.id+'">'+icon('term',15)+' SSH-терминал</button><button class="btn" data-action="srv-restart" data-id="'+s.id+'">'+icon('refresh',14)+' Рестарт агента</button><button class="btn danger" data-action="srv-del" data-id="'+s.id+'">'+icon('trash',14)+'</button>';
  }else if(kind==='task'){const t=task(id);if(!t){closeDrawer();return}
    h.innerHTML='<span class="badge b-'+t.type+'"><i></i>'+t.type+'</span><h3>'+esc(t.title)+'</h3><button class="ibtn" data-action="drawer-close">'+icon('x',16)+'</button>';
    const pct=taskProgress(t);
    b.innerHTML=badge(t.status)+(t.alerts&&t.alerts.length?'<div class="srv-alert" style="margin-top:12px">'+icon('alert',13)+' '+t.alerts.map(esc).join(' · ')+'</div>':'')+'<div style="margin:14px 0 6px" class="bar '+(t.status==='running'?'run':'')+'"><i style="width:'+pct+'%"></i></div>'+
     '<div class="mono mut" style="display:flex;justify-content:space-between;font-size:11.5px"><span>'+taskSub(t)+'</span><span>'+Math.round(pct)+'% · '+taskSpeed(t)+' · ETA '+fmtEta(t.eta)+'</span></div>'+
     '<dl class="kv"><dt>Параметры</dt><dd class="mono">'+(t.type==='parse'?fmtN(t.params.from)+' → '+fmtN(t.params.to):t.total+' файлов')+'</dd>'+
     '<dt>Стратегия</dt><dd>'+t.params.strategy+'</dd><dt>Создана</dt><dd>'+fmtDate(t.createdAt)+' '+fmtTime(t.createdAt)+'</dd>'+
     (t.finishedAt?'<dt>Завершена</dt><dd>'+fmtTime(t.finishedAt)+'</dd>':'')+'</dl>'+
     (t.items&&t.items.length?'<div class="sec-t">Файлы ('+t.done+' / '+t.total+')</div><div class="tlog">'+t.items.map(it=>{const v=vid(it.videoId);if(!v)return'';
       const p=it.status==='done'||it.status==='missing'?100:(v.size?it.bytes/v.size*100:0);
       const mark=it.status==='done'?'<span class="ok">✓</span>':it.status==='missing'?'<span class="t-dim">—</span>':it.status==='downloading'?'<span class="t-cy">↓</span>':'·';
       return'<div>'+mark+' '+v.kid+' '+esc(v.title.slice(0,34))+' <span class="t-dim">'+(it.status==='downloading'?'качается':Math.round(p)+'%')+' '+(srv(it.serverId)?srv(it.serverId).label:'')+'</span></div>'}).join('')+'</div>':'')+
     '<div class="sec-t">Журнал</div><div class="tlog" id="dw-log">'+t.log.map(l=>'<div class="'+(l.startsWith('✓')||l.startsWith('[ok]')?'ok':'')+'">'+esc(l)+'</div>').join('')+'</div>';
    const lg=$('#dw-log');if(lg)lg.scrollTop=lg.scrollHeight;
    f.innerHTML=((t.status==='paused'||(t.status==='queued'&&t.rawStatus==='created'))?'<button class="btn pri" data-action="task-start" data-id="'+t.id+'">'+icon('play',14)+' Запустить</button>':'')+
     (t.status==='running'?'<button class="btn" data-action="task-pause" data-id="'+t.id+'">'+icon('pause',14)+' Пауза</button><button class="btn danger" data-action="task-stop" data-id="'+t.id+'">'+icon('stop',13)+' Стоп</button>':'')+
     (['done','stopped','failed'].includes(t.status)?'<button class="btn" data-action="task-repeat" data-id="'+t.id+'">'+icon('refresh',14)+' Повторить</button>':'')+
     '<button class="btn danger" data-action="task-del" data-id="'+t.id+'">'+icon('trash',14)+' Удалить</button>';
  }else if(kind==='video'){const v=vid(id);if(!v){closeDrawer();return}const s=srv(v.serverId);
    h.innerHTML=badge(v.status)+'<h3 class="mono" style="font-size:14px">Kinescope · '+v.kid+'</h3><button class="ibtn" data-action="drawer-close">'+icon('x',16)+'</button>';
    b.innerHTML='<div style="border-radius:12px;overflow:hidden;border:1px solid var(--line2);position:relative">'+posterImg(v,'width:100%;display:block;'+(v.status!=='done'?'filter:saturate(.4) brightness(.6)':''))+
     (v.status!=='done'?'<div style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center">'+badge(v.status)+'</div>':'')+'</div>'+
     '<h3 style="margin:14px 0 4px;font-size:15px;line-height:1.4">'+esc(v.title)+'</h3>'+
     '<dl class="kv"><dt>Kinescope ID</dt><dd class="mono" style="color:var(--cyan)">'+v.kid+'</dd>'+
     '<dt>Длительность</dt><dd class="mono">'+durText(v.duration)+'</dd><dt>Добавлено</dt><dd>'+fmtDate(v.publishedAt)+'</dd>'+
     '<dt>Размер</dt><dd>'+sizeText(v.size)+'</dd><dt>Сервер</dt><dd>'+(s?srvTag(s)+' ('+esc(s.host)+')':'— не скачано')+'</dd>'+
     (v.path?'<dt>Путь</dt><dd class="mono" style="font-size:11.5px">'+esc(v.path)+'</dd>':'')+
     '<dt>В базе с</dt><dd>'+fmtDate(v.addedAt)+'</dd></dl>';
    f.innerHTML=(v.status==='found'||v.status==='error'?'<button class="btn pri" data-action="v-download" data-id="'+v.id+'">'+icon('download',14)+' Скачать</button>':'')+
     (v.status==='done'?'<button class="btn pri" data-action="v-play" data-id="'+v.id+'">'+icon('play',14)+' Открыть в галерее</button>':'')+
     '<button class="btn" data-action="v-copy" data-id="'+v.id+'">'+icon('copy',14)+' Метаданные</button>'+
     '<button class="btn danger" data-action="v-del" data-id="'+v.id+'">'+icon('trash',14)+'</button>'}}
/* ================= modals ================= */
function openModal(html,onMount,wide){$('#modal-root').innerHTML='<div class="modal-wrap"><div class="scrim" data-action="modal-close" style="z-index:70"></div><div class="modal'+(wide?' wide':'')+'" role="dialog">'+html+'</div></div>';
  requestAnimationFrame(()=>{const m=$('.modal');if(m)m.classList.add('in')});if(onMount)onMount()}
function closeModal(){$('#modal-root').innerHTML=''}
function openServerModal(){let auth='pass';
  openModal('<h3>Регистрация сервера</h3><p class="msub">Бэкенд подключится по SSH и установит Python-агент через Ansible. Агент подпишет запросы к координатору.</p>'+
  '<form id="srv-form"><div class="frow3"><div class="field" id="f-host"><label>Хост / IP *</label><input name="host" placeholder="185.22.91.14" required><div class="err">Введите корректный IP или хостнейм</div></div>'+
  '<div class="field"><label>Порт</label><input name="port" value="22"></div><div class="field"><label>Пользователь</label><input name="user" value="root"></div></div>'+
  '<div class="field"><label>Метка</label><input name="label" placeholder="fra-03"></div>'+
  '<div class="frow3"><div class="field"><label>Потоков проверки</label><input name="threads" type="number" value="4" min="1" max="256"></div>'+
  '<div class="field"><label>Каталог хранения</label><input name="storage_path" value="/data/videos"></div>'+
  '<div class="field"><label>Мин. свободно, ГБ</label><input name="min_free_space_gb" type="number" value="10" min="0"></div></div>'+
  '<div class="field"><label>Аутентификация</label><div class="seg" id="auth-seg"><button type="button" class="on" data-auth="pass">'+icon('key',13)+' Пароль</button><button type="button" data-auth="key">'+icon('key',13)+' SSH-ключ</button></div></div>'+
  '<div class="field" id="f-pass"><label>Пароль</label><input type="password" name="secret" placeholder="••••••••"></div>'+
  '<div class="field" id="f-key" style="display:none"><label>Приватный ключ</label><textarea name="key" rows="3" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"></textarea></div>'+
  '<div class="modal-f"><button type="button" class="btn" data-action="modal-close">Отмена</button><button type="submit" class="btn pri">'+icon('plus',15)+' Добавить сервер</button></div></form>',
  ()=>{const seg=$('#auth-seg');seg.addEventListener('click',e=>{const b=e.target.closest('[data-auth]');if(!b)return;
      auth=b.dataset.auth;seg.querySelectorAll('button').forEach(x=>x.classList.toggle('on',x===b));
      $('#f-pass').style.display=auth==='pass'?'':'none';$('#f-key').style.display=auth==='key'?'':'none'});
    $('#srv-form').onsubmit=async e=>{e.preventDefault();const fd=new FormData(e.target);const host=String(fd.get('host')).trim();
      if(!/^(?=.{1,253}$)[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$/i.test(host)){$('#f-host').classList.add('bad');return}
      const payload={name:String(fd.get('label')).trim()||host.split('.')[0],host,ssh_port:+fd.get('port')||22,
        ssh_user:String(fd.get('user'))||'root',ssh_password:auth==='pass'?String(fd.get('secret')):'',
        ssh_key:auth==='key'?String(fd.get('key')).trim():'',
        threads:clamp(+fd.get('threads')||4,1,256),storage_path:String(fd.get('storage_path')).trim()||'/data/videos',
        min_free_space_gb:Math.max(0,+fd.get('min_free_space_gb')||0)};
      closeModal();toast('Подключение к '+host+'…',{type:'info'});
      const r=await request('/workers/register',{method:'POST',body:JSON.stringify(payload)});
      if(r===null)return;
      await reload();toast('Сервер '+payload.name+' добавлен в пул',{type:'success'});Sound.online()}})}

let taskModalType=null;
function openTaskModal(type,videoIds){taskModalType=type||null;const found=state.videos.filter(v=>v.status==='found');
  const body=()=>{ if(!taskModalType)return'<h3>Новая задача</h3><p class="msub">Выберите тип задачи для фермы агентов.</p><div class="typecards">'+
    '<button class="typecard" data-ttype="parse"><span class="ti" style="background:rgba(167,139,250,.15);color:var(--violet)">'+icon('search',19)+'</span><b>Парсинг диапазона</b><p>Обход ID Kinescope, сохранение названий, длительности и времени публикации в БД.</p></button>'+
    '<button class="typecard" data-ttype="download"><span class="ti" style="background:rgba(34,211,238,.13);color:var(--cyan)">'+icon('download',19)+'</span><b>Скачивание видео</b><p>Загрузка mp4 из предварительно спарсенного списка на диски агентов.</p></button></div>'+
    '<div class="modal-f"><button class="btn" data-action="modal-close">Отмена</button></div>';
   if(taskModalType==='parse')return'<h3>Парсинг диапазона ID</h3><p class="msub">Агенты обойдут диапазон Kinescope ID и сохранят метаданные найденных видео.</p><form id="task-form">'+
    '<div class="frow"><div class="field" id="f-from"><label>От ID</label><input name="from" type="number" value="320000" min="1"><div class="err">Некорректное значение</div></div>'+
    '<div class="field" id="f-to"><label>До ID (0 — без ограничения)</label><input name="to" type="number" value="332000" min="0"><div class="err">«До» должно быть больше «От» или равно 0</div></div></div>'+
    '<div class="frow"><div class="field"><label>Исполнители</label><select name="strategy"><option value="all">Все онлайн-агенты ('+onlineSrvs().length+')</option>'+state.servers.filter(s=>isServerOnline(s)).map(s=>'<option value="'+s.nid+'">Только '+s.label+'</option>').join('')+'</select></div>'+
    '<div class="field"><label>Размер блока ID</label><input name="block_size" type="number" value="1000" min="1" max="100000"></div></div>'+
    '<div class="frow3"><div class="field"><label>Тайм-аут HTTP, с</label><input name="timeout" type="number" value="20" min="1" max="600"></div>'+
    '<div class="field"><label>Повторных попыток</label><input name="retries" type="number" value="4" min="0" max="20"></div>'+
    '<div class="field"><label>Лимит запросов, rps</label><input name="rate" type="number" value="0" min="0"></div></div>'+
    '<div class="frow3"><div class="field"><label>Лимит времени, с (0 — нет)</label><input name="time_limit" type="number" value="0" min="0"></div>'+
    '<div class="field"><label>Лимит ID (0 — нет)</label><input name="max_ids" type="number" value="0" min="0"></div></div>'+
    '<div class="mono mut" style="font-size:12px" id="parse-preview"></div>'+
    '<div class="modal-f"><button type="button" class="btn" data-action="task-back">Назад</button><button type="submit" class="btn pri">'+icon('plus',15)+' Создать задачу</button></div></form>';
   const n=videoIds?videoIds.length:found.length;
   return'<h3>Скачивание видео</h3><p class="msub">Файлы сохраняются на серверах-агентах, метаданные — в PostgreSQL.</p><form id="task-form">'+
    (videoIds?'<div class="bulkbar" style="margin-bottom:14px">'+icon('check',15)+' Выбрано в таблице: <b>'+videoIds.length+'</b> видео</div>':
    '<div class="frow"><div class="field"><label>Источник</label><select name="src"><option value="all">Все найденные ('+found.length+')</option><option value="limit">Ограничить количество</option></select></div>'+
    '<div class="field"><label>Лимит файлов</label><input name="limit" type="number" value="10" min="1" max="500"></div></div>')+
    '<div class="field"><label>Распределение</label><select name="strategy"><option value="auto">Авто · round-robin по пулу</option>'+state.servers.filter(s=>isServerOnline(s)).map(s=>'<option value="'+s.nid+'">Только '+s.label+'</option>').join('')+'</select></div>'+
    '<div class="mono mut" style="font-size:12px">Доступно для скачивания: '+n+' видео · ~'+fmtB((videoIds?videoIds.map(vid).filter(Boolean):found).reduce((a,v)=>a+v.size,0))+'</div>'+
    '<div class="modal-f"><button type="button" class="btn" data-action="task-back">Назад</button><button type="submit" class="btn pri">'+icon('download',15)+' Создать задачу</button></div></form>'};
  const mount=()=>{const cards=$$('.typecard');cards.forEach(c=>c.onclick=()=>{taskModalType=c.dataset.ttype;openModal(body(),mount,true)});
    const form=$('#task-form');if(!form)return;
    const prev=()=>{const p=$('#parse-preview');if(!p)return;const f=+form.from.value,t=+form.to.value;
      if(!(f>0)){p.innerHTML='<span style="color:var(--red)">Укажите начальный ID</span>';return}
      const count=t>0?t-f+1:0;
      p.innerHTML=t===0?'Открытый диапазон от <b style="color:var(--cyan)">'+fmtN(f)+'</b> · верхняя граница не ограничена':(t>f?'Будет просканировано <b style="color:var(--cyan)">'+fmtN(count)+'</b> ID · ~'+fmtEta(count/(240*Math.max(1,onlineSrvs().length)))+(count>1e6?' · <span style="color:var(--amber)">крупный диапазон</span>':''):'<span style="color:var(--red)">Проверьте диапазон</span>')};
    form.addEventListener('input',prev);prev();
    form.onsubmit=async e=>{e.preventDefault();const fd=new FormData(form);
      const priority=Math.max(0,...state.tasks.map(x=>x.order))+1;
      if(taskModalType==='parse'){const f=+fd.get('from'),t=+fd.get('to');
        if(!(f>0)){$('#f-from').classList.add('bad');return}if(t!==0&&!(t>f)){$('#f-to').classList.add('bad');return}
        const strategyRaw=String(fd.get('strategy'));
        const targetSrv=strategyRaw!=='all'?srv('srv-'+strategyRaw):null;
        const strategy=targetSrv?String(targetSrv.nid):strategyRaw;
        const blockSize=clamp(+fd.get('block_size')||1000,1,100000);
        const cfg={name:'parse-'+f+'-'+(t||'open'),range:{from:f,to:t||0},type:'parse',strategy,workers:targetSrv?[targetSrv.nid]:[],block_size:blockSize,priority,
          request_timeout_seconds:clamp(+fd.get('timeout')||20,1,600),max_tries:clamp(+fd.get('retries')||4,0,20),
          global_rate_limit_rps:Math.max(0,+fd.get('rate')||0),time_limit_seconds:Math.max(0,+fd.get('time_limit')||0),
          max_identifiers:Math.max(0,+fd.get('max_ids')||0)};
        const r=await request('/jobs',{method:'POST',body:JSON.stringify(cfg)});
if(r===null)return;closeModal();await loadCoreData();Pages.tasks._sig='';softRefresh();
        toast('Задача создана и запущена',{type:'success'});Sound.tick()}
      else{let ids=videoIds||found.map(v=>v.id);if(!videoIds&&fd.get('src')==='limit')ids=ids.slice(0,clamp(+fd.get('limit')||10,1,500));
        ids=ids.filter(id=>{const v=vid(id);return v&&(v.status==='found'||v.status==='error')});
        if(!ids.length){toast('Нет видео со статусом «найдено» для скачивания',{type:'error'});Sound.error();return}
        const onl=onlineSrvs();const strategyRaw=String(fd.get('strategy'));const target=strategyRaw!=='auto'&&strategyRaw!=='all'?srv('srv-'+strategyRaw):null;const strategy=target?String(target.nid):strategyRaw;
        const items=ids.map((id,i)=>{const v=vid(id);const srvID=target?target.nid:(onl.length?onl[i%onl.length].nid:0);
          return{video_id:v.nid,status:'pending',bytes:0,speed:0,server_id:srvID||0}});
        const cfg={name:'download-'+ids.length+'-'+Date.now(),range:{from:0,to:0},type:'download',strategy,workers:target?[target.nid]:[],priority,items};
        const r=await request('/jobs',{method:'POST',body:JSON.stringify(cfg)});
        if(r===null)return;state.ui.vSel.clear();closeModal();if(r&&r.id){mergeJob(r);rebuildCore()}await loadCoreData();Pages.tasks._sig='';softRefresh();
        toast('Задача скачивания создана: '+ids.length+' файлов',{type:'success'});Sound.tick()}}};
  openModal(body(),mount,true)}
function openViewModal(){openModal('<h3>Сохранить вид</h3><p class="msub">Текущие фильтры и сортировка таблицы видео.</p>'+
  '<form id="view-form"><div class="field"><label>Название вида</label><input name="name" placeholder="Например: Готовые · FRA" required></div>'+
  '<div class="mono mut" style="font-size:11.5px">статус: '+state.ui.vStatus+' · сервер: '+state.ui.vServer+' · сортировка: '+state.ui.vSort+(state.ui.vQuery?' · поиск: «'+esc(state.ui.vQuery)+'»':'')+'</div>'+
  '<div class="modal-f"><button type="button" class="btn" data-action="modal-close">Отмена</button><button type="submit" class="btn pri">'+icon('save',14)+' Сохранить</button></div></form>',
  ()=>{$('#view-form').onsubmit=async e=>{e.preventDefault();const name=new FormData(e.target).get('name').trim();if(!name)return;
    const filters={q:state.ui.vQuery,status:state.ui.vStatus,server:state.ui.vServer,sort:state.ui.vSort};
    const r=await request('/views',{method:'POST',body:JSON.stringify({name,filters})});
    if(r===null)return;closeModal();await loadViews();refresh();toast('Вид «'+name+'» сохранён',{type:'success'})}})}
/* ================= lightbox ================= */
const LB={open:false,list:[],idx:0,t:0,url:'',req:0,scrubbing:false};
function openLightbox(videoId,list){LB.list=list&&list.length?list:Pages.gallery.list().map(v=>v.id);
  LB.idx=Math.max(0,LB.list.indexOf(videoId));LB.t=0;LB.url='';LB.open=true;
  $('#lb-root').innerHTML='<div class="lb"><button class="lb-close" data-action="lb-close" aria-label="Закрыть">'+icon('x',18)+'</button><div class="lb-main"><div class="lb-stage">'+
   '<div class="lb-screen"><button class="lb-nav prev" data-action="lb-prev" aria-label="Предыдущее">'+icon('chevL',22)+'</button><div class="lb-player"><video id="lb-video" playsinline preload="metadata"></video><div class="lb-msg" id="lb-msg">Загрузка видео…</div></div><button class="lb-nav next" data-action="lb-next" aria-label="Следующее">'+icon('chevR',22)+'</button></div>'+
   '<div class="lb-controls"><button class="ibtn" data-action="lb-play" id="lb-play" style="border-color:var(--cyan);color:var(--cyan)">'+icon('pause',16)+'</button>'+
   '<span class="lb-time" id="lb-cur">0:00</span><input type="range" id="lb-seek" data-input="seek" min="0" max="100" step="0.1" value="0" aria-label="Перемотка"><span class="lb-time" id="lb-dur"></span>'+
   '<button class="ibtn" data-action="lb-mute" id="lb-mute" title="Выключить звук">'+icon('sound',15)+'</button>'+
   '<input type="range" id="lb-vol" data-input="volume" class="lb-vol" min="0" max="1" step="0.01" value="1" aria-label="Громкость">'+
   '<span class="lb-time dim" id="lb-pos"></span></div></div>'+
   '<div class="lb-info" id="lb-info"></div></div><div class="lb-film" id="lb-film"></div></div>';
  lbInfo();lbFilm();lbLoad()}
function lbVideo(){return vid(LB.list[LB.idx])}
function syncLbMute(){const el=$('#lb-video'),b=$('#lb-mute');if(!el||!b)return;
  const off=el.muted||el.volume===0;b.innerHTML=icon(off?'mute':'sound',15);b.title=off?'Включить звук':'Выключить звук'}
function lbTogglePlay(){
  const el=$('#lb-video');if(!el)return;
  if(el.paused){const play=el.play();if(play&&play.catch)play.catch(()=>{})}else el.pause();
}
function lbLoad(){
  const v=lbVideo();const el=$('#lb-video');const msg=$('#lb-msg');
  if(!v||!el)return;
  const ticket=++LB.req;LB.url='';el.pause();el.removeAttribute('src');el.load();
  el.onclick=lbTogglePlay;
  const rawVol=localStorage.getItem('kfarm.volume');
  const stored=rawVol===null?1:Number(rawVol);
  el.volume=stored>=0&&stored<=1?stored:1;el.muted=localStorage.getItem('kfarm.muted')==='1';
  const vol=$('#lb-vol');if(vol)vol.value=el.volume;syncLbMute();
  if(msg)msg.textContent='Загрузка видео…';
  if(v.status!=='done'){if(msg)msg.textContent=v.status==='downloading'?'Видео ещё скачивается':'Видео не загружено на сервер';return}
  el.onloadedmetadata=()=>{if(msg)msg.textContent='';const seek=$('#lb-seek');if(seek&&isFinite(el.duration))seek.max=el.duration;
    const dur=$('#lb-dur');if(dur&&isFinite(el.duration))dur.textContent=fmtDur(el.duration)};
  el.ontimeupdate=()=>{LB.t=el.currentTime;const cur=$('#lb-cur');if(cur)cur.textContent=fmtDur(LB.t);
    const seek=$('#lb-seek');if(seek&&!LB.scrubbing)seek.value=LB.t};
  el.onplay=()=>{const b=$('#lb-play');if(b)b.innerHTML=icon('pause',16)};
  el.onpause=()=>{const b=$('#lb-play');if(b)b.innerHTML=icon('play',16)};
  el.onvolumechange=syncLbMute;
  el.onended=()=>lbGo(1);
  el.onerror=()=>{if(msg&&LB.url)msg.textContent='Не удалось загрузить видеопоток'};
  request('/service/video/'+v.nid).then(r=>{
    if(ticket!==LB.req||!LB.open||!r)return;
    LB.url=r.url||'';
    if(!LB.url){if(msg)msg.textContent='Ссылка на видео недоступна';return}
    if(msg)msg.textContent='';el.src=LB.url;const play=el.play();if(play&&play.catch)play.catch(()=>{})})}
function lbInfo(){const v=lbVideo();if(!v)return;const s=srv(v.serverId);
  $('#lb-info').innerHTML='<div class="mono" style="color:var(--cyan);font-size:12px;margin-bottom:6px">KINESCOPE · '+v.kid+'</div><h2>'+esc(v.title)+'</h2>'+badge(v.status)+
   '<dl class="kv"><dt>Длительность</dt><dd class="mono">'+durText(v.duration)+'</dd><dt>Добавлено</dt><dd>'+fmtDate(v.publishedAt)+'</dd>'+
   '<dt>Размер</dt><dd>'+sizeText(v.size)+'</dd><dt>Сервер</dt><dd>'+(s?srvTag(s):'—')+'</dd>'+(v.path?'<dt>Путь</dt><dd class="mono" style="font-size:11px">'+esc(v.path)+'</dd>':'')+'</dl>'+
   '<div style="display:flex;flex-direction:column;gap:8px;margin-top:16px">'+
   '<button class="btn" data-action="lb-poster">'+icon('image',14)+' Скачать постер (PNG)</button>'+
   '<button class="btn" data-action="lb-copy">'+icon('copy',14)+' Копировать метаданные</button>'+
   '<button class="btn" data-action="lb-in-db">'+icon('db',14)+' Показать в базе</button></div>'+
   '<div class="dim" style="font-size:11px;margin-top:16px">← → — листать · Space — пауза · Esc — закрыть</div>';
  $('#lb-dur').textContent=durText(v.duration);$('#lb-pos').textContent=(LB.idx+1)+' / '+LB.list.length;
  const seek=$('#lb-seek');seek.max=v.duration||0}
function lbFilm(){const film=$('#lb-film');film.innerHTML=LB.list.map((id,i)=>{const v=vid(id);if(!v)return'';
  return'<div class="fitem'+(i===LB.idx?' on':'')+'" data-action="lb-jump" data-idx="'+i+'">'+posterImg(v)+(v.duration>0?'<span class="fd">'+fmtDur(v.duration)+'</span>':'')+'</div>'}).join('');
  const on=$('.fitem.on');if(on)on.scrollIntoView({inline:'center',block:'nearest',behavior:'smooth'})}
function lbSelect(idx){if(!LB.list.length)return;LB.idx=((idx%LB.list.length)+LB.list.length)%LB.list.length;LB.t=0;lbInfo();lbFilm();lbLoad()}
function lbGo(d){lbSelect(LB.idx+d);Sound.tick()}
function lbClose(){LB.open=false;LB.req++;const el=$('#lb-video');if(el){el.pause();el.removeAttribute('src');el.load()}$('#lb-root').innerHTML=''}
/* ================= actions ================= */
function copyText(txt,msg){const done=()=>toast(msg||'Скопировано в буфер обмена',{type:'success'});
  if(navigator.clipboard&&navigator.clipboard.writeText)navigator.clipboard.writeText(txt).then(done).catch(()=>fallback());else fallback();
  function fallback(){const ta=document.createElement('textarea');ta.value=txt;document.body.appendChild(ta);ta.select();try{document.execCommand('copy');done()}catch(e){}ta.remove()}}
function downloadVideo(ids){const ok=ids.filter(id=>{const v=vid(id);return v&&(v.status==='found'||v.status==='error')});
  if(!ok.length){toast('Среди выбранных нет видео для скачивания',{type:'warn'});return}
  openTaskModal('download',ok)}
const Actions={
'menu':()=>{const open=document.body.classList.toggle('nav-open');const b=$('.hamb');if(b)b.setAttribute('aria-expanded',open?'true':'false')},
'sound':()=>{state.ui.sound=!state.ui.sound;Sound.on=state.ui.sound;updateTopbar();if(state.ui.sound){Sound.init();Sound.tick()}toast(state.ui.sound?'Звук уведомлений включён':'Звук выключен',{type:'info',duration:2200})},
'new-task':()=>openTaskModal(),
'task-back':()=>{taskModalType=null;openTaskModal()},
'add-server':()=>openServerModal(),
'modal-close':()=>closeModal(),
'drawer-close':()=>closeDrawer(),
'quick-term':()=>{const s=onlineSrvs()[0];if(s){state.ui.monServer=s.id;state.ui.focusTerm=true;go('monitoring')}},
'srv-open':d=>openDrawer('server',d.id),
'srv-term':d=>{state.ui.monServer=d.id;state.ui.focusTerm=true;closeDrawer();go('monitoring')},
'srv-restart':async d=>{const s=srv(d.id);if(!s)return;
  const r=await request('/workers/'+s.nid+'/restart',{method:'POST'});
  if(r===null)return;toast('Агент '+s.label+' перезапускается',{type:'success'});Sound.tick();
  await loadCoreData();softRefresh()},
'srv-del':async d=>{const s=srv(d.id);if(!s)return;
  if(!confirm('Удалить сервер '+s.label+' из пула? Действие необратимо.'))return;
  const r=await request('/workers/'+s.nid,{method:'DELETE'});if(r===null&&api.lastError)return;
  closeDrawer();await reload('Сервер '+s.label+' удалён из пула')},
'mon-server':d=>{state.ui.monServer=d.id;refresh()},
'mon-pause':()=>{state.ui.chartsPaused=!state.ui.chartsPaused;state.ui.pausedAt=Date.now();refresh()},
'term-clear':()=>{if(Term._clear)Term._clear()},
't-filter':d=>{state.ui.tFilter=d.id;refresh()},
't-dl-toggle':()=>{const has=state.tasks.filter(t=>t.type==='download');const current=state.ui.tDownloadsOpen===null?(has.length<=8):state.ui.tDownloadsOpen;state.ui.tDownloadsOpen=!current;Pages.tasks._sig='';Pages.tasks.update()},
't-dl-pause':async()=>{
  const dls=state.tasks.filter(t=>t.type==='download'&&['running','queued'].includes(t.status));
  if(!dls.length){toast('Нет активных автоскачиваний',{type:'info'});return}
  const r=await request('/downloads/action',{method:'POST',body:JSON.stringify({action:'pause'})});
  if(r===null)return;
  await loadCoreData();softRefresh();
  toast((r.count||0)?'Все загрузки приостановлены':'Нет активных автоскачиваний',{type:(r.count||0)?'warn':'info'})},
't-dl-resume':async()=>{
  const dls=state.tasks.filter(t=>t.type==='download'&&t.status==='paused');
  if(!dls.length){toast('Нет приостановленных загрузок',{type:'info'});return}
  const r=await request('/downloads/action',{method:'POST',body:JSON.stringify({action:'resume'})});
  if(r===null)return;
  await loadCoreData();softRefresh();
  toast((r.count||0)?'Загрузки продолжаются':'Нет приостановленных загрузок',{type:(r.count||0)?'success':'info'})},
't-dl-stop':async()=>{
  const dls=state.tasks.filter(t=>t.type==='download'&&['running','queued','paused'].includes(t.status));
  if(!dls.length){toast('Нет активных автоскачиваний',{type:'info'});return}
  const r=await request('/downloads/action',{method:'POST',body:JSON.stringify({action:'stop'})});
  if(r===null)return;
  await loadCoreData();softRefresh();
  toast((r.count||0)?'Автоскачивание остановлено':'Нет активных автоскачиваний',{type:(r.count||0)?'warn':'info'})},
'task-open':d=>openDrawer('task',d.id),
'task-start':async d=>{const t=task(d.id);if(!t)return;
  const path=t.status==='paused'?'/jobs/'+t.nid+'/resume':'/jobs/'+t.nid+'/start';
  const r=await request(path,{method:'POST'});if(r===null)return;
  toast(t.status==='paused'?'Задача продолжена':'Задача запущена',{type:'success'});Sound.tick();
  await loadCoreData();Pages.tasks._sig='';softRefresh()},
'task-pause':async d=>{const t=task(d.id);if(!t)return;
  const r=await request('/jobs/'+t.nid+'/pause',{method:'POST'});if(r===null)return;
  toast('Задача на паузе',{type:'warn'});await loadCoreData();Pages.tasks._sig='';softRefresh()},
'task-stop':async d=>{const t=task(d.id);if(!t)return;
  const r=await request('/jobs/'+t.nid+'/stop',{method:'POST'});if(r===null)return;
  t.status='stopped';t.active=0;t.speed=0;
  t.items.forEach(it=>{if(!['done','missing','error'].includes(it.status))it.status='stopped'});
  const raw=dataCache.jobs.find(j=>j.id===t.nid);if(raw){raw.status='stopped';raw.paused=true}
  Pages.tasks._sig='';softRefresh();
  toast('Задача остановлена',{type:'warn'});await loadCoreData();softRefresh()},
'task-repeat':async d=>{const t=task(d.id);if(!t||!t.raw)return;
  const cfg=JSON.parse(JSON.stringify(t.raw.config||{}));
  cfg.name=(cfg.name||'job')+'-repeat-'+Date.now();cfg.priority=Math.max(0,...state.tasks.map(x=>x.order))+1;
  if(t.type==='download'){cfg.items=(cfg.items||[]).filter(it=>{const v=vid('vid-'+it.video_id);return v&&v.status!=='done'}).map(it=>({video_id:it.video_id,status:'pending',bytes:0,speed:0,server_id:0}));
    if(!cfg.items.length){toast('Все видео этой задачи уже скачаны',{type:'info'});return}}
  const r=await request('/jobs',{method:'POST',body:JSON.stringify(cfg)});if(r===null)return;
  closeDrawer();await loadCoreData();softRefresh();toast('Задача поставлена в очередь повторно',{type:'success'})},
'task-del':async d=>{const t=task(d.id);if(!t)return;
  if(!confirm('Удалить задачу «'+t.title+'»?'))return;
  if(t.status==='running'||t.status==='paused')await request('/jobs/'+t.nid+'/stop',{method:'POST'});
  const r=await request('/jobs/'+t.nid,{method:'DELETE'});if(r===null&&api.lastError)return;
  dataCache.jobs=dataCache.jobs.filter(j=>j.id!==t.nid);
  closeDrawer();state.ui.tSel.delete(d.id);rebuildCore();softRefresh();await loadCoreData();softRefresh();toast('Задача «'+t.title+'» удалена',{type:'success'})},
'bulk-t-stop':async()=>{const ids=[...state.ui.tSel];const jobs=ids.map(task).filter(t=>t&&['running','paused','queued'].includes(t.status));
  const results=await Promise.all(jobs.map(t=>request('/jobs/'+t.nid+'/stop',{method:'POST'})));
  state.ui.tSel.clear();await loadCoreData();softRefresh();
  if(results.every(r=>r!==null))toast('Выбранные задачи остановлены',{type:'warn'})},
'bulk-t-del':async()=>{const ids=[...state.ui.tSel];const jobs=ids.map(task).filter(Boolean);
  if(!jobs.length)return;if(!confirm('Удалить задач: '+jobs.length+'?'))return;
  await Promise.all(jobs.map(async t=>{if(t.status==='running'||t.status==='paused')await request('/jobs/'+t.nid+'/stop',{method:'POST'});await request('/jobs/'+t.nid,{method:'DELETE'})}));
  const gone=new Set(jobs.map(t=>t.nid));dataCache.jobs=dataCache.jobs.filter(j=>!gone.has(j.id));
  state.ui.tSel.clear();rebuildCore();softRefresh();await loadCoreData();softRefresh();toast('Удалено задач: '+jobs.length,{type:'success'})},
'bulk-t-clear':()=>{state.ui.tSel.clear();refresh()},
'v-open':d=>openDrawer('video',d.id),
'v-sort':d=>{const k=d.key;const map={kid:'kid',title:'title',duration:'duration',published:'published',size:'size'};
  state.ui.vSort=state.ui.vSort===map[k]+'_desc'?map[k]+'_asc':map[k]+'_desc';refresh()},
'v-prev':()=>{state.ui.vPage--;refresh()},
'v-next':()=>{state.ui.vPage++;refresh()},
'v-download':d=>{closeDrawer();downloadVideo([d.id])},
'v-play':d=>{closeDrawer();openLightbox(d.id)},
'v-copy':d=>{const v=vid(d.id);if(v)copyText(JSON.stringify({kinescope_id:v.kid,title:v.title,duration_sec:v.duration,published_at:new Date(v.publishedAt).toISOString(),status:v.status,server:srv(v.serverId)?.host||null,path:v.path,size_bytes:v.size},null,2),'Метаданные видео скопированы')},
'v-del':async d=>{const v=vid(d.id);if(!v)return;
  if(!confirm('Удалить видео '+v.kid+' из базы?'))return;
  const r=await request('/service/video/'+v.nid,{method:'DELETE'});if(r===null&&api.lastError)return;
  closeDrawer();state.ui.vSel.delete(v.id);
  // Drop the row immediately so the delete button cannot linger while the
  // follow-up snapshot requests are in flight.
  state.videos=state.videos.filter(x=>x.nid!==v.nid);rebuildCore();softRefresh();
  await reload('Видео '+v.kid+' удалено из базы')},
'bulk-v-download':()=>downloadVideo([...state.ui.vSel]),
'bulk-v-del':async()=>{const ids=[...state.ui.vSel];const nids=ids.map(id=>vid(id)).filter(Boolean).map(v=>v.nid);
  if(!nids.length)return;if(!confirm('Удалить видео: '+nids.length+'?'))return;
  const r=await request('/service/videos/delete',{method:'POST',body:JSON.stringify({ids:nids})});
  if(r===null&&api.lastError)return;
  state.ui.vSel.clear();await reload('Удалено видео: '+nids.length)},
'bulk-v-clear':()=>{state.ui.vSel.clear();refresh()},
'view-save':()=>openViewModal(),
'view-apply':d=>{const v=state.views.find(x=>x.id===d.id);if(!v)return;Object.assign(state.ui,{vQuery:v.filters.q,vStatus:v.filters.status,vServer:v.filters.server,vSort:v.filters.sort,vPage:1});refresh();toast('Вид «'+v.name+'» применён',{type:'info',duration:2200})},
'view-del':async d=>{const v=state.views.find(x=>x.id===d.id);if(!v)return;
  const r=await request('/views/'+v.nid,{method:'DELETE'});if(r===null&&api.lastError)return;
  await reload('Вид «'+v.name+'» удалён')},
'g-open':d=>openLightbox(d.id,Pages.gallery.list().map(v=>v.id)),
'g-go-db':()=>go('videos'),
'lb-close':()=>lbClose(),
'lb-prev':()=>lbGo(-1),
'lb-next':()=>lbGo(1),
'lb-jump':d=>{lbSelect(+d.idx);Sound.tick()},
'lb-play':()=>lbTogglePlay(),
 'lb-mute':()=>{const el=$('#lb-video');if(!el)return;el.muted=!el.muted;localStorage.setItem('kfarm.muted',el.muted?'1':'0');syncLbMute()},
'lb-poster':()=>{const el=$('#lb-video');if(!el||!el.videoWidth){toast('Кадр ещё не готов',{type:'warn'});return}
  try{const c=document.createElement('canvas');c.width=el.videoWidth;c.height=el.videoHeight;c.getContext('2d').drawImage(el,0,0,c.width,c.height);
    const v=lbVideo();const a=document.createElement('a');a.href=c.toDataURL('image/png');a.download='kinescope-'+(v?v.kid:'frame')+'.png';a.click();
    toast('Кадр сохранён (PNG)',{type:'success'})}
  catch(e){toast('Браузер не разрешил сохранить кадр',{type:'error'})}},
'lb-copy':()=>{const v=lbVideo();if(v)copyText(JSON.stringify({kinescope_id:v.kid,title:v.title,duration_sec:v.duration,published_at:new Date(v.publishedAt).toISOString(),server:srv(v.serverId)?.host||null,path:v.path,size_bytes:v.size},null,2),'Метаданные скопированы')},
'lb-in-db':()=>{const v=lbVideo();lbClose();state.ui.vQuery=v?String(v.kid):'';state.ui.vStatus='all';state.ui.vServer='all';state.ui.vPage=1;go('videos');if(v)openDrawer('video',v.id)}
};
document.addEventListener('click',e=>{
  if(e.target.closest('input,select,textarea,label'))return;
  const el=e.target.closest('[data-action]');if(!el)return;
  const fn=Actions[el.dataset.action];if(fn){e.preventDefault();fn(el.dataset,e)}});
document.addEventListener('change',e=>{const el=e.target.closest('[data-change]');if(!el)return;const k=el.dataset.change;
  if(k==='v-check'){el.checked?state.ui.vSel.add(el.dataset.id):state.ui.vSel.delete(el.dataset.id);Pages.videos.update()}
  else if(k==='v-check-all'){const vs=Pages.videos.filtered().slice((state.ui.vPage-1)*V_PER,state.ui.vPage*V_PER);vs.forEach(v=>el.checked?state.ui.vSel.add(v.id):state.ui.vSel.delete(v.id));Pages.videos.update()}
  else if(k==='t-check'){el.checked?state.ui.tSel.add(el.dataset.id):state.ui.tSel.delete(el.dataset.id);Pages.tasks.update()}
  else if(k==='v-status'){state.ui.vStatus=el.value;state.ui.vPage=1;refresh()}
  else if(k==='v-server'){state.ui.vServer=el.value;state.ui.vPage=1;refresh()}
  else if(k==='autoqueue'){state.ui.autoQueue=el.checked;toast(el.checked?'Автоочередь включена':'Автоочередь выключена',{type:'info',duration:2200})}
  else if(k==='mon-range'){state.ui.monRange=+el.value}
  else if(k==='ev-level'){state.ui.ev.level=el.value;Pages.monitoring.loadEvents()}
  else if(k==='ev-result'){state.ui.ev.result=el.value;Pages.monitoring.loadEvents()}
  else if(k==='ev-job'){state.ui.ev.job=el.value;Pages.monitoring.loadEvents()}
  else if(k==='ev-server'){state.ui.ev.server=el.value;Pages.monitoring.loadEvents()}
  else if(k==='ev-period'){state.ui.ev.period=el.value;Pages.monitoring.loadEvents()}
  else if(k==='theme'){applyTheme(el.value,true)}
  else if(k==='g-sort'){state.ui.gSort=el.value;Pages.gallery._sig='';Pages.gallery.update()}});
let inputTm=null;
document.addEventListener('input',e=>{const el=e.target.closest('[data-input]');if(!el)return;const k=el.dataset.input;
  if(k==='seek'){const v=$('#lb-video');const value=Number(el.value);
    if(v&&isFinite(value)){const target=isFinite(v.duration)?Math.min(Math.max(0,value),v.duration):Math.max(0,value);
      v.currentTime=target;LB.t=target;const cur=$('#lb-cur');if(cur)cur.textContent=fmtDur(target)}return}
  if(k==='volume'){const v=$('#lb-video');if(v){v.volume=clamp(+el.value,0,1);v.muted=v.volume===0;
    localStorage.setItem('kfarm.volume',String(v.volume));localStorage.setItem('kfarm.muted',v.muted?'1':'0');syncLbMute()}return}
  clearTimeout(inputTm);inputTm=setTimeout(()=>{
    if(k==='v-q'){state.ui.vQuery=el.value;state.ui.vPage=1;Pages.videos.update()}
    else if(k==='ev-q'){state.ui.ev.q=el.value;Pages.monitoring.loadEvents()}
    else if(k==='t-q'){state.ui.tQuery=el.value;Pages.tasks.update()}
    else if(k==='g-q'){state.ui.gQuery=el.value;Pages.gallery._sig='';Pages.gallery.update()}},130)});
document.addEventListener('pointerdown',e=>{if(e.target.id==='lb-seek')LB.scrubbing=true});
document.addEventListener('pointerup',()=>LB.scrubbing=false);
document.addEventListener('keydown',e=>{
  if(LB.open){if(e.key==='Escape')lbClose();
    else if(e.key==='ArrowRight'||e.key==='ArrowLeft'){if(e.target.id!=='lb-seek')lbGo(e.key==='ArrowRight'?1:-1)}
    else if(e.key===' '&&e.target.tagName!=='INPUT'){e.preventDefault();Actions['lb-play']()}return}
  if(e.key==='Escape'){if($('#modal-root').childElementCount)closeModal();else if(drawerState)closeDrawer();else{document.body.classList.remove('nav-open');const hb=$('.hamb');if(hb)hb.setAttribute('aria-expanded','false')}}});
/* ================= init ================= */
function initChrome(){const hb=$('.hamb');if(hb){hb.innerHTML=icon('menu',18);hb.setAttribute('aria-expanded',document.body.classList.contains('nav-open')?'true':'false');
    hb.addEventListener('click',e=>{e.preventDefault();e.stopPropagation();Actions.menu()})}
  const nt=$('#tb-newtask');if(nt)nt.innerHTML=icon('plus',15)+' Новая задача';
  applyTheme(themeMode())}
function bindAuth(){
  const form=$('#login-form');if(form)form.addEventListener('submit',async e=>{e.preventDefault();
    const fd=new FormData(form);const err=$('#login-err');if(err){err.textContent='';err.style.display='none'}
    try{await login(String(fd.get('email')),String(fd.get('password')))}
    catch(ex){if(err){err.textContent=ex.message||'Не удалось войти';err.style.display='block'}}});
  const reg=$('#register-form');if(reg)reg.addEventListener('submit',async e=>{e.preventDefault();
    const fd=new FormData(reg);const err=$('#register-err');if(err){err.textContent='';err.style.display='none'}
    const password=String(fd.get('password')),password2=String(fd.get('password2'));
    try{
      if(password!==password2)throw new Error('Пароли не совпадают');
      await register(String(fd.get('username')).trim(),String(fd.get('email')).trim(),password);
      reg.reset();toggleAuth(false)}
    catch(ex){if(err){err.textContent=ex.message||'Не удалось зарегистрироваться';err.style.display='block'}}});
  const toggle=$('#auth-toggle');if(toggle)toggle.addEventListener('click',()=>toggleAuth(reg&&reg.hidden));
  const out=$('#logout');if(out)out.addEventListener('click',()=>{stopPolling();Auth.clear();showAuth();closeDrawer();closeModal();lbClose();
    state.servers=[];state.videos=[];state.tasks=[];state.events=[];state.views=[];
    serverIndex=new Map();videoIndex=new Map();taskIndex=new Map();
    if(page&&page.destroy)page.destroy();page=null;navSig='';$('#page').innerHTML=''})}
function toggleAuth(showRegister){
  const login=$('#login-form'),reg=$('#register-form'),toggle=$('#auth-toggle');
  if(!login||!reg)return;
  login.hidden=showRegister;reg.hidden=!showRegister;
  if(toggle)toggle.textContent=showRegister?'Уже есть аккаунт? Войти':'Нет аккаунта? Зарегистрироваться';
  const errs=$$('#auth-root .err');errs.forEach(el=>{el.textContent='';el.style.display='none'});
  const first=showRegister?reg.querySelector('input'):login.querySelector('input');if(first)first.focus()
}
async function boot(){initChrome();bindAuth();
  if(!Auth.access||!Auth.claims()){showAuth();return}
  try{const claims=Auth.claims();await apiFetch('/users/'+claims.user_id)}catch(ex){if(ex.status===401)return}
  await bootData()}
boot();
let lastChartDraw=0;
(function loop(now){const t=now||Date.now();if(!document.hidden&&page&&page.charts&&page.charts.length&&t-lastChartDraw>=250){lastChartDraw=t;page.charts.forEach(c=>c.draw(Date.now()))}requestAnimationFrame(loop)})(0);
