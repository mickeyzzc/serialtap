// serialtap 观测面板 · devices：设备管理视图——设备表（筛选/搜索/勾选）、批量操作栏、
// 单体调试详情（身份事实 + 实时日志尾巴 + 全套单机动作）。远程设备与本地同权，
// 命令经 peer 转发。

import { $, esc, t, fmtKB, fmtAgo, stDotColor, anchorRe, keyActivate, download, stamp } from "./core.js";
import { status, mesh, logs, rate, devSel, detailDev, setDetailDev } from "./store.js";
import { cmd, cmdRaw, toast, renderChips } from "./ui.js";
import { setView, gotoLogs, pollStatus } from "./app.js";
import { openFlash, startFlashStream, fmState } from "./flash.js";
import { setWaveBigDev, setWaveMode } from "./wave.js";
import { waveSel } from "./store.js";

// ══════════ 设备清单（本机 + mesh 远端）══════════
function entries(){
  const out = status.devices.map(d => Object.assign({}, d, {peer: "", dk: d.name, remote: false}));
  if (mesh.enabled)
    for (const p of mesh.peers)
      for (const d of (p.devices || []))
        out.push(Object.assign({}, d, {peer: p.name, dk: p.name + "/" + d.name, remote: true}));
  return out;
}
function entry(key){ return entries().find(e => e.dk === key); }
function silentOf(d){ return d.last_data ? Date.now() - d.last_data : null; }
function reopenOf(d){ return Math.max(0, (d.opens || 1) - 1); }
function silentCls(s){ return s === null ? "bad" : s < 30000 ? "ok" : s < 300000 ? "warn" : "bad"; }
function reopenCls(n){ return n === 0 ? "ok" : n < 3 ? "warn" : "bad"; }
function isBad(d){ const s = silentOf(d); return (s !== null && s > 300000) || reopenOf(d) >= 3 || d.state === "flashing"; }

// 身份摘要行（facts 引擎的 info 映射 → 一行可读文本）
export function identLine(info){
  if (!info || !Object.keys(info).length) return "";
  const parts = [];
  if (info.model) parts.push(info.model);
  else if (info.chip) parts.push(info.chip);
  if (info.fw) parts.push("fw " + info.fw);
  if (info.flash) parts.push(info.flash);
  if (info.psram) parts.push(info.psram);
  if (info.ip) parts.push(maskVal("ip", info.ip));
  if (info.ssid) parts.push(maskVal("ssid", info.ssid));
  return parts.join(" · ");
}

