// serialtap 观测面板 · onboard：首次安装与使用引导。四步检查实时状态，
// 引导可随时从头部「指南」或总览清单重开；完成/跳过后不再自动弹出。

import { $, esc, t } from "./core.js";
import { status, mesh, daemonOK, logSel } from "./store.js";

const KEY = "st_onboarded";
export function isOnboarded(){ return localStorage.getItem(KEY) === "1"; }
export function markOnboarded(){ localStorage.setItem(KEY, "1"); }
function devCount(){
  let n = status.devices.length;
  if (mesh.enabled) for (const p of mesh.peers) n += (p.devices || []).length;
  return n;
}
function steps(){
  const n = devCount();
  return [
    {ok: daemonOK, title: t("启动守护"), body: t("面板本身是静态页面，数据全部来自本机守护。终端运行 serialtap run（或双击托盘程序），默认监听 http://127.0.0.1:8801/。"),
      live: daemonOK ? t("✓ 已连接守护") : t("✗ 守护不可达：先运行 serialtap run"), code: "serialtap run"},
    {ok: n > 0, title: t("接入设备"), body: t("插上 USB 串口板，守护会自动发现并持续采集。远程设备通过 mesh 自动汇总，不需要单独接。"),
      live: n > 0 ? "✓ " + n + " " + t("台设备已发现") : t("○ 还没有设备：检查驱动与串口"), code: "serialtap status"},
    {ok: logSel.size > 0, title: t("打开实时日志"), body: t("在日志页勾选设备即可多机并排或合并查看；设备页每一行也有「日志」按钮。所有设备都在后台持续缓冲，切换页面不丢数据。"),
      live: logSel.size > 0 ? "✓ " + logSel.size + " " + t("台已勾选") : t("○ 尚未勾选设备"), code: "serialtap attach COM5"},
    {ok: isOnboarded(), title: t("用问题中心发现问题"), body: t("总览页的问题中心聚合守护不可达、设备静默/反复重开、mesh 离线、待授权配对与崩溃事件；每条都带证据行和一键动作，点击即可修复或跳到现场。"),
      live: t("● 随时可以从头部「指南」重开"), code: ""},
  ];
}
function renderOb(){
  const list = steps();
  $("obSteps").innerHTML = list.map((s, i) => `
    <div class="obstep">
      <div class="obn">${s.ok ? "✓" : i + 1}</div>
      <div>
        <div class="obt">${i + 1} · ${esc(s.title)}</div>
        <div class="obd">${esc(s.body)}</div>
        ${s.live ? `<span class="oblive ${s.ok ? "ok" : ""}">${esc(s.live)}</span>` : ""}
        ${s.code ? `<div class="obd" style="margin-top:6px"><code>${esc(s.code)}</code></div>` : ""}
      </div>
    </div>`).join("");
}
export function openOnboard(){
  renderOb();
  $("onboardModal").classList.remove("hidden");
}
$("obClose").onclick = () => $("onboardModal").classList.add("hidden");
$("obDone").onclick = () => { markOnboarded(); $("onboardModal").classList.add("hidden"); };
$("obSkip").onclick = () => { markOnboarded(); $("onboardModal").classList.add("hidden"); };
$("btnGuide").onclick = openOnboard;
// 打开时若状态已变（设备接入等），引导里的实时行跟着更新
setInterval(() => { if (!$("onboardModal").classList.contains("hidden")) renderOb(); }, 3000);
