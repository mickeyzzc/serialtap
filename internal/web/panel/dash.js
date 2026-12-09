let meshSig = "";
// serialtap 观测面板 · dash：仪表盘视图（设备卡、KPI、mesh 拓扑、迷你图）。

import { $, esc, t, fmtKB, fmtAgo, keyActivate } from "./core.js";
import { status, mesh, meshPending, cfgInfo, rate, rateHist, evStats, waveSel, devMeta, allDevKeys } from "./store.js";
import { setView, gotoLogs, gotoLogsKeys, pollMesh } from "./app.js";
import { view } from "./store.js";
import { cmd, closeAllMenus, toggleMenu, renderChips } from "./ui.js";
import { syncWaveGrid, setWaveMode, setWaveBigDev } from "./wave.js";
import { openFlash } from "./flash.js";
import { openDevModal } from "./devmodal.js";
import { identLine } from "./devmodal.js";

export function renderMesh(){
  const panel = $("meshPanel"), row = $("meshRow");
  panel.style.display = mesh.enabled ? "" : "none";
  if (!mesh.enabled) return;
  // 本机节点进 mesh 拓扑（顶部固定行）：设备增减/状态变化也要触发重渲染
  const selfMesh = (cfgInfo && cfgInfo.mesh && cfgInfo.mesh.enabled) ? cfgInfo.mesh : null;
  const sig = JSON.stringify(mesh.peers.map(p=>[p.id,p.name,p.state,p.latency_ms,(p.devices||[]).map(d=>[d.name,d.state])])) +
    "#" + (selfMesh ? status.devices.map(d=>[d.name,d.state]).join(",") : "");
  if (sig === meshSig) return;
  meshSig = sig;
  row.innerHTML = "";
  if (!mesh.peers.length && !selfMesh){
    row.innerHTML = '<div class="dim" style="padding:6px 0">' + t("暂无") + ' peer ' + t("—— 其它") + ' PC ' + t("配同一") + ' mesh_key ' + t("并") + ' mesh_enabled=true ' + t("后自动出现（") + 'UDP ' + t("广播被隔离时配") + ' mesh_peers ' + t("静态种子）") + '</div>';
    $("meshSum").textContent = t("同密钥") + " LAN " + t("节点");
    return;
  }
  const online = mesh.peers.filter(p=>p.state==="online").length;
  $("meshSum").textContent = (selfMesh ? t("本机") + " + " : "") +
    `${mesh.peers.length} ${t("节点 ·")} ${online} ${t("在线")}` +
    (meshPending.length ? ` · ${meshPending.length} ${t("待授权")}` : "");
  if (meshPending.length){
    const banner = document.createElement("div");
    banner.className = "cmp-dev";
    banner.innerHTML = `<div class="hd2"><b>${t("待授权配对")}</b><span class="dim">${t("同密钥节点请求链接（批准后放行全部操作）")}</span></div>` +
      meshPending.map(p=>`
      <div class="mdev" data-pid="${esc(p.id)}">
        <b class="mname">${esc(p.name)||"?"}</b>
        <span class="dim">${esc(p.id)} · @${esc(p.addr)}</span>
        <span class="macts">
          <button data-a="ok">${t("✓ 批准")}</button>
          <button data-a="no" class="danger">${t("✗ 拒绝")}</button>
        </span>
      </div>`).join("");
    banner.querySelectorAll(".mdev").forEach(dv=>{
      const pid = dv.dataset.pid;
      dv.querySelector('[data-a="ok"]').onclick = ()=>{ cmd("mesh-approve", pid); setTimeout(pollMesh, 400); };
      dv.querySelector('[data-a="no"]').onclick = ()=>{ cmd("mesh-revoke", pid); setTimeout(pollMesh, 400); };
    });
    row.appendChild(banner);
  }
  // meshDevRow: 本机与远程设备共用一套行模板/按钮（本地命令不带 peer 转发）
  function meshDevRow(d, pn){
    const key = pn ? pn + "/" + d.name : d.name;
    const el = document.createElement("div");
    el.className = "mdev";
    el.dataset.key = key;
    el.dataset.state = d.state || "";
    el.innerHTML =
      `<b class="mname" title="${t("日志页只看这台")}">${esc(d.name)}</b>` +
      `<span class="chip ${esc(d.state || "")}">${esc(d.state || "—")}</span>` +
      `<span class="mtty">${esc(d.tty)}</span>` +
      `<span class="mident">${esc(identLine(d.info))}</span>` +
      `<span class="macts">` +
      `<button class="sbtn m-log">${t("日志")}</button>` +
      `<button class="iconbtn m-toggle" title="${t("暂停/恢复采集")}"></button>` +
      `<button class="iconbtn m-reo" title="${t("串口层软重连：立即关口→重开")}">⟳</button>` +
      `<button class="sbtn m-flash" title="${pn ? t("上传镜像刷机（镜像经加密信道推送到该节点）") : t("上传镜像刷机")}">${t("刷机")}</button>` +
      `</span>`;
    const anchor = "^" + d.name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$";
    const peerArg = pn ? {peer: pn} : undefined;
    el.querySelector(".mname").onclick = () => gotoLogs(key);
    keyActivate(el.querySelector(".mname"));
    el.querySelector(".m-log").onclick = () => gotoLogs(key);
    const tog = el.querySelector(".m-toggle");
    tog.textContent = d.state === "collecting" ? "⏸" : "▶";
    tog.onclick = () => cmd(d.state === "collecting" ? "pause" : "resume", anchor, "", peerArg);
    el.querySelector(".m-reo").onclick = () => cmd("reopen", anchor, "", peerArg);
    el.querySelector(".m-flash").onclick = () => openFlash(d.name, pn);
    return el;
  }
  // —— 本机节点（拓扑第一行：面板所在这台也是 mesh 的一员）——
  if (selfMesh){
    const el = document.createElement("div");
    el.className = "cmp-dev";
    const accessTxt = selfMesh.access === "ro" ? t("只读 ro") : t("读写 rw");
    el.innerHTML = `<div class="hd2"><b>${esc(selfMesh.name || t("本机"))}</b>` +
      `<span class="chip collecting">${t("本机")}</span>` +
      `<span class="dim">${t("端口 mesh_port")} ${esc(selfMesh.port)}</span>` +
      `<span class="dim" style="margin-left:auto">${accessTxt}</span></div>` +
      (status.devices.length ? "" : '<div class="dim" style="padding:8px 10px">' + t("（无设备接入）") + '</div>');
    for (const d of status.devices) el.appendChild(meshDevRow(d, ""));
    row.appendChild(el);
  }
  for (const p of mesh.peers){
    const el = document.createElement("div");
    el.className = "cmp-dev";
    const roBadge = p.access === "ro"
      ? `<span class="chip" style="color:var(--amber);border-color:var(--amber)" title="${t("该节点以只读模式接入：状态/日志/身份可读，暂停/刷机/重置/隧道等写操作会被拒绝")}">🔒 ${t("只读")}</span>` : "";
    el.innerHTML = `<div class="hd2"><b>${esc(p.name)}</b><span class="dim">${esc(p.id)} · ${esc(p.addr)}</span>` +
      roBadge +
      `<span class="chip ${p.state === "online" ? "collecting" : "paused"}">${esc(p.state)}</span>` +
      `<span class="dim num" style="margin-left:auto">${p.state === "online" ? p.latency_ms + "ms" : ""}</span></div>` +
      (!(p.devices || []).length ? '<div class="dim" style="padding:8px 10px">' + t("（无设备接入）") + '</div>' : "") +
      (p.err ? `<div class="dim" style="padding:2px 10px 8px">⚠ ${esc(p.err)}</div>` : "");
    for (const d of (p.devices || [])) el.appendChild(meshDevRow(d, p.name));
    row.appendChild(el);
  }
}
// devSig: 卡片结构签名（影响 DOM 结构/按钮文案的字段）。易变的速率/大小
// 不参与签名 —— 就地更新，不触发重建。
function devSig(){
  return JSON.stringify(status.devices.map(d=>[d.name,d.tty,d.key,d.state,d.proxy,d.proxy_endpoint]));
}