// ══════════ 设备表 ══════════
let filter = "all", search = "", tableSig = "";
function visibleDevs(){
  const q = search.trim().toLowerCase();
  return entries().filter(d => {
    if (q){
      const hay = (d.name + " " + (d.tty || "") + " " + (d.peer || "") + " " + JSON.stringify(d.info || {})).toLowerCase();
      if (!hay.includes(q)) return false;
    }
    if (filter === "collecting") return d.state === "collecting";
    if (filter === "paused") return d.state === "paused" || d.state === "suspended";
    if (filter === "bad") return isBad(d);
    return true;
  }).sort((a, b) => (a.remote ? 1 : 0) - (b.remote ? 1 : 0) ||
    (a.peer || "").localeCompare(b.peer || "") || a.name.localeCompare(b.name));
}
function rowSig(list){
  return list.map(d => [d.dk, d.state, d.tty, d.peer, Object.keys(d.info || {}).length, d.proxy || "", d.remote].join(",")).join("|");
}
export function renderDevTable(){
  const list = visibleDevs();
  const sig = rowSig(list) + "#" + [...devSel].sort().join(",") + "#" + detailDev;
  if (sig !== tableSig){
    tableSig = sig;
    const tb = $("devTable");
    if (!list.length){
      tb.innerHTML = `<tr><td colspan="10" class="empty">${entries().length ? t("当前筛选没有匹配的设备") : t("暂无设备接入")}</td></tr>`;
    } else {
      tb.innerHTML = `<tr><th style="width:30px"></th><th>${t("设备")}</th><th>${t("状态")}</th><th>${t("端口")}</th><th>${t("身份")}</th><th class="cnum">${t("速率")}</th><th class="cnum">${t("静默")}</th><th class="cnum">${t("重开")}</th><th class="cnum">${t("体积")}</th><th style="text-align:right">${t("操作")}</th></tr>` +
        list.map(d => `
        <tr class="devrow ${devSel.has(d.dk) ? "sel" : ""} ${detailDev === d.dk ? "open" : ""}" data-dk="${esc(d.dk)}">
          <td><input type="checkbox" class="dsel" ${devSel.has(d.dk) ? "checked" : ""} title="${t("勾选后可用批量操作")}"></td>
          <td><div class="cname"><i class="stdot" style="background:${stDotColor(d.state)}"></i>${esc(d.name)}${d.remote ? `<span class="peer">⌗ ${esc(d.peer)}</span>` : ""}</div></td>
          <td><span class="chip ${esc(d.state || "")}">${esc(d.state || "—")}</span></td>
          <td class="ctty">${esc(d.tty || "")}</td>
          <td class="cident" title="${esc(identLine(d.info))}">${esc(identLine(d.info))}</td>
          <td class="cnum v-rate"></td>
          <td class="cnum hcell v-silent"></td>
          <td class="cnum hcell v-reopen"></td>
          <td class="cnum v-size"></td>
          <td><div class="rowacts">
            <button class="sbtn a-toggle" title="${t("暂停/恢复采集")}"></button>
            <button class="sbtn a-logs">${t("日志")}</button>
            <button class="sbtn a-flash">${t("刷机")}</button>
            <button class="sbtn a-detail">›</button>
          </div></td>
        </tr>`).join("");
    }
    bindRows(list);
  }
  updateVolatile(list);
  $("devCount").textContent = list.length + " / " + entries().length + " " + t("台");
  renderBatchBar();
}
function bindRows(list){
  $("devTable").querySelectorAll("tr.devrow").forEach(tr => {
    const dk = tr.dataset.dk, d = entry(dk);
    if (!d) return;
    tr.onclick = () => openDetail(dk);
    tr.querySelector(".dsel").onclick = e => e.stopPropagation();
    tr.querySelector(".dsel").onchange = e => {
      e.target.checked ? devSel.add(dk) : devSel.delete(dk);
      tr.classList.toggle("sel", e.target.checked);
      renderBatchBar();
    };
    const anchor = anchorRe(d.name), peerArg = d.remote ? {peer: d.peer} : undefined;
    const tog = tr.querySelector(".a-toggle");
    tog.textContent = d.state === "collecting" ? "⏸" : "▶";
    tog.onclick = e => { e.stopPropagation(); cmd(d.state === "collecting" ? "pause" : "resume", anchor, "", peerArg); };
    tr.querySelector(".a-logs").onclick = e => { e.stopPropagation(); gotoLogs(dk); };
    tr.querySelector(".a-flash").onclick = e => { e.stopPropagation(); openFlash(d.name, d.remote ? d.peer : undefined); };
    tr.querySelector(".a-detail").onclick = e => { e.stopPropagation(); openDetail(dk); };
  });
}
function updateVolatile(list){
  for (const d of list){
    const tr = $("devTable").querySelector(`tr.devrow[data-dk="${CSS.escape(d.dk)}"]`);
    if (!tr) continue;
    tr.querySelector(".v-rate").textContent = d.remote ? "—" : (rate[d.name] || 0) + " B/s";
    const sil = silentOf(d), reo = reopenOf(d);
    const sEl = tr.querySelector(".v-silent"), rEl = tr.querySelector(".v-reopen");
    sEl.textContent = fmtAgo(sil); sEl.className = "cnum hcell v-silent " + silentCls(sil);
    rEl.textContent = reo; rEl.className = "cnum hcell v-reopen " + reopenCls(reo);
    tr.querySelector(".v-size").textContent = fmtKB(d.serial_size || 0);
  }
}
$("devSearch").oninput = () => { search = $("devSearch").value; tableSig = ""; renderDevTable(); };
$("devFilter").querySelectorAll(".nv").forEach(b => {
  b.onclick = () => {
    filter = b.dataset.f;
    $("devFilter").querySelectorAll(".nv").forEach(x => x.classList.toggle("on", x === b));
    tableSig = ""; renderDevTable();
  };
  keyActivate(b, "tab");
});
$("devSelAll").onclick = () => { for (const d of visibleDevs()) devSel.add(d.dk); tableSig = ""; renderDevTable(); };
$("devSelNone").onclick = () => { devSel.clear(); tableSig = ""; renderDevTable(); };

