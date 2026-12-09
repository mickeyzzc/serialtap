// serialtap 观测面板 · overview：总览视图——健康 KPI、问题中心（把"哪儿不对"聚合成
// 可操作条目）、mesh 拓扑、运行配置速览、首次使用清单。所有渲染都从 store 读状态，
// 由 app 的轮询驱动；签名相同则只更新数字，不重建 DOM。

import { $, esc, t, fmtKB, fmtAgo, keyActivate } from "./core.js";
import { status, mesh, meshPending, cfgInfo, rate, rateHist, evStats, daemonOK,
  issuesCount, setIssuesCount, logSel } from "./store.js";
import { setView, gotoLogs, gotoLogsKeys, pollMesh, pollStatus } from "./app.js";
import { cmd } from "./ui.js";
import { openOnboard, isOnboarded } from "./onboard.js";
import { openDetail, batchCmdKeys } from "./devices.js";

// allDevs: 本机 + mesh 远端设备的统一清单（总览/问题中心口径）。
function allDevs(){
  const out = status.devices.map(d => Object.assign({}, d, {peer: "", dk: d.name, remote: false}));
  if (mesh.enabled)
    for (const p of mesh.peers)
      for (const d of (p.devices || []))
        out.push(Object.assign({}, d, {peer: p.name, dk: p.name + "/" + d.name, remote: true}));
  return out;
}
function devSilent(d){ return d.last_data ? Date.now() - d.last_data : null; }
function devReopen(d){ return Math.max(0, (d.opens || 1) - 1); }
function scrollToEl(id){
  const el = $(id);
  if (el) el.scrollIntoView({behavior: "smooth", block: "start"});
}

