// serialtap 观测面板 · wave：波形视图（自动帧型识别、命名通道、大图/网格、提取与 CSV 导出）。

import { $, esc, t, WAVE_COLORS, stamp, download, keyActivate } from "./core.js";
import { status, logs, devMeta, allDevKeys } from "./store.js";
import { view, waveSel } from "./store.js";
import { toast } from "./ui.js";

// ═══════════ 波形视图 ═══════════
// 通用示波器：零配置自动识别遥测帧（行首记号为帧型），key=value 记号成为命名
// 通道，纯数字记号成为位置通道（十六进制块天然不是纯数字，自动排除）；多帧型
// 时取近期最活跃的帧型。自定义正则仍是逃生门（高级项，按设备各自记忆）。
// 解析/绘制全在浏览器；每台设备独立缓冲由各自的常开 serial 流后台喂——
// 网格/大图/勾选切换只是换绘哪几份，波形连续。
export let waveMode = localStorage.getItem("st_wavemode") === "big" ? "big" : "grid";
export let waveBigDev = null;
export const setWaveBigDev = v => { waveBigDev = v; };
let waveFrozen = false, waveFrozenAt = 0;
let waveHover = null;        // {x} 大图画布像素
let waveGridSig = "";
const waveBufs = new Map();  // dev → {samples, tail, re, reG, chNames, frameStats}
function wstate(dev){
  let w = waveBufs.get(dev);
  if (!w){
    w = {samples: [], tail: "", re: null, reG: null, chNames: [], frameStats: {}, kv: {}};
    waveBufs.set(dev, w);
  }
  return w;
}
const WAVE_MAX_CH = 6, WAVE_MAX = 60000, WAVE_NUM = /^-?\d+(?:\.\d+)?$/;

export function setWaveMode(m){
  waveMode = m;
  localStorage.setItem("st_wavemode", m);
  for (const t of document.querySelectorAll("#waveViewTabs .tab"))
    t.classList.toggle("on", t.dataset.m === m);
  waveGridSig = "";
  syncWaveDevSel();
  syncWaveGrid();
}
for (const t of document.querySelectorAll("#waveViewTabs .tab")){
  t.onclick = () => setWaveMode(t.dataset.m);
  keyActivate(t, "tab");
}

// 大图设备下拉：不回网格也能换台
export function syncWaveDevSel(){
  const sel = $("waveDevSel"), keys = allDevKeys();
  sel.innerHTML = keys.map(k => `<option value="${esc(k)}">${esc(k)}</option>`).join("");
  if (!waveBigDev && keys.length) waveBigDev = keys[0];
  if (waveBigDev && keys.includes(waveBigDev)) sel.value = waveBigDev;
}
$("waveDevSel").onchange = () => {
  waveBigDev = $("waveDevSel").value || waveBigDev;
  waveGridSig = ""; syncWaveGrid();
};
$("waveWin").value = localStorage.getItem("st_wavewin") || "60";
$("waveWin").onchange = () => localStorage.setItem("st_wavewin", $("waveWin").value);

export function syncWaveGrid(){
  if (view !== "wave") return;
  const row = $("waveGrid"), keys = allDevKeys().filter(k => waveSel.has(k));
  row.classList.toggle("hidden", waveMode === "big");
  $("waveBox").classList.toggle("hidden", waveMode !== "big");
  const sig = keys.join("|") + "#" + waveMode;
  if (sig === waveGridSig) return;
  waveGridSig = sig;
  if (waveMode === "big"){
    if (!waveBigDev || (!keys.includes(waveBigDev) && !allDevKeys().includes(waveBigDev)))
      waveBigDev = keys[0] || allDevKeys()[0] || null;
    return;
  }
  if (!keys.length){
    row.innerHTML = '<div class="dim" style="padding:10px">' + t("勾选上方设备开始观察波形") + '</div>';
    return;
  }
  row.innerHTML = "";
  for (const k of keys){
    const m = devMeta(k);
    const el = document.createElement("div");
    el.className = "wmini";
    el.innerHTML = `<div class="whd"><b>${esc(m.name)}</b>` +
      (m.remote ? `<span class="dim">⌗ ${esc(m.peer)}</span>` : "") +
      `<button class="wbig" style="margin-left:auto" title="${t("切到单机大图（冻结/悬停/提取/")}CSV）">${t("大图")}</button></div>` +
      `<canvas data-dev="${esc(k)}"></canvas>`;
    el.querySelector(".wbig").onclick = () => { waveBigDev = k; setWaveMode("big"); };
    row.appendChild(el);
  }
}

