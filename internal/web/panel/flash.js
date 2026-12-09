// serialtap 观测面板 · flash：刷机/深度识别模态（上传镜像或 IDF 构建产物 → SSE 进度）。
// 支持单台与批量：批量按设备所属 mesh 节点分组，逐组顺序刷写（守护同一时间只有一个任务槽）。

import { $, esc, t, fmtKB, anchorRe, keyActivate } from "./core.js";
import { mesh } from "./store.js";
import { pollStatus } from "./app.js";

let fmES = null, fmBinFiles = [], batchKeys = null;
export function syncFmPeers(){
  const sel = $("fmPeer"), cur = sel.value;
  let html = '<option value="">' + t("本机") + '</option>';
  for (const p of (mesh.enabled ? mesh.peers : []))
    html += `<option value="${esc(p.name)}">${esc(p.name)}${p.state === "online" ? "" : t("（离线）")}</option>`;
  sel.innerHTML = html;
  if ([...sel.options].some(o => o.value === cur)) sel.value = cur;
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
wireDrop($("fmDrop"), $("fmBins"), files => { fmBinFiles = fmBinFiles.concat(Array.from(files)); renderFmList(); });
$("fmBins").onchange = () => { fmBinFiles = fmBinFiles.concat(Array.from($("fmBins").files || [])); $("fmBins").value = ""; renderFmList(); };
wireDrop($("fmArgsDrop"), $("fmArgs"), files => { if (files.length){ $("fmArgs").files = files; renderFmArgs(); } });
$("fmArgs").onchange = renderFmArgs;
function renderFmArgs(){
  const f = ($("fmArgs").files || [])[0];
  $("fmArgsList").innerHTML = f
    ? `<div class="fitem"><span>${esc(f.name)}</span><span class="fsz num">${fmtKB(f.size)}</span><span class="fx" title="${t("移除")}">✕</span></div>`
    : "";
  const fx = $("fmArgsList").querySelector(".fx");
  if (fx){ keyActivate(fx); fx.onclick = () => { $("fmArgs").value = ""; renderFmArgs(); }; }
}
// openFlash: 单台（name/peer）或批量（opts.batch = 设备键数组，含 \"peer/name\" 形态）。
export function openFlash(name, peer, opts){
  batchKeys = (opts && opts.batch && opts.batch.length) ? opts.batch.slice() : null;
  $("fmLog").textContent = ""; $("fmState").textContent = ""; $("fmGo").disabled = false;
  fmBinFiles = []; renderFmList();
  $("fmArgs").value = ""; renderFmArgs();
  setFmMode("bins");
  $("fmAll").checked = false;
  $("fmPeer").disabled = !!batchKeys;
  $("fmPattern").disabled = !!batchKeys;
  $("fmBatchInfo").classList.toggle("hidden", !batchKeys);
  $("fmAllRow").classList.toggle("hidden", !batchKeys);
  if (batchKeys){
    $("fmDev").textContent = "· " + batchKeys.length + " " + t("台（批量）");
    $("fmPattern").value = "";
    $("fmBatchInfo").textContent = t("批量目标：") + batchKeys.join(", ") + " · " +
      t("按设备所属节点分组，逐组刷写（同一时间只有一个刷写任务）。勾选「该节点全部设备」则每组刷该节点全部设备。");
  } else {
    $("fmDev").textContent = name ? "· " + name : "";
    $("fmPattern").value = name ? anchorRe(name) : "";
    $("fmPeer").value = peer || "";
    $("fmBatchInfo").textContent = "";
  }
  $("flashModal").classList.remove("hidden");
}
export function fmState(msg, bad){ $("fmState").textContent = msg; $("fmState").style.color = bad ? "var(--red)" : "var(--dim)"; }
export function fmAppend(line){
  const el = $("fmLog");
  el.textContent += line + "\n";
  if (el.scrollHeight - el.scrollTop - el.clientHeight < 60) el.scrollTop = el.scrollHeight;
}
$("fmClose").onclick = () => { $("flashModal").classList.add("hidden"); if (fmES){ fmES.close(); fmES = null; } };
$("fmAll").onchange = () => { $("fmPattern").disabled = $("fmAll").checked || !!batchKeys; };

// buildForm: 校验并打包一次刷写请求（同一份文件可在多个请求里复用）。
function buildForm(pattern, peer, all){
  if (!pattern) throw new Error(t("设备正则必填"));
  const fd = new FormData();
  fd.append("pattern", pattern);
  if (peer) fd.append("peer", peer);
  if (all) fd.append("all", "true");
  const args = ($("fmArgs").files || [])[0];
  if (args && !$("fmArgsWrap").classList.contains("hidden")){
    fd.append("args_file", args, args.name || "flasher_args.json");
  } else {
    if (!fmBinFiles.length) throw new Error(t("先选镜像文件或") + " flasher_args.json");
    for (const f of fmBinFiles) fd.append("bins", f, f.name);
    const off = $("fmOffsets").value.trim();
    if (off) fd.append("offsets", off);
  }
  return fd;
}
// waitStream: 订阅进度流直到 done（返回末帧，含 err）。任务槽是单例，
// 一批里的每个请求都等上一组结束后再发。
function waitStream(){
  return new Promise(resolve => {
    if (fmES) fmES.close();
    fmES = new EventSource("/api/flash/stream");
    fmES.onmessage = ev => {
      let m; try { m = JSON.parse(ev.data); } catch { return; }
      if (m.line) fmAppend(m.line);
      if (m.done){ fmES.close(); fmES = null; resolve(m); }
    };
  });
}
async function runOne(fd){
  const r = await fetch("/api/flash", {method:"POST", headers:{"X-serialtap":"1"}, body:fd});
  if (!r.ok) throw new Error(await r.text());
  return waitStream();
}
function groups(){
  const g = new Map();
  for (const k of batchKeys){
    const i = k.indexOf("/");
    const peer = i < 0 ? "" : k.slice(0, i), name = i < 0 ? k : k.slice(i + 1);
    if (!g.has(peer)) g.set(peer, []);
    g.get(peer).push(name);
  }
  return g;
}
const reEsc = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
async function runBatch(){
  const all = $("fmAll").checked;
  $("fmGo").disabled = true;
  let ok = 0, fail = 0;
  for (const [peer, names] of groups()){
    fmAppend("── " + (peer || t("本机")) + " · " + (all ? t("全部设备") : names.join(", ")) + " ──");
    let fd;
    try {
      fd = buildForm(all ? ".*" : "^(?:" + names.map(reEsc).join("|") + ")$", peer, all);
    } catch(e){ fmState("✗ " + e.message, true); fail += names.length; continue; }
    fmState((peer ? t("远端") + " " + peer + " · " : "") + t("刷写中（让口 →") + " esptool " + t("→ 回采）…"));
    try {
      const m = await runOne(fd);
      if (m.err){ fail += names.length; fmState("✗ " + m.err, true); }
      else ok += names.length;
    } catch(e){ fail += names.length; fmState("✗ " + e, true); }
  }
  $("fmGo").disabled = false;
  fmState((fail ? "△ " : "✓ ") + t("批量刷写结束：") + ok + " " + t("成功") + " · " + fail + " " + t("失败"), fail > 0);
  setTimeout(pollStatus, 500);
}
$("fmGo").onclick = () => {
  if (batchKeys){ runBatch(); return; }
  const peer = $("fmPeer").value;
  let fd;
  try { fd = buildForm($("fmPattern").value.trim(), peer, false); }
  catch(e){ fmState("✗ " + e.message, true); return; }
  const args = ($("fmArgs").files || [])[0];
  const fnames = (args && !$("fmArgsWrap").classList.contains("hidden")) ? [args.name || "flasher_args.json"] : fmBinFiles.map(f => f.name);
  if (!confirm(t("确认刷写：") + (peer ? peer + " · " : "") + $("fmPattern").value.trim() + "\n" + fnames.join(", "))) return;
  $("fmGo").disabled = true;
  fmState(peer ? t("上传中（随后经加密信道推送到") + " " + peer + "）…" : t("上传中…"));
  runOne(fd).then(m => {
    fmState(m.err ? "✗ " + m.err : t("✓ 刷写完成，已恢复采集"), !!m.err);
    setTimeout(pollStatus, 500);
  }).catch(e => { fmState("✗ " + e, true); $("fmGo").disabled = false; });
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
