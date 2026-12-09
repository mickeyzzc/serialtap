// serialtap 观测面板 · devmodal：设备身份详情（facts 表格、敏感值掩码、深度识别入口）。

import { $, esc, t, isRemoteDev, anchorRe } from "./core.js";
import { openFlash, startFlashStream, fmState, fmAppend } from "./flash.js";

// —— 设备身份（facts）：摘要行 + 详情弹窗 + 掩码 + 深度识别 ——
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
let dmRevealed = new Set(), dmKey = null;
export function openDevModal(devKey){
  dmKey = devKey; dmRevealed = new Set();
  const remote = isRemoteDev(devKey);
  const name = remote ? devKey.slice(devKey.indexOf("/")+1) : devKey;
  const peer = remote ? devKey.slice(0, devKey.indexOf("/")) : undefined;
  $("dmDev").textContent = devKey + (remote ? t("（远程，经") + " mesh " + t("查询）") : "");
  $("dmProbe").style.display = "";
  $("factTable").innerHTML = '<tr><td class="dim">' + t("查询中…") + '</td></tr>';
  $("devModal").classList.remove("hidden");
  loadFacts(devKey, peer);
}
async function loadFacts(devKey, peer){
  const name = devKey.slice(devKey.indexOf("/")+1);
  const anchor = anchorRe(name);
  try {
    const r = await fetch("/api/cmd", {method:"POST", headers:{"Content-Type":"application/json"},
      body: JSON.stringify(Object.assign({cmd:"facts", pattern:anchor}, peer ? {peer} : {}))});
    const j = await r.json();
    if (!j.ok){ $("factTable").innerHTML = '<tr><td class="dim">✗ ' + esc(j.error||"") + '</td></tr>'; return; }
    renderFacts(j.facts || {});
  } catch(e){
    $("factTable").innerHTML = '<tr><td class="dim">✗ ' + esc(String(e)) + '</td></tr>';
  }
}
function renderFacts(facts){
  currentFacts = facts;
  const keys = Object.keys(facts).sort((a,b)=>(facts[b].at||0)-(facts[a].at||0));
  if (!keys.length){ $("factTable").innerHTML = '<tr><td class="dim">' + t("暂无事实——设备输出日志后自动积累；或点「深度识别」主动探测。") + '</td></tr>'; return; }
  $("factTable").innerHTML = "<tr><th>" + t("项") + "</th><th>" + t("值") + "</th><th>" + t("来源") + "</th><th>" + t("证据行") + "</th><th>" + t("时间") + "</th></tr>" +
    keys.map(k => {
      const f = facts[k];
      const sensitive = SENS_KEYS.has(k);
      const shown = sensitive && !dmRevealed.has(k) ? maskVal(k, f.value) : f.value;
      const vHtml = sensitive
        ? '<td class="fv masked" data-fk="'+esc(k)+'" title="' + t("点击展开/掩码") + '">'+esc(shown)+'</td>'
        : '<td class="fv">'+esc(f.value)+'</td>';
      const org = f.origin === "dev" ? t("固件自述") : f.origin === "probe" ? t("探测") : t("日志");
      return "<tr><td class='fk'>"+esc(FACT_ZH[k]||k)+"</td>"+vHtml+
        "<td><span class='forg'>"+org+"</span></td>"+
        "<td class='fsrc' title='"+esc(f.source||"")+"'>"+esc(f.source||"")+"</td>"+
        "<td class='dim' style='font-size:11px;white-space:nowrap'>"+(f.at?new Date(f.at).toLocaleTimeString():"")+"</td></tr>";
    }).join("");
  $("factTable").querySelectorAll(".fv.masked").forEach(td => {
    td.onclick = () => {
      const k = td.dataset.fk;
      dmRevealed.has(k) ? dmRevealed.delete(k) : dmRevealed.add(k);
      renderFacts(currentFacts); // 整表重渲染，保持所有展开/掩码状态一致
    };
  });
}
let currentFacts = {}; // renderFacts 写入，掩码切换整表重渲染用
$("dmClose").onclick = () => $("devModal").classList.add("hidden");
$("dmProbe").onclick = () => {
  if (!dmKey) return;
  const remote = isRemoteDev(dmKey);
  const name = dmKey.slice(dmKey.indexOf("/")+1);
  const peer = remote ? dmKey.slice(0, dmKey.indexOf("/")) : "";
  if (!confirm(t("深度识别") + " " + name + "?\nesptool flash_id " + t("探测芯片/") + "MAC/flash " + t("容量——目标板会复位、串口让出约 10 秒。"))) return;
  $("devModal").classList.add("hidden");
  openFlash(name, peer);
  $("fmDev").textContent = t("深度识别 ·") + " " + name;
  $("fmGo").disabled = true;
  $("fmLog").textContent = ""; $("fmState").textContent = t("探测中（让口 →") + " esptool flash_id " + t("→ 回采）…");
  fetch("/api/board", {method:"POST", headers:{"Content-Type":"application/json"},
    body: JSON.stringify({pattern: anchorRe(name), peer})})
  .then(r => { if (!r.ok) throw r; return r.json(); })
  .then(() => {
    startFlashStream(m => {
      fmState(m.err ? "✗ " + m.err : t("✓ 识别完成，身份事实已更新"), !!m.err);
      setTimeout(() => { openDevModal(dmKey); }, 600); // 回弹详情看新事实
    });
  })
  .catch(e => { fmState("✗ " + e, true); $("fmGo").disabled = false; });
};