// ══════════ 批量操作 ══════════
function renderBatchBar(){
  const n = devSel.size;
  $("batchBar").classList.toggle("hidden", n === 0);
  $("batchCount").textContent = n + " " + t("台已选");
}
// batchCmdKeys: 对一批设备键逐台执行命令（远程自动带 peer），完成后汇总一条 toast。
export async function batchCmdKeys(keys, cmdName, extraFn){
  let ok = 0, fail = 0;
  for (const k of keys){
    const d = entry(k);
    if (!d) continue;
    const extra = extraFn ? extraFn(d) : (d.remote ? {peer: d.peer} : undefined);
    const j = await cmdRaw(cmdName, anchorRe(d.name), "", extra).catch(() => ({ok: false}));
    if (j && j.ok) ok++; else fail++;
  }
  toast((fail ? "△ " : "✓ ") + ok + " " + t("台完成") + (fail ? " · " + fail + " " + t("台失败") : ""), fail === 0);
  setTimeout(pollStatus, 300);
  return {ok, fail};
}
const sel = () => [...devSel];
$("bPause").onclick = () => batchCmdKeys(sel(), "pause");
$("bResume").onclick = () => batchCmdKeys(sel(), "resume");
$("bReopen").onclick = () => batchCmdKeys(sel(), "reopen");
$("bRelease").onclick = () => {
  if (!confirm(t("让出串口 5 分钟：") + sel().length + " " + t("台设备？采集会暂停，到期自动回采。"))) return;
  batchCmdKeys(sel(), "release", () => ({for_ms: 300000}));
};
$("bProxy").onclick = async () => {
  const keys = sel();
  const allOn = keys.length && keys.every(k => (entry(k) || {}).proxy);
  for (const k of keys){
    const d = entry(k); if (!d) continue;
    const extra = d.remote ? {peer: d.peer} : undefined;
    if (allOn) await cmdRaw("proxy", anchorRe(d.name), "stop", extra).catch(() => null);
    else await cmdRaw("proxy", d.key || anchorRe(d.name), "", extra).catch(() => null);
  }
  toast((allOn ? "✓ " : "✓ ") + (allOn ? t("已停止代理") : t("已启动代理")) + " · " + keys.length + " " + t("台"), true);
  setTimeout(pollStatus, 300);
};
$("bReset").onclick = () => {
  if (!confirm("USB " + t("重置") + " " + sel().length + " " + t("台设备？") + "\n" + t("重枚举设备节点（守护进程未提权时会弹") + " UAC" + t("），采集会短暂中断。"))) return;
  batchCmdKeys(sel(), "reset");
};
$("bFlash").onclick = () => openFlash(null, null, {batch: sel()});
$("bExport").onclick = () => {
  const parts = [];
  for (const k of devSel) parts.push("===== " + k + " =====\n" + (logs[k + "/serial"] || t("（无缓冲）")));
  download("serialtap-logs-" + stamp() + ".log", parts.join("\n\n"));
};