// applyXtr: 应用自定义提取正则到设备（空 = 恢复自动识别）。无效正则返回 false 不动状态。
function applyXtr(dev, src){
  let re = null, reG = null;
  if (src){
    try { re = new RegExp(src); reG = new RegExp(src, "g"); }
    catch { return false; }
  }
  const wv = wstate(dev);
  wv.re = re; wv.reG = reG;
  wv.samples = []; wv.chNames = []; wv.frameStats = {}; wv.kv = {};
  return true;
}
// xtrTest: 对大图设备最近 20 行原始日志逐行试跑当前输入，应用前先看见每行提出什么。
function xtrTest(){
  const src = $("xtrRe").value.trim();
  $("xtrErr").textContent = "";
  const pv = $("xtrPreview");
  if (!src){ pv.textContent = t("（输入正则后这里显示每行提取出的通道值）"); return; }
  let re, reG;
  try { re = new RegExp(src); reG = new RegExp(src, "g"); }
  catch(e){ $("xtrErr").textContent = t("✗ 正则无效:") + " " + e.message; pv.textContent = ""; return; }
  const hasGroups = re.source.indexOf("(") >= 0;
  const lines = (logs[(waveBigDev || "") + "/serial"] || "").split("\n").filter(l => l.trim()).slice(-20);
  const rows = [];
  let hit = 0;
  for (const l of lines){
    const body = stripAnsi(l.replace(/^\[[^\]]*\]\s?/, ""));
    let vals = [];
    if (hasGroups){
      const m = re.exec(body);
      if (m) for (let i = 1; i < m.length && vals.length < 8; i++){
        const v = parseFloat(m[i]); if (!Number.isNaN(v)) vals.push(v);
      }
    } else {
      for (const mm of body.match(reG) || []){
        if (vals.length >= 8) break;
        const v = parseFloat(mm); if (!Number.isNaN(v)) vals.push(v);
      }
    }
    if (vals.length) hit++;
    const left = vals.length ? vals.map(v => v.toFixed(2)).join("  ") : t("(不匹配)");
    const right = body.length > 58 ? body.slice(0, 58) + "…" : body;
    rows.push(left + "  ← " + right);
  }
  const chInfo = hasGroups
    ? t("捕获组") + " " + (re.source.match(/\(/g) || []).length + " " + t("个 → 同数通道")
    : t("无捕获组 → 行内命中各为一通道");
  pv.textContent = chInfo + t("，命中") + " " + hit + "/" + lines.length + " " + t("行") + "\n\n" + rows.join("\n");
}
// stripAnsi: 板子日志常带终端颜色转义（ESC[0;32m…），波形提取/帧型识别和
// 自定义正则都对干净文本写
function stripAnsi(s){ return s.replace(/\x1b\[[0-9;]*[A-Za-z]/g, ""); }
// autoChannels: 一行 → {frame, ch:[{name,val}], kv:[{name,val}]}；两者皆空返回 null。
// 命名通道（kv：key=数值，含带单位 T=28.1C）跨帧型全局聚合——低频但重要的测量
//（如每秒一条的温度）不该被更高频的帧型挤出画面；位置通道（ch：tick/v2…）
// 语义依赖行格式，按帧型分组、绘制时只画当前活跃帧型的。
// 形态：① ESP-IDF 日志 "I (2944) tag: msg"（帧型 级别·tag）；② 行首 key=value；
// ③ 记号式遥测（#S1 … 纯数字/key=value 记号）。
const IDF_RE = /^\s*([EIVWD])\s*\((\d+)\)\s*([\w.-]+):/;
// kvToken: "T=28.1C"→T:28.1（小数+单位字母=测量值）；"heap=123"→heap:123；
// "RDDID=41BB07FF"/"paddr=0x3c"→null（整数+字母 / 0x 前缀 = 十六进制寄存器值）
function kvToken(t){
  const m = /^([A-Za-z_][\w-]*)=(-?\d+(?:\.\d+)?)(.*)$/.exec(t);
  if (!m) return null;
  if (/^[xX]/.test(m[3])) return null;
  if (m[2].indexOf(".") < 0 && /^[A-Za-z]/.test(m[3])) return null;
  return {name: m[1], val: parseFloat(m[2])};
}
function idfChannels(body){
  const m = IDF_RE.exec(body);
  if (!m) return null;
  const ch = [{name: "tick", val: parseFloat(m[2])}];
  const kv = [];
  const rest = body.slice(m.index + m[0].length);
  for (const mm of rest.matchAll(/-?\d+(?:\.\d+)?/g)){
    if (ch.length >= WAVE_MAX_CH) break;
    const before = rest[mm.index - 1] || " ", after = rest[mm.index + mm[0].length] || " ";
    if (/[\w.]/.test(before) || /[\w.]/.test(after)) continue; // 嵌在词/十六进制/单位数
    if (before === "=") continue; // key=数值 → 命名通道，不重复计数
    ch.push({name: "v" + (ch.length + 1), val: parseFloat(mm[0])});
  }
  for (const t of rest.split(/\s+/)){
    const k = kvToken(t);
    if (k && kv.length < 8) kv.push(k);
  }
  return {frame: m[1] + "·" + m[3], ch, kv};
}
function autoChannels(body){
  const idf = idfChannels(body);
  if (idf) return idf;
  const toks = body.split(/\s+/);
  if (toks.length < 2) return null;
  const ch = [], kv = [];
  const kvHead = !!kvToken(toks[0]);
  const frame = kvHead ? "#kv" : toks[0];
  for (let i = kvHead ? 0 : 1; i < toks.length; i++){
    const k = kvToken(toks[i]);
    if (k){ if (kv.length < 8) kv.push(k); continue; }
    if (!kvHead && WAVE_NUM.test(toks[i]) && ch.length < WAVE_MAX_CH)
      ch.push({name: "v"+i, val: parseFloat(toks[i])});
  }
  if (!ch.length && !kv.length) return null;
  return {frame, ch, kv};
}
export function waveFeedDev(dev, chunk){
  // 注意：采样永不停（冻结只冻结显示窗口）——停采样会丢历史，冻结的意义
  // 是"定格看"，不是"漏掉这段"
  const wv = wstate(dev);
  wv.tail += chunk;
  const lines = wv.tail.split("\n");
  wv.tail = lines.pop(); // 末段可能是半行，跨 chunk 拼装
  const now = Date.now();
  for (const line of lines){
    // 剥掉面板加的 [时间戳] 前缀与 ANSI 颜色码：提取对准板子原始行
    const body = stripAnsi(line.replace(/^\[[^\]]*\]\s?/, ""));
    if (wv.re){
      let vals = [];
      if (wv.re.source.indexOf("(") >= 0){
        const m = wv.re.exec(body);
        if (m) for (let i = 1; i < m.length && vals.length < WAVE_MAX_CH; i++){
          const v = parseFloat(m[i]); if (!Number.isNaN(v)) vals.push(v);
        }
      } else {
        for (const mm of body.match(wv.reG) || []){
          if (vals.length >= WAVE_MAX_CH) break;
          const v = parseFloat(mm); if (!Number.isNaN(v)) vals.push(v);
        }
      }
      if (!vals.length) continue;
      if (wv.chNames.length !== vals.length)
        wv.chNames = vals.map((_, i) => "ch" + (i+1));
      wv.samples.push({t: now, v: vals, f: null});
    } else {
      const fr = autoChannels(body);
      if (!fr) continue;
      // 命名通道（key=数值）：跨帧型全局系列，每个 key 一条独立泳道——
      // 不管哪个 tag 输出、频率多低都不丢（温度 1Hz 不会被 10Hz 的 wifi 挤掉）
      for (const e of (fr.kv || [])){
        let s = wv.kv[e.name];
        if (!s) s = wv.kv[e.name] = {s: [], at: 0};
        s.s.push({t: now, v: e.val}); s.at = now;
        if (s.s.length > 20000) s.s = s.s.slice(-20000);
      }
      for (const k of Object.keys(wv.kv))
        if (now - wv.kv[k].at > 600000) delete wv.kv[k]; // 10 分钟无更新的 key 退场
      if (!fr.ch.length) continue; // 纯命名行（t=… h=…）：不进帧型统计
      const st = wv.frameStats[fr.frame] = wv.frameStats[fr.frame] || {n: 0, names: null, t: 0};
      st.n++; st.t = now; st.names = fr.ch.map(c => c.name);
      const best = dominantFrame(wv, now);
      if (!best) continue;
      if (best !== (wv.frameStats.__cur || "")){
        // 帧型切换：只换标签，样本带帧型、绘制时按帧过滤——历史不清
        //（多帧型交替的板子——如 ESP-IDF 的 I/E 级别轮换——以前每次切换
        // 都 samples=[]，波形"一切换就重来"就是这个）
        wv.frameStats.__cur = best;
        wv.chNames = wv.frameStats[best].names;
      } else if (wv.frameStats[best].names.length !== wv.chNames.length){
        // 同帧型但通道数变化（行内数字个数漂移）：只更新标签，样本按自身长度画
        wv.chNames = wv.frameStats[best].names;
      }
      wv.samples.push({t: now, v: fr.ch.map(c => c.val), f: best});
    }
  }
  for (const k of Object.keys(wv.frameStats))
    if (k !== "__cur" && now - wv.frameStats[k].t > 60000) delete wv.frameStats[k];
  if (wv.samples.length > WAVE_MAX) wv.samples = wv.samples.slice(-WAVE_MAX);
}
// dominantFrame: 近 5s 行数最多的帧型（抑制偶发行/心跳行）。
function dominantFrame(wv, now){
  let best = null, bestN = 0;
  for (const [k, st] of Object.entries(wv.frameStats)){
    if (k === "__cur" || now - st.t > 5000) continue;
    if (st.n > bestN){ bestN = st.n; best = k; }
  }
  return bestN >= 5 ? best : null;
}
function waveEnd(){ return waveFrozen ? waveFrozenAt : Date.now(); }

