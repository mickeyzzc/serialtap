// serialtap 观测面板 · mesh：配对与权限中心
// 数据来源：/api/mesh/status（在线 peer 聚合）+ /api/cmd mesh-admin（配对表/authority）。
import { $, esc, t } from "./core.js";
import { mesh, meshAdmin, setMeshAdmin } from "./store.js";
import { cmdRaw, toast } from "./ui.js";

let codeInit = false;

// refreshMeshAdmin: 拉一次配对表与 authority 状态并重绘。
export function refreshMeshAdmin(){
  return cmdRaw("mesh-admin", "", "").then(j => {
    if (j && j.ok){
      setMeshAdmin({pairs: j.pairs || [], authority: j.authority || null, self: j.self || null});
      renderMeshAdmin();
    }
  }).catch(() => {});
}

function pairOf(id){
  return (meshAdmin.pairs || []).find(x => x.id === id);
}

function rows(){
  const out = [];
  const self = meshAdmin.self;
  if (self) out.push({id: self.id, name: self.name, addr: t("本机"), state: "online", access: self.access, self: true});
  for (const p of (mesh.peers || [])){
    out.push({id: p.id, name: p.name, addr: p.addr, state: p.state, access: p.access,
      auth: p.auth, peerAuthed: p.peer_authed, peerAuthedKnown: p.peer_authed_known, latency: p.latency_ms, err: p.err});
  }
  for (const pr of (meshAdmin.pairs || [])){
    if (pr.id && !out.some(r => r.id === pr.id) && pr.state !== "revoked")
      out.push({id: pr.id, name: pr.name, addr: pr.addr, state: "offline", pairState: pr.state});
  }
  return out;
}

function stateChip(state){
  const map = {approved: ["collecting", t("已批准")], pending: ["paused", t("待授权")], revoked: ["flashing", t("已拒绝")], "not-approved": ["paused", t("未批准")]};
  const hit = map[state];
  if (!hit) return `<span class="chip">${t("未授权")}</span>`;
  return `<span class="chip ${esc(hit[0])}">${esc(hit[1])}</span>`;
}

function accBadge(acc){
  if (!acc) return "";
  return `<span class="chip" title="${t("该节点声明的接入级别")}">${acc === "ro" ? t("只读") : t("可写")}</span>`;
}

function act(promise, okMsg){
  return promise.then(j => {
    if (!j || !j.ok){ toast("✗ " + ((j && j.error) || t("失败")), false); return j; }
    toast("✓ " + (okMsg || j.line || t("完成")), true);
    refreshMeshAdmin();
    return j;
  }).catch(e => toast("✗ " + e, false));
}

function doApprove(id, access){
  return act(cmdRaw("mesh-approve", id, "", {access}), t("已批准") + " " + id);
}
function doRevoke(id){
  return act(cmdRaw("mesh-revoke", id, ""), t("已撤销") + " " + id);
}

function renderAuth(){
  const el = $("meshAuthCard");
  const a = meshAdmin.authority;
  if (!a || !a.configured){
    el.innerHTML = `<div class="meshAuthRow dim">${t("未配置最高权限节点")} · <code>serialtap mesh authority init</code> ${t("生成密钥并把公钥写入各节点配置")}</div>`;
    $("meshPolicyPanel").style.display = "none";
    return;
  }
  el.innerHTML = `<div class="meshAuthRow">
    <span class="chip ${a.is_authority ? "collecting" : ""}">${a.is_authority ? t("本机是最高权限节点") : t("仅 pin · 本机不是 authority")}</span>
    <span class="dim">${t("指纹")} <code>${esc(a.fingerprint || "?")}</code></span>
    <span class="dim">epoch <b class="num">${esc(String(a.epoch || 0))}</b></span>
    ${a.applied_at ? `<span class="dim">${t("最近应用")} ${esc(new Date(a.applied_at).toLocaleString())}</span>` : ""}
    ${a.is_authority ? `<button class="btn sm" id="meshAuthPush" style="margin-left:auto">${t("推送策略")}</button>` : ""}
  </div>`;
  const push = $("meshAuthPush");
  if (push) push.onclick = () => act(cmdRaw("mesh-authority", "", "push"), t("策略已推送"));
  $("meshPolicyPanel").style.display = a.is_authority ? "" : "none";
  if (a.is_authority) renderPolicy();
}

