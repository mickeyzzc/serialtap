// serialtap 观测面板 · logs：日志工作台（多机并排/合并、搜索高亮、布局与导出）。

import { $, esc, t, HIT, devColor, isRemoteDev, stamp, download, keyActivate } from "./core.js";
import { logs, merge, logSel, waveSel, rate, view, devMeta, allDevKeys } from "./store.js";
import { cmd, toast, renderChips } from "./ui.js";
import { openFlash } from "./flash.js";
import { gotoLogs, setView } from "./app.js";
import { syncWaveGrid, setWaveMode, setWaveBigDev } from "./wave.js";

// ═══════════ 日志视图：多机并排 / 合并 ═══════════
let logGridSig = "", logRenderTimer = null;
function selLogKeys(){ return allDevKeys().filter(k => logSel.has(k)); }
export function syncLogGrid(){
  if (view !== "logs") return;
  const row = $("logGrid"), keys = selLogKeys();
  const merge = logLayoutMode === "merge";
  row.classList.toggle("hidden", merge);
  $("logMerge").classList.toggle("hidden", !merge);
  row.classList.toggle("solo", !merge && keys.length === 1);
  const sig = keys.join("|") + "#" + merge;
  updateLogInfo(keys, merge);
  if (sig === logGridSig) return;
  logGridSig = sig;
  if (merge || !keys.length){
    row.innerHTML = !keys.length ? '<div class="dim" style="padding:10px">' + t("勾选上方设备开始同时查看日志（点设备卡可直达单台）") + '</div>' : "";
    return;
  }
  row.innerHTML = "";
  for (const k of keys){
    const m = devMeta(k);
    const el = document.createElement("div");
    el.className = "lpane";
    // 头部单行：色点 + 名（点击=只看这台）+ tty/peer + 状态 + 速率 + 常用动作；
    // 刷机/波形用文字按钮（比单字清楚），暂停/重连/关闭用紧凑图标
    el.innerHTML = `<div class="lhd">` +
      `<i class="stdot" style="background:${devColor(k)}"></i>` +
      `<b style="color:${devColor(k)}" title="${t("只看这台（其余取消勾选）")} · ${esc(m.remote ? m.peer : m.tty)}">${esc(m.name)}</b>` +
      (m.remote ? `<span class="ltty">⌗ ${esc(m.peer)}</span>` : `<span class="ltty">${esc(m.tty)}</span>`) +
      `<span class="chip lstate"></span>` +
      `<span class="dim lrate num" style="font-size:11px"></span>` +
      `<span class="lacts2">` +
      `<button class="iconbtn la-toggle" title="${t("暂停/恢复采集")}"></button>` +
      `<button class="iconbtn la-reo" title="${t("串口层软重连：立即关口→重开")}">⟳</button>` +
      `<button class="sbtn la-flash" title="${t("上传镜像刷机")}">${t("刷机")}</button>` +
      `<button class="sbtn lwave" title="${t("切到波形页单看这台")}">${t("波形")}</button>` +
      `<button class="iconbtn lx" title="${t("取消勾选，关掉这个窗格")}">✕</button></span></div><pre></pre>`;
    const anchor = "^" + m.name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$";
    const peerArg = m.remote ? {peer: m.peer} : undefined;
    el.querySelector(".lhd b").onclick = () => gotoLogs(k);
    el.querySelector(".la-toggle").onclick = () => cmd(
      devMeta(k).state === "collecting" ? "pause" : "resume", anchor, "", peerArg);
    el.querySelector(".la-reo").onclick = () => cmd("reopen", anchor, "", peerArg);
    el.querySelector(".la-flash").onclick = () => openFlash(m.name, m.remote ? m.peer : "");
    el.querySelector(".lwave").onclick = () => {
      waveSel.add(k); localStorage.setItem("st_wavesel", JSON.stringify([...waveSel]));
      setWaveBigDev(k); setWaveMode("big"); setView("wave");
    };
    el.querySelector(".lx").onclick = () => {
      logSel.delete(k);
      localStorage.setItem("st_logsel", JSON.stringify([...logSel]));
      renderChips("logChips", logSel, "st_logsel");
      syncLogGrid(); renderLogs();
    };
    row.appendChild(el);
  }
  renderLogs();
}
function updateLogInfo(keys, merge){
  $("logInfo").textContent = keys.length ?
    `${keys.length} ${t("台 ·")} ${merge ? t("合并") : t("并排")}${keys.some(isRemoteDev) ? " " + t("· 含远程") : ""}` : "";
}
export function scheduleLogRender(){
  if (logRenderTimer) return;
  logRenderTimer = setTimeout(() => { logRenderTimer = null; renderLogs(); }, 150);
}
export function renderLogs(){
  if (view !== "logs") return;
  if (logLayoutMode === "merge") renderMerge(); else renderGrid();
}
function logMatcher(){
  const q = $("logSearch").value.trim();
  if (!q) return null;
  // /g 必须加：高亮循环靠 lastIndex 前进，非全局 exec 永远返回首个匹配 → 死循环冻页
  try { const re = new RegExp(q, "gi");
    return {re, test: l => { re.lastIndex = 0; return re.test(l); }}; }
  catch { const s = q.toLowerCase(); return {re: null, test: l => l.toLowerCase().includes(s), lit: q}; }
}
// hlLine: 单行 → 高亮 HTML（正则 <mark> / 子串 <mark>；无匹配原样转义）。
function hlLine(l, matcher){
  if (!l) return "";
  if (!matcher) return esc(l);
  if (!matcher.test(l)) return esc(l);
  if (matcher.re){
    let out = "", last = 0, m, hits = 0; matcher.re.lastIndex = 0;
    while ((m = matcher.re.exec(l)) && hits < 200){
      out += esc(l.slice(last, m.index)) + "<mark>" + esc(m[0]) + "</mark>";
      last = m.index + m[0].length;
      hits++;
      if (!m[0].length) matcher.re.lastIndex++;
    }
    return out + esc(l.slice(last));
  }
  const i = l.toLowerCase().indexOf(matcher.lit.toLowerCase());
  if (i < 0) return esc(l);
  return esc(l.slice(0,i)) + "<mark>" + esc(l.slice(i, i+matcher.lit.length)) + "</mark>" + esc(l.slice(i+matcher.lit.length));
}
function hitLine(l, html){ return HIT.test(l) ? `<span class="hit">${html}</span>` : html; }

