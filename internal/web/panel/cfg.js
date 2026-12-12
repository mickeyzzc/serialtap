// serialtap 观测面板 · cfg：运行配置速览（只读，/api/config）。

import { $, esc, t } from "./core.js";
import { cfgInfo, setCfgInfo } from "./store.js";

// —— 运行配置速览（只读）：/api/config（cli 层组装脱敏；端点缺失 = 入口隐藏）——
// 面板不提供写配置：改配置 = 编辑 config.json + 重启守护，这里只做"看得见"。
// cfgInfo 声明在文件头部状态区（renderMesh 的"本机"行也读它）。
function cfgEsc(v){
  if (v === undefined || v === null || v === "") return '<span class="muted">—</span>';
  return esc(String(v));
}
function cfgRow(label, val){
  return `<div class="cfgrow"><span class="ck1">${label}</span><span class="cfgval">${val}</span></div>`;
}
function cfgGroups(){
  const c = cfgInfo || {}, m = c.mesh || {};
  const off = '<span class="muted">' + t("关") + '</span>';
  const extraN = (c.signatures_extra || []).length;
  const val = m.authority_fp ? cfgEsc(m.authority_fp) + (m.authority_key ? t("（本机持钥）") : "") : off;
  return `
    <div class="cgroup"><div class="cgt">${t("日志与留存")}</div>
      ${cfgRow(t("日志根目录 root"), cfgEsc(c.root))}
      ${cfgRow(t("轮转 rotate_max_mb"), c.rotate_mb ? c.rotate_mb + " MB" : cfgEsc(c.rotate_mb))}
      ${cfgRow(t("保留 retention_days"), c.retention_days > 0 ? c.retention_days + " " + t("天") : t("永久"))}
      ${cfgRow(t("波特率 baud"), cfgEsc(c.baud))}
      ${cfgRow(t("轮询 poll_interval_ms"), cfgEsc(c.poll_ms))}
      ${cfgRow(t("静默看门狗"), c.silent_reopen_s > 0 ? c.silent_reopen_s + " s" : off + t("（默认关——误开会让安静板复位循环）"))}
      ${cfgRow(t("断线重连退避"), (c.reopen_min_s||0) + "s ~ " + (c.reopen_max_s||0) + "s")}
    </div>
    <div class="cgroup"><div class="cgt">${t("刷机编排")}</div>
      ${cfgRow("esptool", c.esptool ? cfgEsc(c.esptool) : '<span class="muted">' + t("自动发现 PATH/Espressif 环境") + '</span>')}
      ${cfgRow(t("刷机波特率 flash_baud"), c.flash_baud > 0 ? cfgEsc(c.flash_baud) : '<span class="muted">' + t("esptool 默认") + '</span>')}
      ${cfgRow(t("单台超时 flash_timeout_s"), c.flash_timeout_s > 0 ? c.flash_timeout_s + " s" : t("不限时"))}
      ${cfgRow(t("透传过滤 proxy_tap_exclude"), cfgEsc(c.proxy_tap_exclude))}
      ${cfgRow("DTR " + t("保持规则"), (c.dtr_hold || []).length ? cfgEsc((c.dtr_hold || []).join("  ")) : '<span class="muted">' + t("默认全释放") + '</span>')}
    </div>
    <div class="cgroup"><div class="cgt">${t("事件与命名")}</div>
      ${cfgRow(t("内建签名"), (c.builtin_signatures || 0) + " " + t("条") + (extraN ? " + " + extraN + " " + t("条自定义") : ""))}
      ${extraN ? cfgRow(t("自定义签名"), cfgEsc((c.signatures_extra || []).join("  "))) : ""}
      ${(c.names || []).length ? cfgRow(t("命名规则 names"), cfgEsc((c.names || []).join("  "))) : ""}
      ${(c.exclude || []).length ? cfgRow(t("排除规则 exclude"), cfgEsc((c.exclude || []).join("  "))) : ""}
      ${Object.keys(c.elf_map || {}).length ? cfgRow("elf_map", cfgEsc(Object.entries(c.elf_map).map(([k2, v2]) => k2 + " → " + v2).join("  "))) : ""}
    </div>
    <div class="cgroup"><div class="cgt">mesh ${t("多机互联")}</div>
      ${cfgRow(t("状态"), m.enabled ? t("已启用") : off)}
      ${m.enabled ? cfgRow(t("节点名"), m.name ? cfgEsc(m.name) : '<span class="muted">' + t("主机名") + '</span>') : ""}
      ${m.enabled ? cfgRow(t("端口 mesh_port"), cfgEsc(m.port)) : ""}
      ${m.enabled ? cfgRow(t("本节点接入权限"), m.access === "ro" ? t("只读 ro") : t("读写 rw")) : ""}
      ${m.enabled ? cfgRow(t("配对"), m.auto_approve ? t("同密钥自动批准") : t("需手动批准（mesh pair/approve）")) : ""}
      ${m.enabled ? cfgRow(t("新 peer 默认"), m.new_peer_access === "ro" ? t("只读 ro") : t("可写 rw")) : ""}
      ${m.enabled && m.auto_approve ? cfgRow(t("自动批准授予"), m.auto_approve_access ? (m.auto_approve_access === "ro" ? t("只读 ro") : t("可写 rw")) : t("跟随新 peer 默认")) : ""}
      ${m.enabled ? cfgRow(t("静态种子"), (m.peers || []).length ? cfgEsc((m.peers || []).join("  ")) : '<span class="muted">—</span>') : ""}
      ${m.enabled ? cfgRow(t("最高权限节点"), val) : ""}
      ${m.enabled ? cfgRow("key " + t("指纹"), cfgEsc(m.key_fp)) : ""}
    </div>
    <div id="cfgFoot">serialtap v${cfgEsc(c.version)} · ${t("Web 面板")} ${cfgEsc(c.web_addr)} · ${t("控制 socket")} ${cfgEsc(c.control_socket)}${c.config_file ? "<br>" + t("配置文件") + " " + cfgEsc(c.config_file) + " · " + t("修改后需重启守护生效") : ""}</div>`;
}
function renderCfgQuick(){
  const panel = $("cfgPanel");
  if (!cfgInfo){ panel.style.display = "none"; return; }
  panel.style.display = "";
  const c = cfgInfo, m = c.mesh || {};
  const rows = [
    [t("日志目录"), String(c.root || "—")],
    [t("波特率 / 轮询"), (c.baud||0) + " / " + (c.poll_ms||0) + "ms"],
    [t("轮转 / 保留"), (c.rotate_mb||0) + "MB / " + (c.retention_days > 0 ? c.retention_days + " " + t("天") : t("永久"))],
    ["mesh", m.enabled ? (m.name || "?") + " · " + (m.port||"") : t("关闭")],
    ["esptool", c.esptool || t("自动发现")],
    ["serialtap", "v" + (c.version || "—")],
  ];
  $("cfgQuick").innerHTML = rows.map(([k2, v2]) =>
    `<div class="cfgrow"><span class="ck1">${k2}</span><span class="ck2" title="${esc(v2)}">${esc(v2)}</span></div>`).join("");
}
function loadCfg(){
  fetch("/api/config").then(r=>r.json()).then(j=>{
    if (j && j.ok && j.config){
      setCfgInfo(j.config);
      renderCfgQuick();
    } else {
      setCfgInfo(null);
      $("btnConfig").classList.add("hidden");
    }
  }).catch(() => { $("btnConfig").classList.add("hidden"); });
}
export function openCfg(){
  const m = $("cfgModal");
  if (!m.classList.contains("hidden")){ m.classList.add("hidden"); return; }
  if (cfgInfo) $("cfgBody").innerHTML = cfgGroups();
  m.classList.remove("hidden");
}
$("btnConfig").onclick = openCfg;
$("cfgMore").onclick = openCfg;
$("cfgClose").onclick = () => $("cfgModal").classList.add("hidden");
loadCfg();
