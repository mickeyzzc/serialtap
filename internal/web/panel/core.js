// serialtap 观测面板 · core：纯工具函数（DOM 取值/HTML 转义/数值格式）与 i18n（中英字典查表）。
// 不持有任何可变状态；所有模块都从这里取基础能力。

export const $ = id => document.getElementById(id);
// esc: HTML 转义（内容 + 属性值双安全）。textContent→innerHTML 只转义 & < >，
// 不转义引号——而面板大量插值落在 title="…"/data-* 属性里，值中一个引号就能
// 逃出属性（设备名/身份摘要/日志行都是设备侧可控文本）。补引号转义后 esc()
// 才可安全用于属性插值，模板插值统一走它（xss_test.go 有静态门禁）。引号
// 转义用 split/join 而非正则：面板静态分析词法（i18n/xss 测试）按字符串感知
// 扫描、不解析正则字面量，正则里的裸引号会破坏词法。
export const esc = s => { const d = document.createElement("div"); d.textContent = s;
  return d.innerHTML.split('"').join("&quot;").split("'").join("&#39;"); };
export const fmtKB = n => n >= 1048576 ? (n/1048576).toFixed(1)+" MB" : (n/1024).toFixed(1)+" KB";
export const fmtAgo = ms => { if (!ms || ms < 0) return "—";
  const s = Math.floor(ms/1000);
  if (s < 90) return s+"s"; if (s < 5400) return Math.floor(s/60)+"m"; return Math.floor(s/3600)+"h"; };

// —— i18n（中/英）：中文原文即键（gettext 风格），字典由服务端注入 ——
// window.I18N_EN（见 web.go injectPanel）。首访按浏览器语言，手动切换持久化
// st_lang；切换 = 改存储 + 整页 reload——面板本就靠 reload 自愈，静态壳只在
// 启动时翻译一遍（此刻动态容器还空着，全是静态文案），无需回译状态机。
// 动态模板一律 t("原文")；t 只做查表，找不到就回原文（zh 恒等）。
export let LANG = localStorage.getItem("st_lang") ||
  ((navigator.language || "zh").toLowerCase().startsWith("zh") ? "zh" : "en");
// t 与 applyStaticI18N 的取键规则一致：先 trim 再精确匹配（静态壳文本节点
// 常带内联标记挤出的前后空白，如 "提取正则 —— 每个 <b>…"；两条路径规则
// 分叉会让一边翻不中）。找不到回原文（zh 恒等）。
export function t(s){ const k = (s || "").trim(); const d = LANG === "en" ? (window.I18N_EN || {}) : null; return (d && d[k]) || s; }
export function applyStaticI18n(){
  document.documentElement.lang = LANG === "en" ? "en" : "zh-CN";
  document.title = t("serialtap " + t("· 观测面板"));
  if (LANG !== "en" || !window.I18N_EN) return;
  const dic = window.I18N_EN, han = /[\u4e00-\u9fff]/;
  const tr = s => { const k = (s || "").trim(); return k && han.test(k) && dic[k] ? dic[k] : null; };
  for (const n of document.querySelectorAll("body *")){
    if (/^(SCRIPT|STYLE|CANVAS)$/.test(n.tagName)) continue;
    for (const c of n.childNodes)
      if (c.nodeType === 3){ const v = tr(c.nodeValue); if (v) c.nodeValue = v; }
    for (const a of ["title", "placeholder"])
      if (n.hasAttribute(a)){ const v = tr(n.getAttribute(a)); if (v) n.setAttribute(a, v); }
  }
}

export const WAVE_COLORS = ["#2DD4BF","#58A6FF","#F5A623","#FF7B72","#7EE787","#D2A8FF"];
// 远程设备键 "peer/dev"：与本地设备同管线（SSE 帧里带设备键），其余
// （缓冲/波形/日志）完全一致
export function isRemoteDev(dev){ return (dev || "").includes("/"); }
// devColor: 设备键 → 稳定颜色（合并流/日志窗格标题用，跨刷新一致）。
export function devColor(k){ let h = 0; for (let i = 0; i < k.length; i++) h = (h*31 + k.charCodeAt(i)) >>> 0;
  return WAVE_COLORS[h % WAVE_COLORS.length]; }
// parseTs: 解析行首 [YYYY-MM-DD HH:MM:SS.mmm] 时间戳 → ms；无则 null。
export function parseTs(l){
  const m = /^\[(\d{4})-(\d{2})-(\d{2}) (\d{2}):(\d{2}):(\d{2})\.(\d{3})\]/.exec(l);
  if (!m) return null;
  return new Date(+m[1], +m[2]-1, +m[3], +m[4], +m[5], +m[6], +m[7]).getTime();
}
export function stDotColor(state){
  return state === "collecting" ? "#3fb950" : state === "paused" ? "#d29922" :
         state === "suspended" ? "#58a6ff" : state === "flashing" ? "#f85149" : "#8b949e";
}

export function stamp(){ const d = new Date(), p = n => String(n).padStart(2,"0");
  return `${d.getFullYear()}${p(d.getMonth()+1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`; }
export function download(name, text, mime){
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([text], {type: mime || "text/plain"}));
  a.download = name; a.click();
  setTimeout(()=>URL.revokeObjectURL(a.href), 5000);
}

export const HIT = /rst:0x|Guru|Backtrace|panic|abort|assert|watchdog|WDT/i;

// anchorRe: 设备名 → 精确匹配正则（模式在各命令里统一锚定单台）。
export function anchorRe(name){ return "^" + name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$"; }

// keyActivate: 非原生控件（span/div 上的 onclick）补键盘可达性——tabindex=0 +
// 语义角色；Enter/Space 的激活由下方委托监听统一处理（不逐处绑 keydown）。
export function keyActivate(el, role){
  if (!el || el.tagName === "BUTTON") return el;
  el.tabIndex = 0;
  el.setAttribute("role", role || "button");
  return el;
}
document.addEventListener("keydown", e => {
  if (e.key !== "Enter" && e.key !== " ") return;
  const el = e.target;
  if (!(el instanceof HTMLElement) || el.tabIndex !== 0) return;
  const role = el.getAttribute("role") || "";
  if (role !== "button" && role !== "tab") return;
  e.preventDefault(); // Space 不滚页
  el.click();
});