export function renderCards(){
  const c = $("cards");
  if (!status.devices.length){
    if (c.innerHTML.indexOf("nodata") < 0) c.innerHTML = '<div id="nodata">' + t("暂无设备接入") + '</div>';
    return;
  }
  const sig = devSig();
  if (sig === cardSig){ updateVolatile(); return; }
  cardSig = sig;
  c.innerHTML = "";
  for (const d of status.devices){
    const el = document.createElement("div");
    el.className = "card";
    el.dataset.dev = d.name;
    el.title = t("点击卡片") + " = " + t("日志页只看这台");
    // 常用操作直接外显（暂停/日志/刷机），诊断与危险操作收进「更多」菜单，
    // 卡片信息密度不因子弹堆叠失控
    el.innerHTML = `
      <div class="top">
        <span class="name">${esc(d.name)}</span>
        <span class="chip ${esc(d.state)}">${esc(d.state)}</span>
        ${d.proxy ? `<span class="badge">proxy ${esc(d.proxy)}</span>` : ""}
        <span class="tgap"></span>
        <span class="v-rate num"></span>
      </div>
      <div class="tty">${esc(d.tty)} · key=${esc(d.key)}</div>
      <div class="ident" title="${t("点击查看设备身份详情")}">${esc(identLine(d.info))}</div>
      <div class="meta">
        <span>${t("全量")} <b class="v-ssz"></b></span>
        <span>${t("事件")} <b class="v-esz"></b></span>
        <span title="${t("设备目录全部日志（含轮转历史，受保留期约束）")}">${t("留存")} <b class="v-total"></b></span>
        <span class="h-silent"><span class="dim">${t("静默")}</span> <b>—</b></span>
        <span class="h-reopen"><span class="dim">${t("重开")}</span> <b>0</b></span>
      </div>
      <canvas class="spark" width="240" height="52"></canvas>
      <div class="acts">
        <button class="btn sm a-toggle">${d.state === "collecting" ? t("⏸ 暂停") : t("▶ 恢复")}</button>
        <button class="btn sm a-logs">${t("日志")}</button>
        <button class="btn sm a-flash">${t("刷机…")}</button>
        <button class="btn sm ghost a-more">${t("更多")} ▾</button>
        <span class="menu hidden">
          <button class="mi a-proxy">${d.proxy ? t("停代理") : t("开代理")}</button>
          <button class="mi a-rel" title="${t("临时让出串口 5 分钟（外部工具可用）")}">${t("让口 5 分钟")}</button>
          <button class="mi a-reo" title="${t("串口层软重连：立即关口→重开（透传会话会断开重连）")}">${t("软重连")}</button>
          <button class="mi a-wave">${t("看波形")}</button>
          <button class="mi a-ident">${t("设备身份…")}</button>
          <div class="msep"></div>
          <button class="mi danger a-rst" title="USB ${t("层重枚举设备节点（需管理员，非提权守护会弹")} UAC）">USB ${t("重置…")}</button>
        </span>
      </div>`;
    const anchor = "^" + d.name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$";
    // 整卡可点跳日志页（操作按钮阻止冒泡，避免按"暂停"顺带换页）
    el.onclick = () => gotoLogs(d.name);
    el.querySelector(".ident").onclick = e => { e.stopPropagation(); openDevModal(d.name); };
    keyActivate(el.querySelector(".ident"));
    el.querySelector(".a-toggle").onclick = e => { e.stopPropagation(); cmd(
      d.state === "collecting" ? "pause" : "resume", anchor); };
    el.querySelector(".a-logs").onclick = e => { e.stopPropagation(); gotoLogs(d.name); };
    el.querySelector(".a-flash").onclick = e => { e.stopPropagation(); openFlash(d.name); };
    el.querySelector(".a-more").onclick = e => { e.stopPropagation(); toggleMenu(el.querySelector(".menu")); };
    const menu = el.querySelector(".menu");
    menu.onclick = e => e.stopPropagation();
    menu.querySelector(".a-proxy").onclick = () => { closeAllMenus();
      d.proxy ? cmd("proxy", anchor, "stop") : cmd("proxy", d.key); };
    menu.querySelector(".a-rel").onclick = () => { closeAllMenus(); cmd("release", anchor, "", {for_ms: 300000}); };
    menu.querySelector(".a-reo").onclick = () => { closeAllMenus(); cmd("reopen", anchor); };
    menu.querySelector(".a-wave").onclick = () => { closeAllMenus();
      waveSel.add(d.name); localStorage.setItem("st_wavesel", JSON.stringify([...waveSel]));
      renderChips("waveChips", waveSel, "st_wavesel");
      setWaveBigDev(d.name); setWaveMode("big"); setView("wave"); };
    menu.querySelector(".a-ident").onclick = () => { closeAllMenus(); openDevModal(d.name); };
    menu.querySelector(".a-rst").onclick = () => { closeAllMenus();
      if (confirm("USB " + t("重置") + " " + d.name + "？\n" + t("重枚举设备节点（守护进程未提权时会弹") + " UAC" + t("），采集会短暂中断。")))
        cmd("reset", anchor); };
    c.appendChild(el);
  }
  updateVolatile();
}
let cardSig = "";