// ══════════ 单体调试详情 ══════════
export function openDetail(key){
  if (!entry(key)) return;
  if (key !== detailDev){ revealed = new Set(); }
  setDetailDev(key);
  $("devDetail").classList.remove("hidden");
  $("devDetail").scrollIntoView({behavior: "smooth", block: "start"});
  tableSig = "";
  renderDevTable();
  renderDetail(true);
  $("factTable").innerHTML = '<tr><td class="dim">' + t("查询中…") + '</td></tr>';
  loadFacts(key);
}
export function closeDetail(){
  setDetailDev(null);
  $("devDetail").classList.add("hidden");
  tableSig = "";
  renderDevTable();
}
$("ddClose").onclick = closeDetail;
$("ddLogs").onclick = () => { if (detailDev) gotoLogs(detailDev); };
$("ddWave").onclick = () => {
  if (!detailDev) return;
  waveSel.add(detailDev);
  localStorage.setItem("st_wavesel", JSON.stringify([...waveSel]));
  renderChips("waveChips", waveSel, "st_wavesel");
  setWaveBigDev(detailDev); setWaveMode("big"); setView("wave");
};
$("ddFlash").onclick = () => {
  const d = entry(detailDev);
  if (d) openFlash(d.name, d.remote ? d.peer : undefined);
};
export function renderDetail(force){
  const d = entry(detailDev);
  if (!d || $("devDetail").classList.contains("hidden")) return;
  $("ddDot").style.background = stDotColor(d.state);
  $("ddName").textContent = d.name;
  $("ddState").innerHTML = `<span class="chip ${esc(d.state || "")}">${esc(d.state || "—")}</span>`;
  $("ddMeta").textContent = (d.tty || "?") + (d.remote ? " · " + t("远程") + " " + d.peer : "") + " · " + t("静默") + " " + fmtAgo(silentOf(d)) + " · " + t("重开") + " " + reopenOf(d);
  if (force) renderDetailActs(d);
  renderDetailTail();
}
function renderDetailActs(d){
  const anchor = anchorRe(d.name), peerArg = d.remote ? {peer: d.peer} : undefined;
  const acts = [
    {label: d.state === "collecting" ? t("⏸ 暂停") : t("▶ 恢复"), fn: () => cmd(d.state === "collecting" ? "pause" : "resume", anchor, "", peerArg)},
    {label: t("软重连"), fn: () => cmd("reopen", anchor, "", peerArg)},
    {label: t("让口 5 分钟"), fn: () => cmd("release", anchor, "", Object.assign({for_ms: 300000}, peerArg || {}))},
    {label: d.proxy ? t("停代理") : t("开代理"), fn: () => d.proxy ? cmd("proxy", anchor, "stop", peerArg) : cmd("proxy", d.key || anchor, "", peerArg)},
    {label: "USB " + t("重置"), fn: () => { if (confirm("USB " + t("重置") + " " + d.name + "？")) cmd("reset", anchor, "", peerArg); }},
  ];
  const box = $("ddActs");
  box.innerHTML = "";
  for (const a of acts){
    const b = document.createElement("button");
    b.className = "btn sm";
    b.textContent = a.label;
    b.onclick = a.fn;
    box.appendChild(b);
  }
}
function renderDetailTail(){
  if (!detailDev) return;
  const buf = logs[detailDev + "/serial"] || "";
  const el = $("ddTail");
  const near = el.scrollHeight - el.scrollTop - el.clientHeight < 90;
  el.textContent = buf ? buf.split("\n").slice(-160).join("\n") : t("等待数据…（设备输出会实时出现在这里）");
  if (near) el.scrollTop = el.scrollHeight;
  $("ddTailInfo").textContent = buf ? fmtKB(buf.length) + " · " + t("最近 160 行") : "";
}
setInterval(() => { if (detailDev) renderDetailTail(); }, 1000);

// ══════════ 身份事实（被动提取 + 固件自述 + 深度识别）══════════
function maskVal(k, v){
  if (!v) return v;
  if (k === "ssid") return v.length <= 3 ? "***" : v.slice(0, 3) + "***";
  if (k === "ip"){ const p = v.split("."); return p.length === 4 ? "*.*.*." + p[3] : v; }
  return v;
}
const SENS_KEYS = new Set(["ssid", "ip"]);
const FACT_ZH = {model:t("型号"), fw:t("固件版本"), chip:t("芯片"), chip_rev:t("芯片修订"), rom:"ROM " + t("版本"),
  mac:"MAC", flash:"Flash " + t("容量"), flash_id:"Flash " + t("器件"), psram:"PSRAM", ip:"IP " + t("地址"),
  ssid:"WiFi SSID", wifi_ch:"WiFi " + t("信道"), reset:t("最近复位原因")};