// ══════════ 问题中心 ══════════
// 每条问题 = 一个可操作的分组：标题、为什么、证据行（原文/端口/数值）、动作按钮。
// 数据源：守护可达性、设备健康（静默/重开/状态）、mesh（离线/待授权）、事件签名。
function collectIssues(){
  const out = [];
  const push = (level, title, detail, evidence, acts) => out.push({level, title, detail, evidence, acts});
  if (!daemonOK){
    push("bad", t("守护进程不可达"), t("面板连不上守护，所有实时数据已停止更新。"),
      "GET /api/status " + t("失败") + " · serialtap run",
      [{label: t("重试"), fn: () => pollStatus()}, {label: t("打开引导"), fn: () => openOnboard()}]);
  }
  const devs = allDevs();
  const by = k => devs.filter(d => k(d));
  const names = ds => ds.slice(0, 4).map(d => d.name).join(", ") + (ds.length > 4 ? " …" : "");
  const silent = by(d => d.state === "collecting" && devSilent(d) !== null && devSilent(d) > 300000);
  if (silent.length)
    push("bad", t("设备静默超过 5 分钟") + " · " + silent.length,
      t("这些设备在采集状态却没有任何新数据，可能是断线、供电或波特率不对。"),
      names(silent) + " · " + silent.slice(0, 3).map(d => (d.tty || "?") + " " + fmtAgo(devSilent(d))).join(" · "),
      [{label: t("看日志"), fn: () => gotoLogsKeys(silent.map(d => d.dk))},
       {label: t("全部软重连"), fn: () => batchCmdKeys(silent.map(d => d.dk), "reopen")},
       {label: t("设备详情"), fn: () => openDetail(silent[0].dk)}]);
  const reo = by(d => devReopen(d) >= 3 && !(silent.includes(d)));
  if (reo.length)
    push("bad", t("反复断线重开") + " · " + reo.length,
      t("重开次数 ≥ 3，常见原因是 USB 供电不稳、线材或驱动。"),
      names(reo) + " · " + reo.slice(0, 3).map(d => d.name + " ×" + devReopen(d)).join(" · "),
      [{label: t("设备详情"), fn: () => openDetail(reo[0].dk)},
       {label: t("全部软重连"), fn: () => batchCmdKeys(reo.map(d => d.dk), "reopen")}]);
  const paused = by(d => d.state === "paused");
  if (paused.length)
    push("warn", t("采集已暂停") + " · " + paused.length,
      t("暂停期间不写入日志，恢复后从当前数据继续。"),
      names(paused),
      [{label: t("全部恢复"), fn: () => batchCmdKeys(paused.map(d => d.dk), "resume")},
       {label: t("设备页"), fn: () => setView("devices")}]);
  const susp = by(d => d.state === "suspended");
  if (susp.length)
    push("warn", t("串口已让出") + " · " + susp.length,
      t("让口期间外部工具可占用串口，到期或手动恢复后回到采集。"),
      names(susp),
      [{label: t("设备页"), fn: () => setView("devices")}]);
  const nodata = by(d => d.state === "collecting" && !d.last_data);
  if (nodata.length)
    push("warn", t("还没有收到数据") + " · " + nodata.length,
      t("设备已接入但从未读到字节：检查接线、波特率，或板子是否在输出。"),
      names(nodata) + " · " + nodata.slice(0, 3).map(d => d.tty || "?").join(" · "),
      [{label: t("设备详情"), fn: () => openDetail(nodata[0].dk)},
       {label: t("看日志"), fn: () => gotoLogsKeys(nodata.map(d => d.dk))}]);
  const off = mesh.enabled ? mesh.peers.filter(p => p.state !== "online") : [];
  if (off.length)
    push("warn", t("mesh 节点离线") + " · " + off.length,
      t("远端节点不可达，其设备暂时看不到；网络恢复后自动重连。"),
      off.slice(0, 4).map(p => p.name + (p.err ? " (" + p.err + ")" : "")).join(" · "),
      [{label: t("重试"), fn: () => pollMesh()}, {label: t("查看 mesh"), fn: () => scrollToEl("meshPanel")}]);
  if (meshPending.length)
    push("warn", t("待授权配对") + " · " + meshPending.length,
      t("同密钥节点请求接入。批准后它可远程执行全部操作，请确认来源。"),
      meshPending.slice(0, 4).map(p => (p.name || "?") + " @ " + (p.addr || "?")).join(" · "),
      [{label: t("全部批准"), fn: () => Promise.all(meshPending.map(p => cmd("mesh-approve", p.id))).then(pollMesh)},
       {label: t("查看"), fn: () => scrollToEl("meshPanel")}]);
  if (evStats.crit > 0)
    push("bad", t("近 30 分钟发生崩溃/复位") + " · " + evStats.crit,
      t("事件签名命中 reset/panic/Guru/看门狗。点开事件时间线看原文。"),
      t("崩溃/复位") + " " + evStats.crit + " · " + t("错误") + " " + evStats.err + " · " + t("生命周期") + " " + evStats.life,
      [{label: t("查看事件"), fn: () => scrollToEl("tl")}]);
  else if (evStats.err > 0)
    push("warn", t("近 30 分钟有错误事件") + " · " + evStats.err,
      t("错误不等于崩溃，但常是问题的前兆。"),
      t("错误") + " " + evStats.err + " · " + t("生命周期") + " " + evStats.life,
      [{label: t("查看事件"), fn: () => scrollToEl("tl")}]);
  if (daemonOK && !devs.length)
    push("info", t("还没有设备接入"), t("插上 USB 串口板，或运行 serialtap status 看看系统有没有识别到串口。"),
      "serialtap status · serialtap attach COM5",
      [{label: t("打开引导"), fn: () => openOnboard()}, {label: t("设备页"), fn: () => setView("devices")}]);
  if (!isOnboarded())
    push("info", t("首次使用？跑一遍引导"), t("四步认识面板：连接、设备、日志、问题中心。"),
      "serialtap run · " + t("默认面板") + " http://127.0.0.1:8801/",
      [{label: t("打开引导"), fn: () => openOnboard()}]);
  const rank = {bad: 0, warn: 1, info: 2};
  return out.sort((a, b) => rank[a.level] - rank[b.level]);
}