// updateVolatile: 每秒仅刷新数字（速率/体积/健康/迷你图），DOM 节点不动。
function updateVolatile(){
  const now = Date.now();
  for (const d of status.devices){
    const card = document.querySelector(`.card[data-dev="${CSS.escape(d.name)}"]`);
    if (!card) continue;
    card.querySelector(".v-rate").textContent = (rate[d.name]||0) + " B/s";
    card.querySelector(".v-ssz").textContent = fmtKB(d.serial_size);
    card.querySelector(".v-esz").textContent = fmtKB(d.events_size);
    card.querySelector(".v-total").textContent = fmtKB(d.serial_bytes || d.serial_size);
    // 健康指标：静默时长（最近读到字节距今）与断线重开次数（opens-1）
    const silent = d.last_data ? now - d.last_data : null;
    const hs = card.querySelector(".h-silent"), hr = card.querySelector(".h-reopen");
    hs.querySelector("b").textContent = fmtAgo(silent);
    const reopen = Math.max(0, (d.opens||1) - 1);
    hr.querySelector("b").textContent = reopen;
    hs.className = "h-silent " + (silent === null ? "bad" : silent < 30000 ? "ok" : silent < 300000 ? "warn" : "bad");
    hr.className = "h-reopen " + (reopen === 0 ? "ok" : reopen < 3 ? "warn" : "bad");
    drawSpark(card.querySelector(".spark"), rateHist[d.name] || []);
  }
  updateKpis();
}

