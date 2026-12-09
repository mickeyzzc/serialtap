// serialtap 观测面板 · flash：刷机/深度识别模态（上传镜像或 IDF 构建产物 → SSE 进度）。

import { $, esc, t, fmtKB, anchorRe, keyActivate } from "./core.js";
import { mesh } from "./store.js";
import { pollStatus } from "./app.js";

// —— 刷机模态：上传镜像/args → POST /api/flash → SSE 进度流 ——
// 双模式（镜像文件 / ESP-IDF flasher_args.json）+ 拖放 + 已选文件列表；
// 镜像清单由 fmBinFiles 持有（列表 ✕ 可移除），提交时打包进表单。
let fmES = null, fmBinFiles = [];
export function syncFmPeers(){
  const sel = $("fmPeer"), cur = sel.value;
  let html = '<option value="">' + t("本机") + '</option>';
  for (const p of (mesh.enabled ? mesh.peers : []))
    html += `<option value="${esc(p.name)}">${esc(p.name)}${p.state === "online" ? "" : t("（离线）")}</option>`;
  sel.innerHTML = html;
  if ([...sel.options].some(o=>o.value === cur)) sel.value = cur;
}
function setFmMode(m){
  for (const b of document.querySelectorAll("#fmMode .nv")) b.classList.toggle("on", b.dataset.m === m);
  $("fmBinsWrap").classList.toggle("hidden", m !== "bins");
  $("fmArgsWrap").classList.toggle("hidden", m !== "args");
}
for (const b of document.querySelectorAll("#fmMode .nv")){
  b.onclick = () => setFmMode(b.dataset.m);
  keyActivate(b, "tab");
}
function renderFmList(){
  const el = $("fmList");
  el.innerHTML = fmBinFiles.map((f, i) =>
    `<div class="fitem"><span>${esc(f.name)}</span><span class="fsz num">${fmtKB(f.size)}</span>` +
    `<span class="fx" data-i="${i}" title="${t("移除")}">✕</span></div>`).join("");
  el.querySelectorAll(".fx").forEach(x => { keyActivate(x); x.onclick = () => {
    fmBinFiles.splice(+x.dataset.i, 1); renderFmList();
  };});
  $("fmOffsets").placeholder = JSON.stringify(fmBinFiles.map(() => "0x0")) || '["0x0"]';
}
function wireDrop(zone, input, onFiles){
  zone.onclick = () => input.click();
  zone.ondragover = e => { e.preventDefault(); zone.classList.add("over"); };
  zone.ondragleave = () => zone.classList.remove("over");
  zone.ondrop = e => {
    e.preventDefault(); zone.classList.remove("over");
    if (e.dataTransfer && e.dataTransfer.files.length) onFiles(e.dataTransfer.files);
  };
}
wireDrop($("fmDrop"), $("fmBins"), files => {
  fmBinFiles = fmBinFiles.concat(Array.from(files));
  renderFmList();
});
$("fmBins").onchange = () => {
  fmBinFiles = fmBinFiles.concat(Array.from($("fmBins").files || []));
  $("fmBins").value = ""; renderFmList();
};
wireDrop($("fmArgsDrop"), $("fmArgs"), files => {
  if (files.length) { $("fmArgs").files = files; renderFmArgs(); }
});
$("fmArgs").onchange = renderFmArgs;
function renderFmArgs(){
  const f = ($("fmArgs").files || [])[0];
  $("fmArgsList").innerHTML = f
    ? `<div class="fitem"><span>${esc(f.name)}</span><span class="fsz num">${fmtKB(f.size)}</span>` +
      `<span class="fx" title="${t("移除")}">✕</span></div>`
    : "";
  const fx = $("fmArgsList").querySelector(".fx");
  if (fx){ keyActivate(fx); fx.onclick = () => { $("fmArgs").value = ""; renderFmArgs(); }; }
}
export function openFlash(name, peer){
  $("fmDev").textContent = name ? "· " + name : "";
  $("fmPattern").value = name ? anchorRe(name) : "";
  $("fmPeer").value = peer || "";
  $("fmLog").textContent = ""; $("fmState").textContent = ""; $("fmGo").disabled = false;
  fmBinFiles = []; renderFmList();
  $("fmArgs").value = ""; renderFmArgs();
  setFmMode("bins");
  $("flashModal").classList.remove("hidden");
}
export function fmState(msg, bad){ $("fmState").textContent = msg; $("fmState").style.color = bad ? "var(--red)" : "var(--dim)"; }
export function fmAppend(line){
  const el = $("fmLog");
  el.textContent += line + "\n";
  if (el.scrollHeight - el.scrollTop - el.clientHeight < 60) el.scrollTop = el.scrollHeight;
}
$("fmClose").onclick = () => { $("flashModal").classList.add("hidden"); if (fmES){ fmES.close(); fmES = null; } };
$("fmGo").onclick = () => {
  const fd = new FormData();
  const pattern = $("fmPattern").value.trim();
  if (!pattern) { fmState(t("设备正则必填"), true); return; }
  fd.append("pattern", pattern);
  const peer = $("fmPeer").value;
  if (peer) fd.append("peer", peer);
  const args = ($("fmArgs").files || [])[0];
  if (args && !$("fmArgsWrap").classList.contains("hidden")) {
    fd.append("args_file", args, args.name || "flasher_args.json");
  } else {
    if (!fmBinFiles.length) { fmState(t("先选镜像文件或") + " flasher_args.json", true); return; }
    for (const f of fmBinFiles) fd.append("bins", f, f.name);
    const off = $("fmOffsets").value.trim();
    if (off) fd.append("offsets", off);
  }
  const fnames = (args && !$("fmArgsWrap").classList.contains("hidden")) ? [args.name || "flasher_args.json"] : fmBinFiles.map(f => f.name);
  if (!confirm(t("确认刷写：") + (peer ? peer + " · " : "") + pattern + "\n" + fnames.join(", "))) return;
  $("fmGo").disabled = true; fmState(peer ? t("上传中（随后经加密信道推送到") + " " + peer + "）…" : t("上传中…"));
  // X-serialtap: 1 = 防 CSRF 自定义头（multipart 简单请求可绕过 CORS 预检，
  // 服务端 /api/flash 校验此头；同源 fetch 本就带不上风险）
  fetch("/api/flash", {method:"POST", headers:{"X-serialtap":"1"}, body:fd}).then(r=>{
    if (!r.ok) return r.text().then(t=>Promise.reject(t));
  }).then(()=>{
    fmState((peer ? t("远端") + " " + peer + " " + t("刷写中（让口 →") + " esptool " + t("→ 回采）…") : t("刷写中（让口 →") + " esptool " + t("→ 回采）…")));
    startFlashStream(m => {
      fmState(m.err ? "✗ " + m.err : t("✓ 刷写完成，已恢复采集"), !!m.err);
      setTimeout(pollStatus, 500);
    });
  }).catch(e=>{ fmState("✗ " + e, true); $("fmGo").disabled = false; });
};
// startFlashStream: 订阅刷机/识别进度 SSE（单任务槽，重复调用先关旧流）。
// onDone 由调用方决定完成态文案与后续动作（刷机=回采状态，识别=回弹身份详情）。
export function startFlashStream(onDone){
  if (fmES) fmES.close();
  fmES = new EventSource("/api/flash/stream");
  fmES.onmessage = ev => {
    let m; try { m = JSON.parse(ev.data); } catch { return; }
    if (m.line) fmAppend(m.line);
    if (m.done){
      fmES.close(); fmES = null; $("fmGo").disabled = false;
      onDone(m);
    }
  };
}