let issueSig = "";
export function renderIssues(){
  const list = collectIssues();
  const pending = list.filter(i => i.level !== "info").length;
  setIssuesCount(pending);
  const sig = list.map(i => i.level + "|" + i.title + "|" + i.evidence + "|" + i.detail).join("\n");
  if (sig !== issueSig){
    issueSig = sig;
    const el = $("issues");
    el.innerHTML = list.length ? list.map(i => {
      const cls = i.level;
      return `
      <div class="issue ${cls}">
        <span class="ibar"></span>
        <div class="imain">
          <div class="ititle"><span class="lvl">${i.level === "bad" ? t("严重") : i.level === "warn" ? t("注意") : t("提示")}</span>${esc(i.title)}</div>
          <div class="idetail">${esc(i.detail)}</div>
          ${i.evidence ? `<div class="iev" title="${esc(i.evidence)}">${esc(i.evidence)}</div>` : ""}
          <div class="iacts"></div>
        </div>
      </div>`; }).join("") : `<div class="issue-ok">✓ ${t("没有发现需要处理的问题")}</div>`;
    el.querySelectorAll(".issue").forEach((node, n) => {
      const box = node.querySelector(".iacts");
      if (!box) return;
      for (const a of list[n].acts){
        const b = document.createElement("button");
        b.className = "btn sm";
        b.textContent = a.label;
        b.onclick = a.fn;
        box.appendChild(b);
      }
    });
  }
  $("issueSum").textContent = pending
    ? pending + " " + t("个待处理") + " · " + list.length + " " + t("条")
    : t("没有待处理问题");
  $("kIssues").textContent = pending;
  $("kIssueK").classList.toggle("bad", pending > 0);
  $("kIssueK").classList.toggle("good", pending === 0);
  $("kIssueK").title = t("严重 + 注意级别的聚合数；提示级不计");
  updateKpis();
}

// ══════════ 英雄区：守护挂了 / 没有设备时的第一条可操作提示 ══════════
let heroSig = "";
export function renderHero(){
  const n = allDevs().length;
  const mode = !daemonOK ? "bad" : n ? "" : "warn";
  const sig = mode + "|" + n;
  if (sig === heroSig) return;
  heroSig = sig;
  const el = $("hero");
  el.classList.toggle("hidden", !mode);
  if (!mode){ el.innerHTML = ""; return; }
  if (mode === "bad"){
    el.className = "hero bad";
    el.innerHTML = `<h2>${t("守护进程不可达")}</h2>
      <p>${t("面板通过 HTTP 连本机守护。先确认它正在运行：在终端执行")} <code>serialtap run</code>${t("（或双击托盘程序）。如果是别的机器/端口，检查配置里的 web_addr。")}</p>
      <div class="hacts"><button class="btn primary" data-act="retry">${t("重试连接")}</button>
        <button class="btn" data-act="guide">${t("打开引导")}</button>
        <button class="btn ghost" data-act="help">${t("帮助")}</button></div>`;
  } else {
    el.className = "hero warn";
    el.innerHTML = `<h2>${t("还没有设备接入")}</h2>
      <p>${t("守护已连上，但设备清单是空的。插上 USB 串口板，确认系统识别到串口（设备管理器或 ls /dev/tty*），然后回到这里。面板会自动发现新设备。")}</p>
      <div class="hacts"><button class="btn primary" data-act="guide">${t("打开引导")}</button>
        <button class="btn" data-act="devices">${t("去设备页")}</button>
        <button class="btn ghost" data-act="retry">${t("刷新")}</button></div>`;
  }
  el.querySelector('[data-act="retry"]').onclick = pollStatus;
  el.querySelector('[data-act="guide"]').onclick = () => openOnboard();
  el.querySelector('[data-act="devices"]').onclick = () => setView("devices");
  const hb = el.querySelector('[data-act="help"]');
  if (hb) hb.onclick = () => $("helpModal").classList.remove("hidden");
}

