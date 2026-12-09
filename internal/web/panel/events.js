// serialtap 观测面板 · events：事件时间线与事件 KPI 统计。

import { $, esc, t, HIT } from "./core.js";
import { setEvStats } from "./store.js";
import { updateKpis } from "./overview.js";

// —— 事件时间线（仪表盘）：30 分钟窗口内每设备一行泳道，签名命中彩色刻度，
// 悬停看原文；同一份数据顺带统计 KPI 事件数 ——
const TL_WIN = 30*60*1000;
function tlClass(line){
  if (/\[(reset-banner|guru-meditation|backtrace|panic|watchdog|abort|assert)\]/i.test(line)) return "err";
  if (/\[board-swap\]/i.test(line)) return "swap";
  if (/\[(esp-log-error|lwip-accept-err|probe-failed)\]/i.test(line) || /error|fail/i.test(line)) return "warn";
  if (/\[collector /.test(line)) return "life";
  return "warn";
}
function pollEvents(){
  fetch("/api/events").then(r=>r.json()).then(list=>{
    const now = Date.now(), tl = $("tl");
    const st = {total: 0, err: 0, crit: 0, life: 0};
    if (!list || !list.length || list.every(g => !g.lines || !g.lines.length)){
      tl.innerHTML = '<div class="dim" style="padding:4px 0">' + t("暂无事件") + '</div>';
    } else {
      let html = '<div class="tl-legend"><span><i style="background:var(--red)"></i>' + t("崩溃/复位") + '</span>' +
        '<span><i style="background:var(--amber)"></i>' + t("错误") + '</span>' +
        '<span><i style="background:var(--blue)"></i>' + t("生命周期") + '</span>' +
        '<span><i style="background:#d2a8ff"></i>' + t("换板") + '</span>' +
        '<span class="dim" style="margin-left:auto">' + t("近 30 分钟") + '</span></div>';
      for (const g of list){
        const ticks = [];
        for (const l of (g.lines || [])){
          const m = /^\[(\d{4}-\d{2}-\d{2}) (\d{2}:\d{2}:\d{2})\.(\d{3})\]/.exec(l);
          if (!m) continue;
          const t = new Date(m[1] + "T" + m[2] + "." + m[3]).getTime();
          const age = now - t;
          if (age < 0 || age > TL_WIN) continue;
          const cls = tlClass(l);
          st.total++;
          if (cls === "err") st.crit++;
          else if (cls === "life") st.life++;
          else if (cls === "swap") { /* 换板只计总数，不算错误 */ }
          else st.err++;
          const x = Math.max(0, Math.min(99.5, (1 - age/TL_WIN)*100));
          ticks.push(`<div class="tl-tick ${cls}" style="left:${x}%" title="${esc(l.slice(1, 160))}"></div>`);
        }
        html += `<div class="tl-row"><span class="tl-dev">${esc(g.device)}</span><div class="tl-track">${ticks.join("")}</div></div>`;
      }
      tl.innerHTML = html;
    }
    setEvStats(st);
    updateKpis();
    const el = $("events");
    if (!list || !list.length){ el.innerHTML = '<div class="dim" style="padding:12px">' + t("暂无事件") + '</div>'; return; }
    el.innerHTML = list.map(g =>
      `<div class="ev-dev">▸ ${esc(g.device)}</div>` +
      (g.lines || []).slice(-30).map(l =>
        `<div class="ev-line${HIT.test(l)?" hit":""}">${esc(l)}</div>`).join("")
    ).join("");
  }).catch(()=>{});
}
setInterval(pollEvents, 5000); pollEvents();