// drawScope: 通用示波器渲染 —— 分通道泳道 + 每像素 min/max 包络（保波形不失真）。
// o.mini=true 为多机网格的小图（省时间轴/悬停，只留通道名+当前值）；否则为单机大图
//（时间网格 + 悬停十字线跨泳道读值 + 状态条更新）。画的是该设备自己那份缓冲。
function drawScope(dev, cv, o){
  const wv = wstate(dev);
  const dpr = window.devicePixelRatio || 1;
  const w = cv.clientWidth, h = cv.clientHeight;
  if (!w || !h) return;
  if (cv.width !== Math.round(w*dpr) || cv.height !== Math.round(h*dpr)){
    cv.width = Math.round(w*dpr); cv.height = Math.round(h*dpr);
  }
  const ctx = cv.getContext("2d");
  ctx.setTransform(dpr,0,0,dpr,0,0);
  ctx.clearRect(0,0,w,h);
  let winMs = (parseInt($("waveWin").value,10)||60) * 1000;
  const end = waveEnd();
  if (winMs < 0){ // 「全部」：从最早保留样本起画（历史保留量由 WAVE_MAX 条数封顶）
    const first = wv.samples.length ? wv.samples[0].t : end - 60000;
    winMs = Math.max(15000, end - first);
  }
  const start = end - winMs;
  // 缓冲不做时窗裁剪（切页/换窗后历史都在）；绘制按当前帧型过滤样本
  const curFrame = wv.frameStats.__cur || null;
  const vis = wv.samples.filter(s => s.t >= start && (wv.re ? true : s.f === curFrame));
  // 泳道 = 命名通道（key=数值 全局系列，按最近活跃排序）优先 + 当前帧型位置
  // 通道（tick/v2…）补足。命名通道不依赖帧型——低频测量（温度 1Hz）不会被
  // 高频帧型（wifi 10Hz）挤掉，这正是"其它的波形不显示"的根因。
  const MAXL = o.mini ? 4 : 8;
  const lanes = [];
  if (!wv.re)
    for (const k of Object.keys(wv.kv).sort((a, b) => wv.kv[b].at - wv.kv[a].at))
      if (wv.kv[k].at >= start) // 窗口内没有更新的 key 不占泳道（开机一次性键会把曲线全挤成空白道）
        lanes.push({kind: "kv", name: k});
  for (let i = 0; i < wv.chNames.length; i++)
    lanes.push({kind: "pos", name: wv.chNames[i], i});
  const shown = lanes.slice(0, MAXL);
  const nCh = shown.length;
  const AX = o.mini ? 0 : 20; // 底部时间轴高（小图省略）
  const laneH = nCh ? (h - AX) / nCh : h - AX;

  if (!o.mini){
    // 时间网格（每窗 1/6 一档，与底轴标签对齐）
    ctx.font = "10px Consolas,monospace"; ctx.textBaseline = "top";
    for (let i = 0; i <= 6; i++){
      const x = Math.round(w*i/6) + .5;
      ctx.strokeStyle = "rgba(48,54,61,.5)"; ctx.setLineDash([2,4]);
      ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, h - AX); ctx.stroke();
      ctx.setLineDash([]);
      const lbl = "-" + Math.round(winMs/1000*(6-i)/6) + "s";
      ctx.fillStyle = "#8b949e";
      ctx.fillText(lbl, Math.min(Math.max(x+3, 2), w-28), h - AX + 4);
    }
  }

  const hoverT = (!o.mini && waveHover !== null) ? start + waveHover/w*winMs : null;
  let hoverNear = null; // 悬停：跨泳道最近样本（十字线时间基准，各泳道内再各自找最近）
  shown.forEach((lane, li) => {
    const y0 = li*laneH;
    const color = WAVE_COLORS[li % WAVE_COLORS.length];
    // 本泳道样本序列：命名通道取自己的系列（二分定位窗口起点），位置通道取帧样本第 i 路
    let series;
    if (lane.kind === "kv"){
      const arr = wv.kv[lane.name].s;
      let lo = 0, hi = arr.length;
      while (lo < hi){ const m2 = (lo+hi)>>1; if (arr[m2].t < start) lo = m2+1; else hi = m2; }
      series = arr.slice(lo);
    } else {
      series = [];
      for (const s of vis) if (lane.i < s.v.length) series.push({t: s.t, v: s.v[lane.i]});
    }
    // 泳道分隔线与名称
    ctx.strokeStyle = "rgba(48,54,61,.9)";
    ctx.beginPath(); ctx.moveTo(0, y0+.5); ctx.lineTo(w, y0+.5); ctx.stroke();
    ctx.fillStyle = color; ctx.textBaseline = "top";
    ctx.font = o.mini ? "9px Consolas,monospace" : "10px Consolas,monospace";
    ctx.fillText(lane.name, 6, y0+4);
    // 泳道 min/max（含 8% 余量）
    let mn = Infinity, mx = -Infinity, cur = null;
    for (const e of series){
      if (e.v < mn) mn = e.v; if (e.v > mx) mx = e.v;
      cur = e.v;
    }
    if (!Number.isFinite(mn)){ return; }
    if (mn === mx){ mn -= 1; mx += 1; }
    const pad = (mx-mn)*.08; mn -= pad; mx += pad;
    const yOf = v => y0 + laneH - 4 - (v-mn)/(mx-mn)*(laneH-12);
    // 每像素列 min/max 降采样：包络填充 + 中心线
    const cols = Math.max(1, Math.floor(w));
    const colMin = new Float64Array(cols).fill(Infinity), colMax = new Float64Array(cols).fill(-Infinity), colCnt = new Float64Array(cols);
    for (const e of series){
      const cx = Math.floor((e.t - start)/winMs * cols);
      if (cx < 0 || cx >= cols) continue;
      if (e.v < colMin[cx]) colMin[cx] = e.v;
      if (e.v > colMax[cx]) colMax[cx] = e.v;
      colCnt[cx]++;
    }
    // 包络
    ctx.beginPath();
    let started = false;
    for (let x = 0; x < cols; x++) if (colCnt[x]){
      const y = yOf(colMax[x]);
      started ? ctx.lineTo(x, y) : (ctx.moveTo(x, y), started = true);
    }
    for (let x = cols-1; x >= 0; x--) if (colCnt[x]) ctx.lineTo(x, yOf(colMin[x]));
    ctx.closePath();
    ctx.fillStyle = color + "22"; ctx.fill();
    // 中心线（列均值）
    ctx.beginPath(); started = false;
    for (let x = 0; x < cols; x++) if (colCnt[x]){
      const y = yOf((colMin[x]+colMax[x])/2);
      started ? ctx.lineTo(x, y) : (ctx.moveTo(x, y), started = true);
    }
    ctx.strokeStyle = color; ctx.lineWidth = 1.5;
    ctx.lineJoin = "round"; ctx.lineCap = "round"; ctx.stroke();
    // 悬停：本泳道最近样本（命名与位置通道时间戳不同，各找各的）
    let hNear = null;
    if (hoverT !== null)
      for (const e of series) if (!hNear || Math.abs(e.t-hoverT) < Math.abs(hNear.t-hoverT)) hNear = e;
    if (hNear && (!hoverNear || Math.abs(hNear.t-hoverT) < Math.abs(hoverNear.t-hoverT))) hoverNear = hNear;
    // 读值标注：小图只标当前值；大图标当前值 + 区间 + 悬停读值
    ctx.fillStyle = "#e6edf3"; ctx.textBaseline = "top";
    if (o.mini){
      ctx.fillText(cur === null ? "–" : cur.toFixed(2), Math.min(w-40, 6 + ctx.measureText(lane.name).width + 8), y0+4);
    } else {
      const rt = hNear ? hNear.v.toFixed(2) : (cur === null ? "–" : cur.toFixed(2));
      ctx.fillText(`${rt}  (${mn.toFixed(1)}~${mx.toFixed(1)})`, Math.min(w-150, 6 + ctx.measureText(lane.name).width + 10), y0+4);
      if (hNear){
        const hx = (hNear.t - start)/winMs * w;
        ctx.fillStyle = color;
        ctx.beginPath(); ctx.arc(hx, yOf(hNear.v), 3, 0, 7); ctx.fill();
      }
    }
  });
  if (nCh === 0){
    ctx.fillStyle = "#8b949e";
    ctx.font = o.mini ? "11px 'Segoe UI',sans-serif" : "13px 'Segoe UI',sans-serif";
    ctx.textBaseline = "middle";
    ctx.fillText(wv.re ? t("等待匹配的行…") : t("等待可识别的遥测行（数字或") + " key=" + t("数值 记号）…"), 16, (h-AX)/2);
  }
  // 十字线（大图最上层）+ 状态条
  if (!o.mini){
    if (waveHover !== null && hoverNear){
      ctx.strokeStyle = "rgba(230,237,243,.35)";
      ctx.beginPath(); ctx.moveTo(waveHover+.5, 0); ctx.lineTo(waveHover+.5, h-AX); ctx.stroke();
      ctx.fillStyle = "#e6edf3"; ctx.font = "10px Consolas,monospace"; ctx.textBaseline = "top";
      const dt = (hoverNear.t - end)/1000;
      ctx.fillText((dt >= 0 ? "" : "T-") + Math.abs(dt).toFixed(1) + "s", waveHover+5, h-AX-14);
    }
    const dm = waveBigDev ? devMeta(waveBigDev) : null;
    const absent = dm && !dm.remote && status.devices.length > 0 &&
      !status.devices.some(d => d.name === waveBigDev);
    $("waveDev").textContent = waveBigDev ? waveBigDev + (absent ? " · ⏳ " + t("等待接入") : "") : "";
    const hzWin = vis.filter(s=>s.t >= end-5000).length;
    $("waveMode").textContent = wv.re ? t("自定义") : t("自动");
    $("waveInfo").innerHTML = (wv.re ? t("自定义 ·") + " " : t("自动(") + esc(wv.frameStats.__cur || "…") + ") · ") +
      `${(hzWin/5).toFixed(1)} Hz · ${vis.length} ${t("样本")}` +
      (!wv.re ? (() => { const n = Object.keys(wv.kv).filter(k => wv.kv[k].at >= start).length;
        return n ? " " + t("· 命名通道") + " " + n : ""; })() : "") +
      (waveFrozen ? " " + t("· 已冻结") : "");
  }
}
function drawAll(){
  if (view !== "wave") return;
  if (waveMode === "big"){
    if (waveBigDev) drawScope(waveBigDev, $("waveCv"), {mini:false});
  } else {
    document.querySelectorAll("#waveGrid canvas").forEach(cv => drawScope(cv.dataset.dev, cv, {mini:true}));
  }
}
setInterval(drawAll, 120);
$("waveCv").addEventListener("mousemove", e => {
  const r = e.target.getBoundingClientRect();
  waveHover = e.clientX - r.left;
});
$("waveCv").addEventListener("mouseleave", () => { waveHover = null; });