// ══════════ 快速上手清单（总览右栏）══════════
let guideSig = "";
export function renderGuide(){
  const n = allDevs().length;
  const steps = [
    {done: daemonOK, title: t("守护进程连接"), detail: daemonOK ? t("已连接，实时数据正常") : t("不可达：先运行 serialtap run"), check: daemonOK ? t("已连接") : t("待连接"), go: () => openOnboard()},
    {done: n > 0, title: t("发现设备"), detail: n ? n + " " + t("台设备已接入（本机 + mesh）") : t("插上 USB 串口板，等待自动发现"), check: n ? n + " " + t("台") : t("0 台"), go: () => setView("devices")},
    {done: logSel.size > 0, title: t("打开实时日志"), detail: t("在日志页勾选设备，或点设备行的「日志」"), check: logSel.size + " " + t("台已选"), go: () => setView("logs")},
    {done: isOnboarded(), title: t("认识问题中心"), detail: t("总览页聚合守护/设备/mesh/事件异常，每条都带证据与动作"), check: isOnboarded() ? t("已了解") : t("看一遍引导"), go: () => openOnboard()},
  ];
  const sig = steps.map(s => (s.done ? 1 : 0) + s.check).join("|");
  if (sig === guideSig) return;
  guideSig = sig;
  $("guideSteps").innerHTML = steps.map((s, i) => `
    <div class="gstep ${s.done ? "done" : ""}" data-i="${i}">
      <span class="gnum">${s.done ? "✓" : i + 1}</span>
      <span class="gtxt"><div class="gt">${esc(s.title)}</div><div class="gd">${esc(s.detail)}</div></span>
      <span class="gcheck">${esc(s.check)}</span>
    </div>`).join("");
  $("guideSteps").querySelectorAll(".gstep").forEach(el => {
    el.onclick = () => steps[+el.dataset.i].go();
    keyActivate(el);
  });
}

// ══════════ KPI 指标条 ══════════
export function updateKpis(){
  const all = allDevs(), locals = status.devices, now = Date.now();
  $("kDev").textContent = all.length;
  $("kDevK").title = t("本机") + " " + locals.length + " · " + t("远程") + " " + (all.length - locals.length);
  const col = all.filter(d => d.state === "collecting").length;
  $("kCol").textContent = col;
  $("kColK").classList.toggle("good", all.length > 0 && col === all.length);
  $("kColK").title = t("本机") + " " + locals.filter(d => d.state === "collecting").length + " · " + t("远程") + " " + (col - locals.filter(d => d.state === "collecting").length);
  const tot = locals.reduce((a, d) => a + (rate[d.name] || 0), 0);
  $("kRate").textContent = tot >= 1024 ? (tot / 1024).toFixed(1) + "K" : tot;
  $("kEv").textContent = evStats.total;
  $("kEvK").classList.toggle("bad", evStats.err > 0 || evStats.crit > 0);
  $("kEvK").title = t("崩溃/复位") + " " + evStats.crit + " · " + t("错误") + " " + evStats.err + " · " + t("生命周期") + " " + evStats.life + t("（远程节点事件请开其面板）");
  const mk = $("kMeshK");
  if (mesh.enabled){
    mk.classList.remove("hidden");
    $("kMesh").textContent = mesh.peers.filter(p => p.state === "online").length + "/" + mesh.peers.length;
  } else mk.classList.add("hidden");
  void now;
}
$("kDevK").onclick = $("kColK").onclick = () => setView("devices");
$("kIssueK").onclick = () => scrollToEl("issuesPanel");
$("kEvK").onclick = () => scrollToEl("tl");
$("kMeshK").onclick = () => scrollToEl("meshPanel");
for (const id of ["kDevK", "kColK", "kIssueK", "kEvK", "kMeshK"]) keyActivate($(id));

