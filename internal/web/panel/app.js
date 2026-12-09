// serialtap 观测面板 · app：入口模块——视图路由、状态轮询、mesh 轮询、键盘直达与启动。

import { $, t, LANG, applyStaticI18n, keyActivate } from "./core.js";
import { logSel, status, setStatus, mesh, setMesh, meshPending, setMeshPending, view, setViewName, rate, rateHist, prevSize, SPARK_N, ensureLivePipe, autoAdopt } from "./store.js";
import { renderCards, updateKpis, renderMesh } from "./dash.js";
import { renderChips } from "./ui.js";
import { closeAllMenus } from "./ui.js";
import { syncLogGrid, renderLogs } from "./logs.js";
import { syncWaveGrid, syncWaveDevSel } from "./wave.js";
import { waveSel } from "./store.js";
import { waveMode } from "./wave.js";
import { syncFmPeers } from "./flash.js";
import { openCfg } from "./cfg.js";

applyStaticI18n();
$("btnLang").textContent = LANG === "en" ? t("中文") : "EN";
$("btnLang").onclick = () => { localStorage.setItem("st_lang", LANG === "en" ? "zh" : "en"); location.reload(); };

// —— 视图路由：logs（首页工作台）| wave | dash（总览参考页）——
// 实干工具打开就落在干活的多机日志页；仪表盘按需去看。hash 可直达。
const VIEWS = ["logs", "wave", "dash"];
export function setView(v, fromHash){
  if (!VIEWS.includes(v)) v = "logs";
  setViewName(v);
  if (!fromHash && location.hash !== "#" + v) history.replaceState(null, "", "#" + v);
  for (const b of document.querySelectorAll("#views .nv")) b.classList.toggle("on", b.dataset.v === v);
  for (const s of VIEWS) $("view-" + s).classList.toggle("hidden", s !== v);
  if (v === "logs"){ syncLogGrid(); renderLogs(); }
  if (v === "wave"){ syncWaveGrid(); }
}
window.addEventListener("hashchange", () => setView(location.hash.slice(1) || "dash", true));
for (const b of document.querySelectorAll("#views .nv")){
  b.onclick = () => setView(b.dataset.v, false);
  keyActivate(b, "tab");
}
// 跳到日志页单看某台（设备卡 / mesh 行 / KPI 异常块点击）——独看式：清掉其它勾选，
// 「全选」按钮一键恢复
export function gotoLogsKeys(keys){
  logSel.clear();
  for (const k of keys) logSel.add(k);
  localStorage.setItem("st_logsel", JSON.stringify([...logSel]));
  renderChips("logChips", logSel, "st_logsel");
  setView("logs");
}
export function gotoLogs(k){ gotoLogsKeys([k]); }

export function pollStatus(){
  fetch("/api/status").then(r=>r.json()).then(s=>{
    $("conn").textContent = t("● 已连接");
    $("conn").classList.remove("bad"); document.querySelector("header").classList.remove("warn");
    // 面板自愈：守护已换装新面板而本页还是旧 JS 时自动刷新（只对带指纹的
    // 页面生效——本版起的页面都有 meta；无 meta 的更旧页面不动，不会循环）
    const meta = document.querySelector('meta[name="panel-rev"]');
    if (s.panel_rev && meta && meta.content !== s.panel_rev) location.reload();
    setStatus(s); $("root").textContent = s.root;
    for (const d of s.devices){
      const r = prevSize[d.name] !== undefined && prevSize[d.name] <= d.serial_size
        ? d.serial_size - prevSize[d.name] : rate[d.name];
      rate[d.name] = r === undefined ? 0 : r;
      prevSize[d.name] = d.serial_size;
      const h = rateHist[d.name] = rateHist[d.name] || [];
      h.push(rate[d.name]); if (h.length > SPARK_N) h.shift();
    }
    ensureLivePipe();
    autoAdopt();
    renderCards();
    renderChips("logChips", logSel, "st_logsel");
    renderChips("waveChips", waveSel, "st_wavesel");
    syncWaveDevSel();
    updateKpis();
    if (view === "logs"){ syncLogGrid(); renderLogs(); }
    if (view === "wave") syncWaveGrid();
  }).catch(()=>{ $("conn").textContent = t("○ 守护进程不可达");
    $("conn").classList.add("bad"); document.querySelector("header").classList.add("warn"); });
}
setInterval(pollStatus, 1000); pollStatus();
export function pollMesh(){
  fetch("/api/mesh/status").then(r=>r.json()).then(m=>{
    setMesh(m && m.enabled ? m : {enabled:false, peers:[]});
    ensureLivePipe();   // 本机+远程设备同一管道，peer 增减触发重连
    renderMesh();
    autoAdopt();
    renderChips("logChips", logSel, "st_logsel");
    renderChips("waveChips", waveSel, "st_wavesel");
    syncWaveDevSel();
    updateKpis();
    syncFmPeers();  // 刷机弹窗目标节点下拉
    if (view === "logs"){ syncLogGrid(); renderLogs(); }  // 远程设备上线立刻进工作台，不等下轮 status 轮询
    if (view === "wave") syncWaveGrid();
  }).catch(()=>{});
  fetch("/api/cmd", {method:"POST", headers:{"Content-Type":"application/json"},
    body: JSON.stringify({cmd:"mesh-pair", pattern:"", action:""})}
  ).then(r=>r.json()).then(j=>{
    setMeshPending((j.ok && j.peers || []).filter(p=>p.state==="pending"));
    renderMesh();
  }).catch(()=>{});
}
setInterval(pollMesh, 6000); pollMesh();

$("btnHelp").onclick = () => $("helpModal").classList.remove("hidden");
$("helpClose").onclick = () => $("helpModal").classList.add("hidden");

// —— 键盘直达：1/2/3 切视图、/ 聚焦日志搜索、c 配置速览、F 大图冻结、Esc 关弹窗/菜单 ——
// 实干工具的手不离键盘路径；输入态（input/select/textarea）与弹窗打开时不抢键。
const MODAL_CLOSE = [["flashModal", "fmClose"], ["xtrModal", "xtrClose"], ["devModal", "dmClose"], ["helpModal", "helpClose"], ["cfgModal", "cfgClose"]];
document.addEventListener("keydown", e => {
  const tag = (e.target.tagName || "").toLowerCase();
  const typing = tag === "input" || tag === "select" || tag === "textarea" || e.target.isContentEditable;
  if (e.key === "Escape"){
    if (typing){ e.target.blur(); return; }
    closeAllMenus();
    for (const [mid, bid] of MODAL_CLOSE)
      if (!$(mid).classList.contains("hidden")){ $(bid).onclick(); return; }
    return;
  }
  if (typing || e.ctrlKey || e.metaKey || e.altKey) return;
  if (MODAL_CLOSE.some(([mid]) => !$(mid).classList.contains("hidden"))) return; // 弹窗内不切视图
  if (e.key === "1") setView("logs");
  else if (e.key === "2") setView("wave");
  else if (e.key === "3") setView("dash");
  else if (e.key === "/"){ e.preventDefault(); setView("logs"); $("logSearch").focus(); $("logSearch").select(); }
  else if (e.key === "c" || e.key === "C") openCfg();
  else if (e.key === "f" || e.key === "F"){ if (view === "wave" && waveMode === "big") $("waveFreeze").onclick(); }
});

// —— 启动：hash 直达 > 日志工作台（首页）——
setView(VIEWS.includes(location.hash.slice(1)) ? location.hash.slice(1) : "logs", false);
