// serialtap 观测面板 · ui：通用界面部件（设备 chips、toast、命令通道、卡片菜单）。

import { $, esc, t, stDotColor, keyActivate } from "./core.js";
import { devMeta, allDevKeys } from "./store.js";
import { syncLogGrid, renderLogs } from "./logs.js";
import { syncWaveGrid, waveMode, setWaveBigDev } from "./wave.js";
import { pollStatus } from "./app.js";

// —— 设备多选 chips（日志/波形两套独立选择，均持久化）——
const chipSig = {};
export function renderChips(cid, sel, storeKey){
  const el = $(cid);
  const keys = allDevKeys();
  const sig = keys.join("|") + "#" + [...sel].sort().join(",");
  if (sig === chipSig[cid]) return;
  chipSig[cid] = sig;
  el.innerHTML = "";
  if (!keys.length){ el.innerHTML = '<span class="dim">' + t("暂无设备") + '</span>'; return; }
  for (const k of keys){
    const m = devMeta(k);
    const b = document.createElement("span");
    b.className = "dchip" + (sel.has(k) ? " on" : "") + (m.state === "flashing" ? " st-flashing" : "");
    b.innerHTML = `<i class="stdot" style="background:${stDotColor(m.state)}"></i>` +
      esc((m.remote ? "⌗ " : "") + m.name + (m.remote ? " · " + m.peer : ""));
    b.title = (m.tty ? m.tty + " · " : "") + (m.state || t("状态未知"));
    b.onclick = () => {
      if (sel.has(k)) sel.delete(k); else sel.add(k);
      localStorage.setItem(storeKey, JSON.stringify([...sel]));
      renderChips(cid, sel, storeKey);
      if (cid === "logChips"){ syncLogGrid(); renderLogs(); }
      else {
        // 大图模式下点 chips：新勾上的设备直接成为大图主体，所见即所得
        if (waveMode === "big" && sel.has(k)){ setWaveBigDev(k); }
        syncWaveGrid();
      }
    };
    keyActivate(b);
    el.appendChild(b);
  }
}

// —— 卡片「更多」弹出菜单：整页只开一个，点外部/Esc 关闭 ——
export function toggleMenu(m){
  const wasOpen = !m.classList.contains("hidden");
  closeAllMenus();
  if (!wasOpen) m.classList.remove("hidden");
}
export function closeAllMenus(){
  document.querySelectorAll(".card .menu").forEach(m => m.classList.add("hidden"));
}
document.addEventListener("click", e => {
  if (!e.target.closest(".menu") && !e.target.closest(".a-more")) closeAllMenus();
});

let toastTimer = null;
export function toast(msg, ok){
  const el = $("toast");
  el.textContent = msg;
  el.style.color = ok ? "var(--teal)" : "var(--red)";
  el.classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(()=>el.classList.remove("show"), 4000);
}

const CMD_LABEL = {pause:t("暂停"), resume:t("恢复"), proxy:t("代理"), release:t("让口"), reopen:t("软重连"), reset:"USB " + t("重置"),
  "mesh-approve":t("配对批准"), "mesh-revoke":t("配对拒绝")};
// cmdRaw: 命令通道的原样 Promise（批量操作用：自己汇总结果，不逐条弹 toast）。
export function cmdRaw(c, pattern, action, extra){
  return fetch("/api/cmd", {method:"POST", headers:{"Content-Type":"application/json"},
    body: JSON.stringify(Object.assign({cmd:c, pattern:pattern||"", action:action||""}, extra||{}))}
  ).then(r=>r.json());
}
export function cmd(c, pattern, action, extra){
  return cmdRaw(c, pattern, action, extra).then(j=>{
    if (!j.ok) { toast("✗ " + (CMD_LABEL[c]||c) + t("失败:") + " " + (j.error||t("未知")), false); return; }
    let label = CMD_LABEL[c] || c;
    if (c==="proxy") label = action==="stop" ? t("代理已停止") : t("代理已启动") + (j.endpoint?" "+j.endpoint:"");
    if (c==="reset") label = "USB " + t("重置完成，采集已恢复");
    if (c==="release") label = t("已让口 5 分钟（到期自动回采）");
    toast("✓ " + label, true);
    setTimeout(pollStatus, 300);
    return j;
  }).catch(e=>{ toast(t("✗ 请求失败:") + " "+e, false); return {ok:false, error:String(e)}; });
}