// drawSpark: 写入速率迷你图（2 分钟），峰谷一目了然。
function drawSpark(cv, hist){
  const ctx = cv.getContext("2d"), w = cv.width, h = cv.height;
  ctx.clearRect(0, 0, w, h);
  if (hist.length < 2) return;
  const mx = Math.max(...hist, 1);
  const grad = ctx.createLinearGradient(0, 0, 0, h);
  grad.addColorStop(0, "rgba(57,210,192,.35)"); grad.addColorStop(1, "rgba(57,210,192,0)");
  ctx.beginPath(); ctx.moveTo(0, h);
  hist.forEach((v, i) => ctx.lineTo(i/(hist.length-1)*w, h - 3 - v/mx*(h-6)));
  ctx.lineTo(w, h); ctx.closePath(); ctx.fillStyle = grad; ctx.fill();
  ctx.beginPath();
  hist.forEach((v, i) => { const x = i/(hist.length-1)*w, y = h - 3 - v/mx*(h-6);
    i ? ctx.lineTo(x, y) : ctx.moveTo(x, y); });
  ctx.strokeStyle = "#39d2c0"; ctx.lineWidth = 1.5; ctx.stroke();
}

// —— KPI 指标条（仪表盘）：设备/采集/异常按全网（本机+mesh 远端）口径，
// 吞吐与事件只有本机数据可算，标签诚实标注 ——
function allDevicesForKpi(){
  const out = status.devices.map(d => ({key: d.name, name: d.name, state: d.state, opens: d.opens, last_data: d.last_data}));
  if (mesh.enabled)
    for (const p of mesh.peers)
      for (const d of (p.devices || []))
        out.push({key: p.name + "/" + d.name, name: d.name, state: d.state, opens: d.opens, last_data: d.last_data});
  return out;
}
function unhealthyKeys(now){
  return allDevicesForKpi().filter(d => {
    const silent = d.last_data ? now - d.last_data : Infinity;
    const reopen = Math.max(0, (d.opens || 1) - 1);
    return silent > 300000 || reopen >= 3;
  }).map(d => d.key);
}
export function updateKpis(){
  const locals = status.devices, all = allDevicesForKpi();
  const now = Date.now();
  $("kDev").textContent = all.length;
  $("kDevK").title = `${t("本机")} ${locals.length} ${t("· 远程")} ${all.length - locals.length}`;
  const col = all.filter(d => d.state === "collecting").length;
  $("kCol").textContent = col;
  $("kColK").classList.toggle("good", all.length > 0 && col === all.length);
  $("kColK").title = `${t("本机")} ${locals.filter(d=>d.state==="collecting").length} ${t("· 远程")} ${col - locals.filter(d=>d.state==="collecting").length}`;
  const tot = locals.reduce((a, d) => a + (rate[d.name] || 0), 0);
  $("kRate").textContent = tot >= 1024 ? (tot/1024).toFixed(1) + "K" : tot;
  const bad = unhealthyKeys(now);
  $("kBad").textContent = bad.length;
  $("kBadK").classList.toggle("bad", bad.length > 0);
  $("kBadK").classList.toggle("click", bad.length > 0);
  $("kBadK").title = bad.length ? t("异常（静默") + ">5min " + t("或重开") + "≥3）： " + bad.join(", ") + " " + t("—— 点击查看日志") :
    t("静默") + " >5min " + t("或重开") + " ≥" + t("3 记为异常");
  $("kEv").textContent = evStats.total;
  $("kEvK").classList.toggle("bad", evStats.err > 0 || evStats.crit > 0);
  $("kEvK").title = `${t("崩溃/复位")} ${evStats.crit} ${t("· 错误")} ${evStats.err} ${t("· 生命周期")} ${evStats.life}${t("（远程节点事件请开其面板）")}`;
  const mk = $("kMeshK");
  if (mesh.enabled){
    mk.classList.remove("hidden");
    $("kMesh").textContent = mesh.peers.filter(p => p.state === "online").length + "/" + mesh.peers.length;
  } else mk.classList.add("hidden");
}
$("kBadK").onclick = () => { const bad = unhealthyKeys(Date.now()); if (bad.length) gotoLogsKeys(bad); };
$("kDevK").onclick = $("kColK").onclick = () => gotoLogsKeys(allDevKeys());
for (const id of ["kBadK", "kDevK", "kColK"]) keyActivate($(id));
keyActivate($("kEvK"));
$("kEvK").onclick = () => { const p = document.querySelector("#view-dash .dashgrid .panel");
  if (p && view === "dash") p.scrollIntoView({behavior: "smooth", block: "nearest"}); else setView("dash"); };
keyActivate($("kMeshK"));
$("kMeshK").onclick = () => { const el = $("meshPanel");
  if (el && el.style.display !== "none") el.scrollIntoView({behavior: "smooth", block: "nearest"}); };