let revealed = new Set(), currentFacts = {};
async function loadFacts(devKey){
  const d = entry(devKey);
  if (!d) return;
  try {
    const r = await fetch("/api/cmd", {method:"POST", headers:{"Content-Type":"application/json"},
      body: JSON.stringify(Object.assign({cmd:"facts", pattern: anchorRe(d.name)}, d.remote ? {peer: d.peer} : {}))});
    const j = await r.json();
    if (!j.ok){ $("factTable").innerHTML = '<tr><td class="dim">✗ ' + esc(j.error || "") + '</td></tr>'; return; }
    renderFacts(j.facts || {});
  } catch(e){
    $("factTable").innerHTML = '<tr><td class="dim">✗ ' + esc(String(e)) + '</td></tr>';
  }
}
function renderFacts(facts){
  currentFacts = facts;
  const keys = Object.keys(facts).sort((a, b) => (facts[b].at || 0) - (facts[a].at || 0));
  if (!keys.length){
    $("factTable").innerHTML = '<tr><td class="dim">' + t("暂无事实——设备输出日志后自动积累；或点「深度识别」主动探测。") + '</td></tr>';
    return;
  }
  $("factTable").innerHTML = "<tr><th>" + t("项") + "</th><th>" + t("值") + "</th><th>" + t("来源") + "</th><th>" + t("证据行") + "</th><th>" + t("时间") + "</th></tr>" +
    keys.map(k => {
      const f = facts[k];
      const sensitive = SENS_KEYS.has(k);
      const shown = sensitive && !revealed.has(k) ? maskVal(k, f.value) : f.value;
      const vHtml = sensitive
        ? '<td class="fv masked" data-fk="'+esc(k)+'" title="'+t("点击展开/掩码")+'">'+esc(shown)+'</td>'
        : '<td class="fv">'+esc(f.value)+'</td>';
      const org = f.origin === "dev" ? t("固件自述") : f.origin === "probe" ? t("探测") : t("日志");
      return "<tr><td class='fk'>" + esc(FACT_ZH[k] || k) + "</td>" + vHtml +
        "<td><span class='forg'>" + org + "</span></td>" +
        "<td class='fsrc' title='"+esc(f.source||"")+"'>"+esc(f.source||"")+"</td>" +
        "<td class='dim' style='font-size:11px;white-space:nowrap'>" + (f.at ? new Date(f.at).toLocaleTimeString() : "") + "</td></tr>";
    }).join("");
  $("factTable").querySelectorAll(".fv.masked").forEach(td => {
    td.onclick = () => {
      const k = td.dataset.fk;
      revealed.has(k) ? revealed.delete(k) : revealed.add(k);
      renderFacts(currentFacts);
    };
  });
}
$("ddProbe").onclick = () => {
  const d = entry(detailDev);
  if (!d) return;
  if (!confirm(t("深度识别") + " " + d.name + "?\nesptool flash_id " + t("探测芯片/") + "MAC/flash " + t("容量——目标板会复位、串口让出约 10 秒。"))) return;
  openFlash(d.name, d.remote ? d.peer : undefined);
  $("fmDev").textContent = t("深度识别 ·") + " " + d.name;
  $("fmGo").disabled = true;
  $("fmLog").textContent = ""; $("fmState").textContent = t("探测中（让口 →") + " esptool flash_id " + t("→ 回采）…");
  fetch("/api/board", {method:"POST", headers:{"Content-Type":"application/json"},
    body: JSON.stringify({pattern: anchorRe(d.name), peer: d.remote ? d.peer : ""})})
  .then(r => { if (!r.ok) throw r; return r.json(); })
  .then(() => {
    startFlashStream(m => {
      fmState(m.err ? "✗ " + m.err : t("✓ 识别完成，身份事实已更新"), !!m.err);
      setTimeout(() => { openDetail(detailDev); }, 600);
    });
  })
  .catch(e => { fmState("✗ " + e, true); $("fmGo").disabled = false; });
};

// 首次进入：默认收起详情；有设备时自动打开第一台的详情？不——保持安静，
// 只让表格可点。勾选状态与会话同寿命。