// —— 高级提取弹窗（作用于一机大图设备）与帮助页接线 ——
$("btnXtr").onclick = $("waveMode").onclick = () => {
  if (!waveBigDev){ toast(t("✗ 先勾选一台设备"), false); return; }
  const wv = wstate(waveBigDev);
  $("xtrRe").value = wv.re ? wv.re.source : "";
  $("xtrModal").classList.remove("hidden");
  xtrTest();
};
$("xtrClose").onclick = () => $("xtrModal").classList.add("hidden");
for (const b of document.querySelectorAll(".tpl"))
  b.onclick = () => { $("xtrRe").value = b.dataset.re; xtrTest(); };
$("xtrRe").oninput = xtrTest;
$("xtrApply").onclick = () => {
  if (!waveBigDev || !applyXtr(waveBigDev, $("xtrRe").value.trim())){ xtrTest(); return; } // 无效正则：试跑区标红，不关窗
  $("xtrModal").classList.add("hidden");
};
$("xtrAuto").onclick = () => { if (waveBigDev) applyXtr(waveBigDev, ""); $("xtrModal").classList.add("hidden"); };
$("waveFreeze").onclick = () => {
  waveFrozen = !waveFrozen;
  if (waveFrozen) waveFrozenAt = Date.now();
  $("waveFreeze").textContent = waveFrozen ? t("恢复") : t("冻结");
  $("waveFreeze").classList.toggle("on", waveFrozen);
};
$("waveClear").onclick = () => {
  if (!waveBigDev) return;
  const wv = wstate(waveBigDev);
  wv.samples = []; wv.tail = ""; wv.frameStats = {}; wv.chNames = []; wv.kv = {};
};
$("btnExportWave").onclick = () => {
  if (!waveBigDev){ toast(t("✗ 先勾选一台设备"), false); return; }
  const wv = wstate(waveBigDev);
  if (!wv.samples.length && !Object.keys(wv.kv).length){ toast(t("✗ 无样本可导出"), false); return; }
  const curFrame = wv.frameStats.__cur || null;
  const rows = wv.samples.filter(s => wv.re ? true : s.f === curFrame);
  let csv = "";
  // 命名通道（每 key 一段，时间戳各自独立）+ 位置通道段
  for (const k of Object.keys(wv.kv).sort((a, b) => wv.kv[b].at - wv.kv[a].at).slice(0, 8))
    csv += `# ${k}\nt_ms,${k}\n` + wv.kv[k].s.map(e => e.t + "," + e.v).join("\n") + "\n\n";
  if (rows.length){
    const head = "t_ms," + (wv.chNames.length ? wv.chNames.join(",") : rows[0].v.map((_,i)=>"ch"+(i+1)).join(","));
    csv += `# ${wv.re ? "custom" : curFrame}\n` + [head, ...rows.map(s => s.t + "," + s.v.join(","))].join("\n");
  }
  if (!csv.trim()){ toast(t("✗ 无样本可导出"), false); return; }
  download(`${waveBigDev}-wave-${stamp()}.csv`, csv, "text/csv");
};
