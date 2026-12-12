// serialtap 观测面板 · help：帮助/教程正文（按新 IA 重写，内容随面板演化）。

import { $, t } from "./core.js";

function helpHTML(){
  const h = [];
  h.push(`<h3>${t("五个页面")}</h3>`);
  h.push(`<p>${t("打开即落在总览页：先看有没有问题，再进设备或日志干活。顶部导航随时切换，hash 可直达：")}<code>#overview</code> <code>#devices</code> <code>#logs</code> <code>#wave</code> <code>#mesh</code></p>`);
  h.push(`<table><tr><th>${t("页面")}</th><th>${t("干什么")}</th></tr>
    <tr><td><b>${t("总览")}</b></td><td>${t("问题中心（守护/设备/mesh/事件聚合，每条带证据与动作）、健康 KPI、事件时间线、mesh 拓扑、运行配置、快速上手清单。")}</td></tr>
    <tr><td><b>${t("设备")}</b></td><td>${t("设备表（搜索/状态筛选/勾选）+ 批量操作栏（刷机/暂停/恢复/软重连/让口/代理/USB 重置/导出）+ 单体调试详情（身份事实、实时日志、全套单机动作）。")}</td></tr>
    <tr><td><b>${t("日志")}</b></td><td>${t("多机同时看日志：并排（每台一个窗格）或合并（按时间交织，每台保底配额防刷屏）。窗格头可直接暂停/恢复、软重连、刷机、看波形；搜索/正则在全部设备上生效。")}</td></tr>
    <tr><td><b>${t("波形")}</b></td><td>${t("多机网格每台一块实时示波器；单机大图可冻结、悬停读值、高级提取与导出 CSV。")}</td></tr>
    <tr><td><b>mesh</b></td><td>${t("配对与权限中心：双向授权矩阵、待授权队列、接入级别（只读/可写）、最高权限节点的策略控制台与一次性配对码。")}</td></tr>
    </table>`);

  h.push(`<h3>${t("首次安装")}</h3>`);
  h.push(`<p>${t("装好 serialtap 后，在终端运行")} <code>serialtap run</code>${t("，面板默认在")} <code>http://127.0.0.1:8801/</code>${t("。Windows 发行版是 GUI 子系统：双击/托盘启动不会弹黑窗；从终端启动时帮助与日志照常打印。首次打开会自动弹出四步引导，也可以点头部「指南」重开。")}</p>`);
  h.push(`<p class="dim">${t("守护不可达时，总览顶部会出现红色提示与重试按钮；问题中心也会给出同样的结论。")}</p>`);

  h.push(`<h3>${t("问题中心怎么读")}</h3>`);
  h.push(`<p>${t("每条问题都有严重度、标题、一句解释、证据行（设备名/端口/数值/原始报错）与动作按钮。级别：严重（红）= 已经影响采集或设备在崩溃；注意（黄）= 需要看一眼；提示（蓝）= 上手建议。KPI 的「待处理问题」只数严重 + 注意。")}</p>`);
  h.push(`<p class="dim">${t("常见条目：守护不可达、设备静默超过 5 分钟、反复断线重开（≥3）、采集暂停/串口让出、还没有收到数据、mesh 节点离线、待授权配对、近 30 分钟崩溃/错误事件。")}</p>`);

  h.push(`<h3>${t("设备页：批量与单体")}</h3>`);
  h.push(`<p>${t("设备表每一行可勾选，勾选后出现批量栏：批量刷机、暂停/恢复、软重连、让口 5 分钟、代理、USB 重置、导出日志。点行任意位置打开下方单体调试详情：身份事实表（被动提取 + 固件自述 + 深度识别）、实时日志尾巴，以及暂停、重连、让口、代理、重置等单机动作。远程设备（带 mesh 节点前缀）与本地同权，命令自动经节点转发。")}</p>`);

  h.push(`<h3>${t("波形自动识别")}</h3>`);
  h.push(`<p>${t("板子通常按固定格式周期输出遥测行（如")} <code>#S1 1117 27762 -49</code>${t("）。面板按行首记号分组，取近 5 秒最活跃的帧型绘制；行内数字成为位置通道，")} <code>key=value</code> ${t("成为命名通道（全局聚合，低频测量不会被高频帧挤掉），十六进制块和文本自动排除。")}</p>`);
  h.push(`<h3>${t("自定义提取（高级）")}</h3>`);
  h.push(`<p>${t("自动识别不合意时，在波形大图点「高级提取…」写正则：每个捕获组 = 一个通道；没有捕获组则行内全部命中各为一通道。右侧实时试跑可逐行确认。策略按设备记忆，回到网格也生效。")}</p>`);
  h.push(`<p class="dim">${t("例：只要 RSSI 就用")} <code>#S1 \\d+ \\d+ (-?\\d+)</code>${t("；温度 + 湿度用")} <code>t=([\\d.]+)\\s+h=([\\d.]+)</code>${t("。正则对准板子原始行，面板加的 [时间戳] 前缀已剥离。")}</p>`);

  h.push(`<h3>${t("怎么读波形")}</h3>`);
  h.push(`<p>${t("每个通道一条泳道，互不挤压：左上角是通道名、当前值和区间；曲线是每像素 min/max 包络 + 中心线。大图悬停出十字线，跨泳道同时读值；冻结只定格显示，后台照常采样。")}</p>`);

  h.push(`<h3>${t("键盘快捷键")}</h3>`);
  h.push(`<table><tr><th>${t("键")}</th><th>${t("作用")}</th></tr>
    <tr><td><code>1</code> <code>2</code> <code>3</code> <code>4</code> <code>5</code></td><td>${t("切换 总览 / 设备 / 日志 / 波形 / mesh")}</td></tr>
    <tr><td><code>/</code></td><td>${t("聚焦日志搜索（自动切到日志页）")}</td></tr>
    <tr><td><code>c</code></td><td>${t("打开/关闭配置速览")}</td></tr>
    <tr><td><code>F</code></td><td>${t("波形大图冻结/恢复")}</td></tr>
    <tr><td><code>Esc</code></td><td>${t("关闭弹窗/菜单；退出搜索框焦点")}</td></tr>
    </table>`);

  h.push(`<h3>${t("延伸阅读")}</h3>`);
  h.push(`<p><a href="https://github.com/mickeyzzc/serialtap/blob/main/docs/zh-CN/waveform-guide.md" target="_blank">${t("波形观测指南")}</a> · <a href="https://github.com/mickeyzzc/serialtap/blob/main/README.zh-CN.md" target="_blank">README</a> · <a href="https://github.com/mickeyzzc/serialtap/blob/main/docs/zh-CN/cli-reference.md" target="_blank">${t("CLI 参考")}</a></p>`);
  return h.join("\n");
}
function renderHelp(){ $("helpBody").innerHTML = helpHTML(); }
$("btnHelp").onclick = () => { renderHelp(); $("helpModal").classList.remove("hidden"); };
$("helpClose").onclick = () => $("helpModal").classList.add("hidden");
