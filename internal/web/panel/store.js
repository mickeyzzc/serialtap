// serialtap 观测面板 · store：跨模块共享状态（设备/日志缓冲/选择集/mesh/视图名）
// 与实时数据管道（多路复用 SSE → 日志缓冲/波形/合并流）。

import { isRemoteDev, parseTs } from "./core.js";
import { waveFeedDev } from "./wave.js";
import { scheduleLogRender } from "./logs.js";

export let status = {devices:[]};
export const setStatus = v => { status = v; };
export const prevSize = {}, rate = {}, rateHist = {};
export let evStats = {total: 0, err: 0, crit: 0, life: 0};
export const setEvStats = v => { evStats = v; };
export let cfgInfo = null;
export const setCfgInfo = v => { cfgInfo = v; };          // /api/config 载荷（mesh 区"本机"行与配置速览共用）
export const logs = {};             // "dev/serial" → 日志缓冲（常开复用 SSE 后台喂，换页不丢）
export const knownDevs = new Set();   // 见过的设备键：新设备自动进多选（默认勾上）
export const LOG_CAP = 256 * 1024, SPARK_N = 120;

// devMeta: 设备键 → 展示元数据（本地查 status，远程查 mesh 聚合）。
export function devMeta(k){
  if (!isRemoteDev(k)){
    const d = status.devices.find(x => x.name === k);
    return {name: k, tty: d ? d.tty : "", state: d ? d.state : "", remote: false};
  }
  const i = k.indexOf("/"), pn = k.slice(0, i), dn = k.slice(i+1);
  const p = (mesh.peers || []).find(x => x.name === pn);
  const d = p && (p.devices || []).find(x => x.name === dn);
  return {name: dn, tty: d ? d.tty : "", state: d ? d.state : "", remote: true, peer: pn};
}
export function allDevKeys(){
  const ks = status.devices.map(d => d.name);
  if (mesh.enabled) for (const p of mesh.peers) for (const d of (p.devices || [])) ks.push(p.name + "/" + d.name);
  return ks;
}
export let view = "logs";
export const setViewName = v => { view = v; };
function loadSet(key){ try { const a = JSON.parse(localStorage.getItem(key) || "[]");
  return new Set(Array.isArray(a) ? a.filter(x => typeof x === "string") : []); } catch { return new Set(); } }
export const logSel = loadSet("st_logsel"), waveSel = loadSet("st_wavesel");
export function autoAdopt(){ // 新接入的设备默认进两个多选（用户取消勾选的不受影响）
  for (const k of allDevKeys()) if (!knownDevs.has(k)){ knownDevs.add(k); logSel.add(k); waveSel.add(k); }
}

// 全部设备共用一条多路复用 SSE（/api/live）：浏览器对同 host 只有 ~6 条
// 并发连接，每设备一条常开流会耗尽连接池（多板时页面卡死、第二开面板连首
// 页都进不来）。帧 {dev, chunk} → 喂三处：日志缓冲、波形缓冲（后台采样）、
// 合并流。设备增减时重连（各设备重放末尾 16KB）；断线由 EventSource 自动重连。
let liveES = null, liveSig = null;
export function feedDeviceChunk(dev, chunk){
  const k = dev + "/serial";
  logs[k] = (logs[k] || "") + chunk;
  if (logs[k].length > LOG_CAP) logs[k] = logs[k].slice(-LOG_CAP);
  waveFeedDev(dev, chunk);
  const lines = chunk.split("\n");          // 合并流：按行拆，半行留到下个 chunk 拼装
  lines[0] = (merge.tail[dev] || "") + lines[0];
  merge.tail[dev] = lines.pop();
  for (const l of lines) if (l) merge.q.push({d: dev, t: parseTs(l), l, seq: merge.seq++});
  if (merge.q.length > 4000) merge.q = merge.q.slice(-3000);
  if (view === "logs") scheduleLogRender();
}
export function ensureLivePipe(){
  const keys = allDevKeys().slice().sort().join(",");
  if (liveES && liveSig === keys) return;
  liveSig = keys;
  if (liveES){ liveES.close(); liveES = null; }
  if (!keys) return;
  liveES = new EventSource(`/api/live?kind=serial&devices=${encodeURIComponent(keys)}`);
  liveES.onmessage = ev => {
    let m; try { m = JSON.parse(ev.data); } catch { return; }
    if (!m.dev || typeof m.chunk !== "string") return;
    feedDeviceChunk(m.dev, m.chunk);
  };
}
export const merge = {q: [], tail: {}, seq: 0};   // 合并流：到达序入队，渲染时按时间戳归位

// —— mesh 多机互联：peer 聚合（6s 一轮；对端查询本身带 5s 超时，别更快） ——
export let mesh = {enabled:false, peers:[]};
export const setMesh = v => { mesh = v; };
export let meshPending = [];   // 待授权配对请求（mesh-pair 查询）
export const setMeshPending = v => { meshPending = v; };
// mesh 管理视图：配对表（approved/pending/revoked）+ authority 状态 + 本机身份。
export let meshAdmin = {pairs: [], authority: null, self: null};
export const setMeshAdmin = v => { meshAdmin = v; };

// —— 面板健康与设备页交互态 ——
// daemonOK: 最近一次 /api/status 是否成功（问题中心据此区分"守护挂了"与"设备异常"）
export let daemonOK = true;
export const setDaemonOK = v => { daemonOK = v; };
// devSel: 设备页勾选集（会话内；批量操作的作用对象）
export const devSel = new Set();
// detailDev: 设备页展开详情的设备键（null = 收起）
export let detailDev = null;
export const setDetailDev = v => { detailDev = v; };
// issuesCount: 问题中心当前待处理数（bad+warn），KPI 与引导共用
export let issuesCount = 0;
export const setIssuesCount = v => { issuesCount = v; };
