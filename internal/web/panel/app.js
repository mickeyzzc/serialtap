// serialtap 观测面板 · app：入口模块——视图路由、状态轮询、mesh 轮询、键盘直达与启动。

import { $, t, LANG, applyStaticI18n, keyActivate } from "./core.js";
import { logSel, waveSel, status, setStatus, setDaemonOK, mesh, setMesh, setMeshPending, view, setViewName,
  rate, rateHist, prevSize, SPARK_N, ensureLivePipe, autoAdopt, detailDev } from "./store.js";
import { renderIssues, renderHero, renderGuide, renderMesh, updateKpis } from "./overview.js";
import { renderDevTable, renderDetail } from "./devices.js";
import { renderChips, closeAllMenus } from "./ui.js";
import { syncLogGrid, renderLogs } from "./logs.js";
import { syncWaveGrid, syncWaveDevSel, waveMode } from "./wave.js";
import { syncFmPeers } from "./flash.js";
import { openCfg } from "./cfg.js";
import { isOnboarded, openOnboard } from "./onboard.js";
import "./events.js";
import { renderMeshAdmin, refreshMeshAdmin, initMeshView } from "./mesh.js";
import "./help.js";

applyStaticI18n();
$("btnLang").textContent = LANG === "en" ? t("中文") : "EN";
$("btnLang").onclick = () => { localStorage.setItem("st_lang", LANG === "en" ? "zh" : "en"); location.reload(); };

// —— 视图路由：总览（发现问题）| 设备（管理/调试）| 日志（干活）| 波形（观测）——
const VIEWS = ["overview", "devices", "logs", "wave", "mesh"];
export function setView(v, fromHash){
  if (!VIEWS.includes(v)) v = "overview";
  setViewName(v);
  if (!fromHash && location.hash !== "#" + v) history.replaceState(null, "", "#" + v);
  for (const b of document.querySelectorAll("#views .nv")) b.classList.toggle("on", b.dataset.v === v);
  for (const s of VIEWS) $("view-" + s).classList.toggle("hidden", s !== v);
  if (v === "logs"){ syncLogGrid(); renderLogs(); }
  if (v === "wave"){ syncWaveGrid(); }
  if (v === "mesh"){ refreshMeshAdmin(); }
  if (v === "devices"){ renderDevTable(); }
  if (v === "overview"){ renderIssues(); renderHero(); renderGuide(); }
}
window.addEventListener("hashchange", () => setView(location.hash.slice(1) || "overview", true));
for (const b of document.querySelectorAll("#views .nv")){
  b.onclick = () => setView(b.dataset.v, false);
  keyActivate(b, "tab");
}
// 跳到日志页单看某台（设备表 / mesh 行 / 问题动作）——独看式：清掉其它勾选。
export function gotoLogsKeys(keys){
  logSel.clear();
  for (const k of keys) logSel.add(k);
  localStorage.setItem("st_logsel", JSON.stringify([...logSel]));
  renderChips("logChips", logSel, "st_logsel");
  setView("logs");
}
export function gotoLogs(k){ gotoLogsKeys([k]); }

export function pollStatus(){
  fetch("/api/status").then(r => r.json()).then(s => {
    setDaemonOK(true);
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
    renderChips("logChips", logSel, "st_logsel");
    renderChips("waveChips", waveSel, "st_wavesel");
    syncWaveDevSel();
    renderIssues(); renderHero(); renderGuide(); updateKpis();
    if (view === "devices") renderDevTable();
    if (detailDev) renderDetail();
    if (view === "logs"){ syncLogGrid(); renderLogs(); }
    if (view === "wave") syncWaveGrid();
  }).catch(() => {
    setDaemonOK(false);
    $("conn").textContent = t("○ 守护进程不可达");
    $("conn").classList.add("bad"); document.querySelector("header").classList.add("warn");
    renderIssues(); renderHero();
  });
}
setInterval(pollStatus, 1000); pollStatus();

export function pollMesh(){
  fetch("/api/mesh/status").then(r => r.json()).then(m => {
    setMesh(m && m.enabled ? m : {enabled: false, peers: []});
    ensureLivePipe();   // 本机+远程设备同一管道，peer 增减触发重连
    renderMesh();
    autoAdopt();
    renderChips("logChips", logSel, "st_logsel");
    renderChips("waveChips", waveSel, "st_wavesel");
    syncWaveDevSel();
    updateKpis();
    syncFmPeers();      // 刷机弹窗目标节点下拉
    if (view === "mesh") refreshMeshAdmin();
    if (view === "devices") renderDevTable();
    if (detailDev) renderDetail();
    if (view === "logs"){ syncLogGrid(); renderLogs(); }  // 远程设备上线立刻进工作台
    if (view === "wave") syncWaveGrid();
    renderIssues();
  }).catch(() => {});
  fetch("/api/cmd", {method: "POST", headers: {"Content-Type": "application/json"},
    body: JSON.stringify({cmd: "mesh-pair", pattern: "", action: ""})}
  ).then(r => r.json()).then(j => {
    setMeshPending((j.ok && j.peers || []).filter(p => p.state === "pending"));
    renderMesh();
  }).catch(() => {});
}
setInterval(pollMesh, 6000); pollMesh();
initMeshView();

// —— 键盘直达：1..4 切视图、/ 聚焦日志搜索、c 配置速览、F 大图冻结、Esc 关弹窗/菜单 ——
// 输入态（input/select/textarea）与弹窗打开时不抢键。
const MODAL_CLOSE = [["flashModal", "fmClose"], ["xtrModal", "xtrClose"], ["helpModal", "helpClose"],
  ["cfgModal", "cfgClose"], ["onboardModal", "obClose"]];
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
  if (e.key === "1") setView("overview");
  else if (e.key === "2") setView("devices");
  else if (e.key === "3") setView("logs");
  else if (e.key === "4") setView("wave");
  else if (e.key === "5") setView("mesh");
  else if (e.key === "/"){ e.preventDefault(); setView("logs"); $("logSearch").focus(); $("logSearch").select(); }
  else if (e.key === "c" || e.key === "C") openCfg();
  else if (e.key === "f" || e.key === "F"){ if (view === "wave" && waveMode === "big") $("waveFreeze").onclick(); }
});

// —— 启动：hash 直达 > 总览（先发现问题）；首次使用自动弹引导 ——
setView(VIEWS.includes(location.hash.slice(1)) ? location.hash.slice(1) : "overview", false);
if (!isOnboarded()) setTimeout(openOnboard, 700);