function renderGrid(){
  const row = $("logGrid"), keys = selLogKeys();
  const matcher = logMatcher();
  const N = parseInt($("logLines").value, 10) || 200;
  const auto = $("autoscroll").checked;
  let shown = 0, total = 0;
  keys.forEach((k, i) => {
    const pane = row.children[i];
    if (!pane) return;
    const pre = pane.querySelector("pre");
    const m = devMeta(k);
    const st = pane.querySelector(".lstate");
    st.textContent = m.state || "—";
    st.className = "chip lstate " + (m.state || "");
    pane.querySelector(".lrate").textContent = m.remote ? "" : (rate[k] || 0) + " B/s";
    const tog = pane.querySelector(".la-toggle");
    tog.textContent = m.state === "collecting" ? "⏸" : "▶";
    tog.title = m.state === "collecting" ? t("暂停采集") : t("恢复采集");
    let lines = (logs[k + "/serial"] || "").split("\n");
    if (lines.length && lines[lines.length-1] === "") lines.pop();
    total += lines.length;
    if (matcher){
      lines = lines.filter(l => !l || matcher.test(l));
      shown += lines.filter(l => l && matcher.test(l)).length;
    }
    const tail = lines.slice(-N);
    const stick = auto && pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
    pre.innerHTML = tail.map(l => hitLine(l, hlLine(l, matcher))).join("\n");
    if (stick || auto) pre.scrollTop = pre.scrollHeight;
  });
  $("logCount").textContent = matcher ? `${shown}/${total} ${t("行")}` : "";
}
function renderMerge(){
  const el = $("logMerge"), keys = selLogKeys();
  const matcher = logMatcher();
  const N = parseInt($("logLines").value, 10) || 200;
  // 按台配额：每台保底 N/台数（至少 20 行）的最近日志再全局按时间归位——
  // 高产设备刷屏会把安静设备完全挤出去，合并流就失去了"同时看"的意义
  const per = Math.max(20, Math.ceil(N / Math.max(1, keys.length)));
  const byDev = {};
  for (const e of merge.q)
    if (logSel.has(e.d) && (!matcher || !e.l || matcher.test(e.l)))
      (byDev[e.d] = byDev[e.d] || []).push(e);
  const quota = [];
  for (const k of keys) quota.push(...(byDev[k] || []).slice(-per));
  const tail = quota.sort((a, b) => (a.t ?? a.seq) - (b.t ?? b.seq)).slice(-N);
  const stick = $("autoscroll").checked &&
    el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  el.innerHTML = tail.map(e => {
    const tag = `<span class="devtag" style="color:${devColor(e.d)}">${esc(isRemoteDev(e.d) ? "⌗" + e.d : e.d)}</span>`;
    return `<div class="mline">${tag} ${hitLine(e.l, hlLine(e.l, matcher))}</div>`;
  }).join("");
  $("logCount").textContent = matcher ? `${quota.length} ${t("行（每台")} ≤${per}）` : "";
  if (stick) el.scrollTop = el.scrollHeight;
}
$("logSearch").oninput = () => renderLogs();
// 布局/行数/时间窗持久化（重启浏览器后保持上次习惯）；布局用分段控件
let logLayoutMode = localStorage.getItem("st_loglayout") === "merge" ? "merge" : "grid";
function syncLogLayoutSeg(){
  for (const b of document.querySelectorAll("#logLayoutSeg .nv"))
    b.classList.toggle("on", b.dataset.l === logLayoutMode);
}
for (const b of document.querySelectorAll("#logLayoutSeg .nv")){
  keyActivate(b, "tab");
  b.onclick = () => {
    logLayoutMode = b.dataset.l;
    localStorage.setItem("st_loglayout", logLayoutMode);
    syncLogLayoutSeg();
    logGridSig = ""; syncLogGrid(); renderLogs();
  };
}
syncLogLayoutSeg();
$("logLines").value = localStorage.getItem("st_loglines") || "200";
$("logLines").onchange = () => { localStorage.setItem("st_loglines", $("logLines").value); renderLogs(); };
// 全选/清空：多选的最短路径
function setSel(sel, keys, storeKey, cid){
  sel.clear();
  for (const k of keys) sel.add(k);
  localStorage.setItem(storeKey, JSON.stringify([...sel]));
  renderChips(cid, sel, storeKey);
}
$("logAll").onclick = () => { setSel(logSel, allDevKeys(), "st_logsel", "logChips"); syncLogGrid(); renderLogs(); };
$("logNone").onclick = () => { setSel(logSel, [], "st_logsel", "logChips"); syncLogGrid(); renderLogs(); };
$("waveAll").onclick = () => { setSel(waveSel, allDevKeys(), "st_wavesel", "waveChips"); syncWaveGrid(); };
$("waveNone").onclick = () => { setSel(waveSel, [], "st_wavesel", "waveChips"); syncWaveGrid(); };
$("btnClear").onclick = () => {
  for (const k of selLogKeys()) logs[k + "/serial"] = "";
  merge.q = merge.q.filter(e => !logSel.has(e.d));
  renderLogs();
};
$("btnExportLog").onclick = () => {
  const keys = selLogKeys();
  if (!keys.length){ toast(t("✗ 未选择设备"), false); return; }
  const matcher = logMatcher();
  let out = "";
  if (logLayoutMode === "merge"){
    for (const e of merge.q)
      if (logSel.has(e.d) && (!matcher || !e.l || matcher.test(e.l))) out += `[${e.d}] ${e.l}\n`;
  } else {
    for (const k of keys){
      let lines = (logs[k + "/serial"] || "").split("\n");
      if (matcher) lines = lines.filter(l => !l || matcher.test(l));
      out += `===== ${k} =====\n` + lines.join("\n") + "\n";
    }
  }
  if (!out.trim()){ toast(t("✗ 缓冲为空"), false); return; }
  download(`serialtap-logs-${stamp()}.log`, out);
};