function renderPending(){
  const el = $("meshPendingBox");
  const pend = (meshAdmin.pairs || []).filter(p => p.state === "pending");
  if (!pend.length){ el.innerHTML = ""; return; }
  const html = pend.map(p => `<div class="mdev" data-pid="${esc(p.id)}">
      <b class="mname">${esc(p.name || "?")}</b>
      <span class="dim">${esc(p.id)} · @${esc(p.addr || "?")}</span>
      <span class="macts">
        <select class="macc"><option value="ro">${t("只读")}</option><option value="rw">${t("可写")}</option></select>
        <button data-a="ok">${t("批准")}</button>
        <button data-a="no" class="danger">${t("拒绝")}</button>
      </span></div>`).join("");
  el.innerHTML = `<div class="meshPendingBar">
    <div class="hd2"><b>${t("待授权请求")} · ${pend.length}</b>
      <span class="dim">${t("同密钥节点请求接入；批准后它可远程执行操作")}</span>
      <button class="btn sm" id="meshApproveAll" style="margin-left:auto">${t("全部批准")}</button></div>
    ${html}
  </div>`;
  $("meshApproveAll").onclick = () => {
    const jobs = pend.map(p => cmdRaw("mesh-approve", p.id, "", {access: "rw"}));
    Promise.all(jobs).then(rs => {
      const bad = rs.filter(x => !x.ok).length;
      toast(bad ? "✗ " + bad + " " + t("个失败") : "✓ " + t("全部批准"), !bad);
      refreshMeshAdmin();
    });
  };
  el.querySelectorAll(".mdev[data-pid]").forEach(dv => {
    const id = dv.dataset.pid;
    dv.querySelector('[data-a="ok"]').onclick = () => doApprove(id, dv.querySelector(".macc").value);
    dv.querySelector('[data-a="no"]').onclick = () => doRevoke(id);
  });
}

function renderMatrix(){
  const el = $("meshMatrix");
  const rs = rows();
  if (!rs.length){
    el.innerHTML = `<div class="dim pad-sm">${t("mesh 未启用或没有节点")}</div>`;
    return;
  }
  const html = rs.map(r => {
    const pe = pairOf(r.id);
    const mine = r.self ? "self" : (pe ? pe.state : (r.auth || "none"));
    const peer = r.self ? "self" : r.peerAuthedKnown ? (r.peerAuthed ? "approved" : "not-approved") : "unknown";
    const tag = r.self
      ? `<span class="chip collecting">${t("本机")}</span>`
      : `<span class="chip ${r.state === "online" ? "collecting" : "paused"}">${esc(r.state || "?")}</span>`;
    const val = r.self ? "—" : accBadge(r.access) + " " + (peer === "unknown" ? `<span class="chip">${t("未知")}</span>` : stateChip(peer));
    const label = r.self ? "—" : stateChip(mine) + " " + accBadge(pe && pe.access);
    const k2 = r.self ? "" : `<select class="macc"><option value="ro">${t("只读")}</option><option value="rw">${t("可写")}</option></select>
      <button data-a="ok">${t("批准")}</button>
      ${mine !== "none" ? `<button data-a="no" class="danger">${t("撤销")}</button>` : ""}`;
    return `<div class="meshTbl" data-id="${esc(r.id || "")}">
        <span class="mnode"><b>${esc(r.name || "?")}</b><span class="dim"> ${esc(r.id || "")}</span></span>
        <span class="dim">${esc(r.addr || "")}</span>
        <span>${tag}${r.latency ? `<span class="dim num"> ${esc(String(r.latency))}ms</span>` : ""}</span>
        <span>${val}</span>
        <span>${label}</span>
        <span class="macts">${k2}</span>
      </div>`;
  }).join("");
  el.innerHTML = `<div class="meshTblWrap">
    <div class="meshTbl hdrow"><span>${t("节点")}</span><span>${t("地址")}</span><span>${t("状态")}</span><span>${t("它对我是")}</span><span>${t("我对它是")}</span><span>${t("操作")}</span></div>
    ${html}
  </div>`;
  el.querySelectorAll(".meshTbl[data-id]").forEach(row => {
    const id = row.dataset.id;
    if (!id) return;
    const ok = row.querySelector('[data-a="ok"]');
    if (ok) ok.onclick = () => doApprove(id, row.querySelector(".macc").value);
    const no = row.querySelector('[data-a="no"]');
    if (no) no.onclick = () => doRevoke(id);
  });
}