// ══════════ mesh 拓扑（本机节点 + 远端 peer，设备行可直接操作）══════════
let meshSig = "";
export function renderMesh(){
  const panel = $("meshPanel"), row = $("meshRow");
  panel.style.display = mesh.enabled ? "" : "none";
  if (!mesh.enabled) return;
  const selfMesh = (cfgInfo && cfgInfo.mesh && cfgInfo.mesh.enabled) ? cfgInfo.mesh : null;
  const sig = JSON.stringify(mesh.peers.map(p => [p.id, p.name, p.state, p.latency_ms, (p.devices || []).map(d => [d.name, d.state])])) +
    "#" + (selfMesh ? status.devices.map(d => [d.name, d.state]).join(",") : "");
  if (sig === meshSig) return;
  meshSig = sig;
  row.innerHTML = "";
  if (!mesh.peers.length && !selfMesh){
    row.innerHTML = '<div class="dim pad-sm" style="padding:8px 14px">' + t("暂无 peer") + " —— " + t("其它 PC 配同一 mesh_key 并开 mesh_enabled=true 后自动出现（UDP 广播被隔离时配 mesh_peers 静态种子）") + "</div>";
    $("meshSum").textContent = t("同密钥") + " LAN " + t("节点");
    return;
  }
  const online = mesh.peers.filter(p => p.state === "online").length;
  $("meshSum").textContent = (selfMesh ? t("本机") + " + " : "") + mesh.peers.length + " " + t("节点 ·") + " " + online + " " + t("在线") + (meshPending.length ? " · " + meshPending.length + " " + t("待授权") : "");
  if (meshPending.length){
    const banner = document.createElement("div");
    banner.className = "cmp-dev";
    banner.innerHTML = `<div class="hd2"><b>${t("待授权配对")}</b><span class="dim">${t("同密钥节点请求链接（批准后放行全部操作）")}</span></div>` +
      meshPending.map(p => `
      <div class="mdev" data-pid="${esc(p.id)}">
        <b class="mname">${esc(p.name) || "?"}</b>
        <span class="dim">${esc(p.id)} · @${esc(p.addr)}</span>
        <span class="macts">
          <button data-a="ok">${t("✓ 批准")}</button>
          <button data-a="no" class="danger">${t("✗ 拒绝")}</button>
        </span>
      </div>`).join("");
    banner.querySelectorAll(".mdev").forEach(dv => {
      const pid = dv.dataset.pid;
      dv.querySelector('[data-a="ok"]').onclick = () => { cmd("mesh-approve", pid); setTimeout(pollMesh, 400); };
      dv.querySelector('[data-a="no"]').onclick = () => { cmd("mesh-revoke", pid); setTimeout(pollMesh, 400); };
    });
    row.appendChild(banner);
  }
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
    el.querySelector(".m-flash").onclick = () => openFlashFor(key);
    return el;
  }
  if (selfMesh){
    const el = document.createElement("div");
    el.className = "cmp-dev";
    const accessTxt = selfMesh.access === "ro" ? t("只读 ro") : t("读写 rw");
    el.innerHTML = `<div class="hd2"><b>${esc(selfMesh.name || t("本机"))}</b>` +
      `<span class="chip collecting">${t("本机")}</span>` +
      `<span class="dim">${t("端口 mesh_port")} ${esc(selfMesh.port)}</span>` +
      `<span class="dim" style="margin-left:auto">${accessTxt}</span></div>` +
      (status.devices.length ? "" : `<div class="dim" style="padding:8px 10px">${t("（无设备接入）")}</div>`);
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
      (!(p.devices || []).length ? `<div class="dim" style="padding:8px 10px">${t("（无设备接入）")}</div>` : "") +
      (p.err ? `<div class="dim" style="padding:2px 10px 8px">⚠ ${esc(p.err)}</div>` : "");
    for (const d of (p.devices || [])) el.appendChild(meshDevRow(d, p.name));
    row.appendChild(el);
  }
}
// openFlashFor: 设备键 → 刷机弹窗（远程带 peer）。devices.js 也有同名入口，
// 这里从设备详情/拓扑行进入，保持参数一致。
import { openFlash } from "./flash.js";
function openFlashFor(key){
  const i = key.indexOf("/");
  if (i < 0) openFlash(key);
  else openFlash(key.slice(i + 1), key.slice(0, i));
}