function renderPolicy(){
  const el = $("meshPolicyBox");
  const prev = {
    approver: $("apApprover") ? $("apApprover").value : "",
    peer: $("apPeer") ? $("apPeer").value : "",
    access: $("apAccess") ? $("apAccess").value : "ro",
  };
  const rs = rows().filter(r => r.id);
  const opts = (sel) => rs.map(r => `<option value="${esc(r.id)}"${sel === r.id ? " selected" : ""}>${esc(r.name || "?")} (${esc(r.id)})</option>`).join("");
  const selfID = meshAdmin.self ? meshAdmin.self.id : (rs[0] && rs[0].id) || "";
  const approver = prev.approver || selfID;
  const peer = prev.peer || (rs.find(r => r.id !== approver) || {}).id || approver;
  const html = opts(approver);
  const tag = opts(peer);
  el.innerHTML = `<div class="meshPolicyForm">
    <label>${t("授权方")}<input id="apApprover" list="apApproverList" value="${esc(approver)}"><datalist id="apApproverList">${html}</datalist></label>
    <label>${t("被授权方")}<input id="apPeer" list="apPeerList" value="${esc(peer)}"><datalist id="apPeerList">${tag}</datalist></label>
    <label>${t("接入级别")}<select id="apAccess">
      <option value="ro"${prev.access === "ro" ? " selected" : ""}>${t("只读 ro")}</option></select></label>
      <option value="rw"${prev.access === "rw" ? " selected" : ""}>${t("可写 rw")}</option></select></label>
    <button class="btn sm primary" id="apGrant">${t("批准")}</button>
    <button class="btn sm danger" id="apRevoke">${t("撤销")}</button>
  </div>
  <div class="dim fnote">${t("策略由 authority 签名广播；各节点只执行涉及自己的动作，epoch 单调递增，旧策略会被拒绝。")}</div>`;
  $("apGrant").onclick = () => act(cmdRaw("mesh-authority", $("apApprover").value, "grant",
    {target: $("apPeer").value, access: $("apAccess").value}), t("策略已签发"));
  $("apRevoke").onclick = () => act(cmdRaw("mesh-authority", $("apApprover").value, "revoke",
    {target: $("apPeer").value}), t("撤销策略已签发"));
}

function initCodeBox(){
  if (codeInit) return;
  codeInit = true;
  const el = $("meshCodeBox");
  el.innerHTML = `<div class="meshCodeRow">
      <button class="btn sm" id="mcGen">${t("生成配对码")}</button>
      <span id="mcShow" class="num"></span>
    </div>
    <div class="meshCodeRow">
      <input id="mcInput" maxlength="8" placeholder="${t("输入另一台机器的配对码")}" style="text-transform:uppercase">
      <button class="btn sm primary" id="mcClaim">${t("认领")}</button>
    </div>
    <div class="dim fnote">${t("码 5 分钟内有效、单次使用、最多试 5 次；信道仍由 mesh_key 加密。")}</div>`;
  $("mcGen").onclick = () => cmdRaw("mesh-code", "", "").then(j => {
    if (!j.ok) return toast("✗ " + (j.error || t("失败")), false);
    $("mcShow").textContent = j.pair_code + " · " + new Date(j.code_exp).toLocaleTimeString();
    toast("✓ " + t("配对码已生成"), true);
  });
  $("mcClaim").onclick = () => {
    const code = $("mcInput").value.trim().toUpperCase();
    if (!code) return;
    cmdRaw("mesh-claim", code, "").then(j => {
      if (!j.ok) return toast("✗ " + (j.error || t("失败")), false);
      toast("✓ " + t("已双向配对") + ": " + j.line, true);
      $("mcInput").value = "";
      refreshMeshAdmin();
    });
  };
}

// renderMeshAdmin: 全量重绘（配对表/authority 变化时调用）。
export function renderMeshAdmin(){
  if (!$("meshAuthCard")) return;
  initCodeBox();
  const rs = rows();
  const peers = rs.filter(r => !r.self).length;
  const on = rs.filter(r => !r.self && r.state === "online").length;
  $("meshAdminSum").textContent = `${peers} ${t("节点")} · ${on} ${t("在线")} · ${(meshAdmin.pairs || []).filter(p => p.state === "pending").length} ${t("待授权")}`;
  renderAuth();
  renderPending();
  renderMatrix();
}

// initMeshView: 绑定刷新按钮（模块装载时调用一次）。
export function initMeshView(){
  const btn = $("meshAdminRefresh");
  if (btn) btn.onclick = () => refreshMeshAdmin();
}