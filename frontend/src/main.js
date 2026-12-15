import * as Tunnels from "../bindings/cloudflared-client/services/tunnelservice.js";
import * as Ingress from "../bindings/cloudflared-client/services/ingressservice.js";
import * as Credentials from "../bindings/cloudflared-client/services/credentialservice.js";
import * as Settings from "../bindings/cloudflared-client/services/settingsservice.js";
import * as Accounts from "../bindings/cloudflared-client/services/accountservice.js";
import * as CloudDNS from "../bindings/cloudflared-client/services/clouddnsservice.js";
import * as Frp from "../bindings/cloudflared-client/services/frpservice.js";
import * as QuickTunnel from "../bindings/cloudflared-client/services/quicktunnelservice.js";
import { Dialogs } from "@wailsio/runtime";

const $ = (id) => document.getElementById(id);

function openDialog(id) { $(id).showModal(); }
function closeDialog(id) {
    const d = $(id);
    if (d.open) d.close();
}
document.querySelectorAll("[data-close-dialog]").forEach((btn) => {
    btn.addEventListener("click", () => closeDialog(btn.dataset.closeDialog));
});
document.querySelectorAll("dialog.modal").forEach((dialog) => {
    dialog.addEventListener("click", (ev) => {
        if (ev.target === dialog) closeDialog(dialog.id);
    });
});

async function chooseFile(title, filters) {
    try {
        const path = await Dialogs.OpenFile({
            Title: title,
            CanChooseFiles: true,
            CanChooseDirectories: false,
            AllowsMultipleSelection: false,
            Filters: filters,
        });
        return Array.isArray(path) ? (path[0] || "") : (path || "");
    } catch (e) {
        if (/cancel/i.test(errText(e))) return "";
        throw e;
    }
}

function errText(e) {
    if (!e) return "未知错误";
    if (typeof e === "string") return e;
    return e.message || String(e);
}

function notice(id, kind, text) {
    const el = $(id);
    if (!text) {
        el.hidden = true;
        el.textContent = "";
        return;
    }
    el.className = `notice ${kind}`;
    el.textContent = text;
    el.hidden = false;
}

let toastTimer = null;
function toast(text) {
    const el = $("toast");
    el.textContent = text;
    el.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { el.hidden = true; }, 2600);
}

function escapeHTML(s) {
    return String(s ?? "").replace(/[&<>"']/g, (c) => ({
        "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
    }[c]));
}

/* ---------- browser settings and login ---------- */
const BROWSER_LABELS = {
    default: "系统默认浏览器",
    edge: "Microsoft Edge",
    chrome: "Google Chrome",
    firefox: "Mozilla Firefox",
    custom: "自定义浏览器",
};
let browserSettings = { loginBrowser: "default", customBrowserExe: "" };
let loginPollTimer = null;

function browserLabel(kind) {
    return BROWSER_LABELS[kind] || BROWSER_LABELS.default;
}

function updateBrowserHint() {
    $("login-browser-hint").textContent = `登录浏览器：${browserLabel(browserSettings.loginBrowser)}（可在「设置」中修改）`;
}

function toggleCustomBrowserField() {
    $("custom-browser-field").hidden = $("login-browser").value !== "custom";
}

async function loadBrowserSettings() {
    try {
        const cfg = await Settings.GetBrowser();
        const kind = BROWSER_LABELS[cfg.loginBrowser] ? cfg.loginBrowser : "default";
        browserSettings = {
            loginBrowser: kind,
            customBrowserExe: cfg.customBrowserExe || "",
        };
        $("login-browser").value = kind;
        $("custom-browser-exe").value = browserSettings.customBrowserExe;
        toggleCustomBrowserField();
        updateBrowserHint();
    } catch (e) {
        notice("settings-notice", "error", errText(e));
    }
}

function setLoginBusy(busy) {
    const btn = $("btn-login");
    btn.disabled = busy;
    btn.textContent = busy ? "等待浏览器授权…" : "浏览器登录授权";
}

function stopLoginPolling() {
    if (loginPollTimer !== null) {
        clearInterval(loginPollTimer);
        loginPollTimer = null;
    }
}

function startLoginPolling() {
    stopLoginPolling();
    loginPollTimer = setInterval(pollLogin, 1000);
}

async function pollLogin() {
    try {
        const st = await Tunnels.LoginStatus();
        if (st.certReady) {
            stopLoginPolling();
            setLoginBusy(false);
            notice("login-notice", "ok", "授权成功，正在加载隧道…");
            await loadTunnels();
            return;
        }
        if (!st.running) {
            stopLoginPolling();
            setLoginBusy(false);
            notice("login-notice", "error", st.error || "登录授权已结束，请重试");
        }
    } catch (e) {
        stopLoginPolling();
        setLoginBusy(false);
        notice("login-notice", "error", errText(e));
    }
}

async function resumeLoginIfRunning() {
    try {
        const st = await Tunnels.LoginStatus();
        if (st.running && (!st.mode || st.mode === "default")) {
            setLoginBusy(true);
            notice("login-notice", "ok", "已打开浏览器，请完成授权…");
            startLoginPolling();
        }
    } catch {}
}

$("btn-login").addEventListener("click", async () => {
    notice("login-notice", "", "");
    setLoginBusy(true);
    try {
        await Tunnels.StartLogin();
        notice("login-notice", "ok", "已打开浏览器，请完成授权…");
        startLoginPolling();
    } catch (e) {
        setLoginBusy(false);
        notice("login-notice", "error", errText(e));
    }
});

/* ---------- add account through browser login ---------- */
let addAccountTimer = null;
let addAccountBusy = false;
let addAccountSession = 0;

function setAddAccountBusy(busy) {
    addAccountBusy = busy;
    const btn = $("btn-add-account");
    if (btn) {
        btn.disabled = busy;
        btn.textContent = busy ? "等待浏览器授权…" : "浏览器添加账号";
    }
    const cancelBtn = $("btn-cancel-account-login");
    if (cancelBtn) {
        cancelBtn.hidden = !busy;
        cancelBtn.disabled = false;
        cancelBtn.textContent = "取消授权";
    }
}

function stopAddAccountPolling() {
    if (addAccountTimer !== null) {
        clearInterval(addAccountTimer);
        addAccountTimer = null;
    }
}

function startAddAccountPolling(session) {
    stopAddAccountPolling();
    addAccountTimer = setInterval(() => pollAddAccountLogin(session), 1000);
}

async function pollAddAccountLogin(session) {
    if (session !== addAccountSession || !addAccountBusy) return;
    try {
        const st = await Tunnels.LoginStatus();
        if (session !== addAccountSession || !addAccountBusy) return;
        if (st?.accountId && (st.mode === "add" || addAccountBusy)) {
            stopAddAccountPolling();
            setAddAccountBusy(false);
            const label = st.accountName || st.accountId;
            await loadAccounts();
            invalidateTunnelView();
            await loadTunnels();
            notice("tunnel-notice", "ok", `账号 ${label} 授权成功并已切换`);
            toast(`已添加账号 ${label}`);
            return;
        }
        if (st && !st.running) {
            stopAddAccountPolling();
            setAddAccountBusy(false);
            if (st.mode === "add") {
                notice("tunnel-notice", "error", st.error || "浏览器授权结束，未生成有效账号证书");
            }
        }
    } catch (e) {
        if (session !== addAccountSession) return;
        stopAddAccountPolling();
        setAddAccountBusy(false);
        notice("tunnel-notice", "error", errText(e));
    }
}

$("btn-add-account").addEventListener("click", async () => {
    if (addAccountBusy) return;
    const name = prompt("账号名称（用于区分多个 Cloudflare 账号，可留空）：", "");
    if (name === null) return;
    const session = ++addAccountSession;
    notice("tunnel-notice", "", "");
    setAddAccountBusy(true);
    try {
        await Tunnels.StartNewAccountLogin(name.trim());
        if (session !== addAccountSession || !addAccountBusy) return;
        notice("tunnel-notice", "ok", "已打开浏览器，请在浏览器中完成 Cloudflare 授权…");
        startAddAccountPolling(session);
        pollAddAccountLogin(session);
    } catch (e) {
        if (session !== addAccountSession) return;
        setAddAccountBusy(false);
        notice("tunnel-notice", "error", errText(e));
    }
});

$("btn-cancel-account-login").addEventListener("click", async () => {
    if (!addAccountBusy) return;
    const session = ++addAccountSession;
    stopAddAccountPolling();
    const cancelBtn = $("btn-cancel-account-login");
    cancelBtn.disabled = true;
    cancelBtn.textContent = "正在取消…";
    try {
        await Tunnels.CancelLogin();
    } catch (e) {
        notice("tunnel-notice", "error", errText(e));
    } finally {
        if (session === addAccountSession) {
            setAddAccountBusy(false);
            notice("tunnel-notice", "ok", "已取消浏览器授权");
        }
    }
});

$("login-browser").addEventListener("change", toggleCustomBrowserField);
$("btn-pick-browser").addEventListener("click", async () => {
    try {
        const path = await chooseFile("选择浏览器可执行文件");
        if (path) $("custom-browser-exe").value = path;
    } catch (e) {
        notice("settings-notice", "error", errText(e));
    }
});

$("btn-save-browser").addEventListener("click", async () => {
    notice("settings-notice", "", "");
    const kind = $("login-browser").value;
    const exe = $("custom-browser-exe").value.trim();
    try {
        await Settings.SaveBrowser(kind, exe);
        notice("settings-notice", "ok", "登录浏览器设置已保存");
        await loadBrowserSettings();
    } catch (e) {
        notice("settings-notice", "error", errText(e));
    }
});

/* ---------- desktop integration ---------- */
let desktopSettings = { minimizeToTray: false, launchAtStartup: false };
let desktopSettingsBusy = false;
let desktopSettingsLoaded = false;
let desktopSettingsSeq = 0;

function renderDesktopSettings() {
    const setSwitch = (id, on) => {
        const el = $(id);
        if (!el) return;
        el.classList.toggle("on", Boolean(on));
        el.setAttribute("aria-checked", String(Boolean(on)));
        el.disabled = desktopSettingsBusy || !desktopSettingsLoaded;
    };
    setSwitch("toggle-minimize-tray", desktopSettings.minimizeToTray);
    setSwitch("toggle-autostart", desktopSettings.launchAtStartup);
}

async function loadDesktopSettings() {
    const seq = ++desktopSettingsSeq;
    try {
        const cfg = (await Settings.GetDesktopSettings()) ?? {};
        if (seq !== desktopSettingsSeq) return;
        desktopSettings = {
            minimizeToTray: Boolean(cfg.minimizeToTray),
            launchAtStartup: Boolean(cfg.launchAtStartup),
        };
        desktopSettingsLoaded = true;
        renderDesktopSettings();
    } catch (e) {
        if (seq !== desktopSettingsSeq) return;
        desktopSettingsLoaded = false;
        renderDesktopSettings();
        notice("settings-notice", "error", errText(e));
    }
}

async function toggleDesktopSetting(key) {
    if (!desktopSettingsLoaded || desktopSettingsBusy) return;
    const next = { ...desktopSettings, [key]: !desktopSettings[key] };
    desktopSettingsBusy = true;
    renderDesktopSettings();
    notice("settings-notice", "", "");
    try {
        await Settings.SaveDesktopSettings(next.minimizeToTray, next.launchAtStartup);
        ++desktopSettingsSeq;
        desktopSettings = next;
        desktopSettingsLoaded = true;
        if (key === "minimizeToTray") {
            toast(next.minimizeToTray ? "已开启关闭到托盘" : "已关闭关闭到托盘");
        } else {
            toast(next.launchAtStartup ? "已开启开机自启" : "已关闭开机自启");
        }
    } catch (e) {
        notice("settings-notice", "error", errText(e));
    } finally {
        desktopSettingsBusy = false;
        renderDesktopSettings();
    }
}

$("toggle-minimize-tray").addEventListener("click", () => toggleDesktopSetting("minimizeToTray"));
$("toggle-autostart").addEventListener("click", () => toggleDesktopSetting("launchAtStartup"));

/* ---------- FRP ---------- */
let frpServers = [];
let frpProxies = [];
let frpProxyByID = new Map();
let frpRuntime = new Map();
let frpTimer = null;
let frpLoadSeq = 0;
let frpRuntimeSeq = 0;
let frpLogProxy = "";
let frpLogTimer = null;
let frpLogRequestId = 0;
let frpLogLastText = null;
let frpLogInFlight = false;
let frpLoading = false;
const frpToggling = new Set();
let frpCardNodes = new Map();
let frpCardSigs = new Map();

function frpActive() {
    return !document.hidden && $("page-frp").classList.contains("active");
}

function stopFrpLogTimer() {
    clearTimeout(frpLogTimer);
    frpLogTimer = null;
}

function stopFrpPolling() {
    clearTimeout(frpTimer);
    frpTimer = null;
    stopFrpLogTimer();
}

function scheduleFrpPolling() {
    clearTimeout(frpTimer);
    frpTimer = null;
    if (!frpActive() || !frpProxies.length) return;
    frpTimer = setTimeout(refreshFrpRuntime, 2200);
}

async function refreshFrpRuntime() {
    frpTimer = null;
    if (!frpActive()) return;
    const seq = ++frpRuntimeSeq;
    try {
        const rows = (await Frp.Runtime()) ?? [];
        if (seq !== frpRuntimeSeq || !frpActive()) return;
        frpRuntime = new Map(rows.map((r) => [r.id, r]));
        updateFrpCards();
    } catch {}
    if (seq === frpRuntimeSeq && frpActive()) scheduleFrpPolling();
}

function frpState(p) {
    const rt = frpRuntime.get(p.id);
    if (rt?.running) return { running: true, online: true, text: "运行中", error: "" };
    if (rt?.exitError) return { running: false, online: false, text: "已退出", error: rt.exitError };
    return { running: false, online: false, text: "未运行", error: "" };
}

function frpSignature(st) {
    return [st.running, st.online, st.text, st.error].join("|");
}

function frpCardHTML(p) {
    const st = frpState(p);
    const local = `${p.localIp || "127.0.0.1"}:${p.localPort}`;
    const action = st.running ? "停止 frpc" : "启动 frpc";
    return `
        <article class="tunnel-card" data-frp-card="${escapeHTML(p.id)}">
            <div class="tunnel-card-head">
                <div class="tunnel-identity">
                    <h2>${escapeHTML(p.name)}</h2>
                    <span class="tunnel-status ${st.online ? "online" : st.error ? "error" : ""}" data-frp-status title="${escapeHTML(st.error)}"><i></i>${escapeHTML(st.text)}</span>
                </div>
                <div class="tunnel-actions">
                    <button class="run-switch ${st.running ? "on" : ""}" data-frp-toggle="${escapeHTML(p.id)}" role="switch" aria-checked="${st.running}" title="${action}" aria-label="${action}"><span></span></button>
                    <button class="btn small soft" data-frp-edit="${escapeHTML(p.id)}">修改</button>
                </div>
            </div>
            <div class="tunnel-routes">
                <div class="route-pair">
                    <div class="route-line"><span class="route-label">类型</span><span class="route-value mono">${escapeHTML((p.type || "tcp").toUpperCase())} · ${escapeHTML(p.serverName || p.serverAddr || "")}</span></div>
                    <div class="route-line"><span class="route-label">本地</span><span class="route-value mono">${escapeHTML(local)}</span></div>
                    <div class="route-line"><span class="route-label">公网</span><span class="route-value mono">${escapeHTML(p.link || "未配置")}</span></div>
                </div>
            </div>
            <div class="tunnel-card-foot">
                <button class="btn small" data-frp-config="${escapeHTML(p.id)}">配置</button>
                <button class="btn small" data-frp-log="${escapeHTML(p.id)}">日志</button>
                <button class="btn small danger" data-frp-delete="${escapeHTML(p.id)}">删除</button>
            </div>
        </article>`;
}

function indexFrpCards() {
    frpProxyByID = new Map(frpProxies.map((p) => [p.id, p]));
    frpCardNodes = new Map();
    frpCardSigs = new Map();
    document.querySelectorAll("[data-frp-card]").forEach((card) => {
        const id = card.dataset.frpCard;
        frpCardNodes.set(id, {
            status: card.querySelector("[data-frp-status]"),
            toggle: card.querySelector("[data-frp-toggle]"),
        });
        const proxy = frpProxyByID.get(id);
        if (proxy) frpCardSigs.set(id, frpSignature(frpState(proxy)));
    });
}

function updateFrpCards() {
    for (const [id, nodes] of frpCardNodes) {
        const proxy = frpProxyByID.get(id);
        if (!proxy) continue;
        const st = frpState(proxy);
        const sig = frpSignature(st);
        if (frpCardSigs.get(id) === sig) continue;
        frpCardSigs.set(id, sig);
        if (nodes.status) {
            nodes.status.className = `tunnel-status ${st.online ? "online" : st.error ? "error" : ""}`;
            nodes.status.innerHTML = `<i></i>${escapeHTML(st.text)}`;
            nodes.status.title = st.error;
        }
        if (nodes.toggle) {
            const action = st.running ? "停止 frpc" : "启动 frpc";
            nodes.toggle.classList.toggle("on", st.running);
            nodes.toggle.setAttribute("aria-checked", String(st.running));
            nodes.toggle.title = action;
            nodes.toggle.setAttribute("aria-label", action);
        }
    }
}

function renderFrpServers() {
    $("frp-servers").innerHTML = frpServers.map((s) => `
        <span class="frp-server-chip">
            <strong>${escapeHTML(s.name)}</strong>${escapeHTML(s.addr)}:${escapeHTML(s.port)}
            <button class="icon-btn" data-frp-server-edit="${escapeHTML(s.id)}" title="编辑服务器" aria-label="编辑服务器">✎</button>
            <button class="icon-btn" data-frp-server-delete="${escapeHTML(s.id)}" title="删除服务器" aria-label="删除服务器">×</button>
        </span>`).join("");
}

function setFrpLoading(show) {
    $("frp-loading").hidden = !show;
    $("btn-save-frpc").disabled = show;
}

async function loadFrp() {
    const seq = ++frpLoadSeq;
    ++frpRuntimeSeq;
    clearTimeout(frpTimer);
    frpTimer = null;
    notice("frp-notice", "", "");
    if (!frpLoading) {
        frpLoading = true;
        setFrpLoading(true);
    }
    try {
        const [status, servers, proxies] = await Promise.all([Frp.FrpcStatus(), Frp.ListServers(), Frp.ListProxies()]);
        if (seq !== frpLoadSeq) return;
        const rt = (await Frp.Runtime()) ?? [];
        if (seq !== frpLoadSeq) return;
        frpServers = servers || [];
        frpProxies = proxies || [];
        frpRuntime = new Map(rt.map((r) => [r.id, r]));
        renderFrpServers();
        const [exePath, ready] = status || ["", false];
        $("frpc-exe").value = exePath || "";
        $("frpc-status").textContent = ready ? "可用" : exePath ? "路径无效" : "未设置";
        $("frpc-status").className = `pill ${ready ? "" : "off"}`;
        $("frp-cards").innerHTML = frpProxies.map(frpCardHTML).join("");
        $("frp-empty").hidden = frpProxies.length > 0;
        indexFrpCards();
        scheduleFrpPolling();
    } catch (e) {
        if (seq === frpLoadSeq) notice("frp-notice", "error", errText(e));
    } finally {
        if (seq === frpLoadSeq) {
            frpLoading = false;
            setFrpLoading(false);
        }
    }
}

$("btn-pick-frpc").addEventListener("click", async () => {
    try {
        const path = await chooseFile("选择 frpc.exe");
        if (path) $("frpc-exe").value = path;
    } catch (e) {
        notice("frp-notice", "error", errText(e));
    }
});

$("btn-save-frpc").addEventListener("click", async () => {
    const btn = $("btn-save-frpc");
    btn.disabled = true;
    notice("frp-notice", "", "");
    try {
        await Frp.SetFrpcExe($("frpc-exe").value.trim());
        toast("frpc 路径已保存");
        await loadFrp();
    } catch (e) {
        notice("frp-notice", "error", errText(e));
    } finally {
        if (!frpLoading) btn.disabled = false;
    }
});

$("btn-frp-server").addEventListener("click", () => {
    $("frp-server-id").value = "";
    $("frp-server-name").value = "";
    $("frp-server-addr").value = "";
    $("frp-server-port").value = "";
    $("frp-server-token").value = "";
    notice("frp-server-notice", "", "");
    openDialog("frp-server-dialog");
});

$("frp-server-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    try {
        await Frp.SaveServer(
            $("frp-server-id").value,
            $("frp-server-name").value.trim(),
            $("frp-server-addr").value.trim(),
            Number($("frp-server-port").value),
            $("frp-server-token").value,
        );
        closeDialog("frp-server-dialog");
        toast("FRP 服务器已保存");
        await loadFrp();
    } catch (e) {
        notice("frp-server-notice", "error", errText(e));
    }
});

$("frp-servers").addEventListener("click", async (ev) => {
    const editBtn = ev.target.closest("[data-frp-server-edit]");
    if (editBtn) {
        const s = frpServers.find((item) => item.id === editBtn.dataset.frpServerEdit);
        if (!s) return;
        $("frp-server-id").value = s.id;
        $("frp-server-name").value = s.name;
        $("frp-server-addr").value = s.addr;
        $("frp-server-port").value = s.port;
        $("frp-server-token").value = "";
        notice("frp-server-notice", "", "");
        openDialog("frp-server-dialog");
        return;
    }
    const delBtn = ev.target.closest("[data-frp-server-delete]");
    if (delBtn) {
        if (!confirm("确定删除该 FRP 服务器？")) return;
        try {
            await Frp.DeleteServer(delBtn.dataset.frpServerDelete);
            toast("服务器已删除");
            await loadFrp();
        } catch (e) {
            notice("frp-notice", "error", errText(e));
        }
    }
});

function fillProxyServers(selected = "") {
    const select = $("frp-proxy-server");
    select.innerHTML = frpServers.map((s) => `<option value="${escapeHTML(s.id)}">${escapeHTML(s.name)} · ${escapeHTML(s.addr)}:${s.port}</option>`).join("");
    if (selected) select.value = selected;
}

function toggleProxyTypeFields() {
    const tcp = $("frp-proxy-type").value === "tcp";
    $("frp-remote-port-field").hidden = !tcp;
    $("frp-domain-field").hidden = tcp;
}

$("frp-proxy-type").addEventListener("change", toggleProxyTypeFields);
$("frp-port-presets").addEventListener("click", (ev) => {
    const chip = ev.target.closest("[data-frp-port-preset]");
    if (!chip) return;
    $("frp-proxy-local-port").value = chip.dataset.frpPortPreset;
    $("frp-proxy-local-port").focus();
});

function openProxyDialog(proxy = null) {
    if (!frpServers.length) {
        notice("frp-notice", "error", "请先添加 FRP 服务器");
        return;
    }
    $("frp-proxy-id").value = proxy?.id || "";
    $("frp-proxy-name").value = proxy?.name || "";
    fillProxyServers(proxy?.serverId || frpServers[0].id);
    $("frp-proxy-type").value = proxy?.type || "tcp";
    $("frp-proxy-local-ip").value = proxy?.localIp || "127.0.0.1";
    $("frp-proxy-local-port").value = proxy?.localPort || "";
    $("frp-proxy-remote-port").value = proxy?.remotePort || "";
    $("frp-proxy-domain").value = proxy?.customDomain || "";
    $("frp-proxy-title").textContent = proxy ? "修改 FRP 映射" : "添加 FRP 映射";
    notice("frp-proxy-notice", "", "");
    toggleProxyTypeFields();
    openDialog("frp-proxy-dialog");
}

$("btn-frp-add").addEventListener("click", () => openProxyDialog());

$("frp-proxy-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const type = $("frp-proxy-type").value;
    try {
        await Frp.SaveProxy({
            id: $("frp-proxy-id").value,
            name: $("frp-proxy-name").value.trim(),
            serverId: $("frp-proxy-server").value,
            type,
            localIp: $("frp-proxy-local-ip").value.trim() || "127.0.0.1",
            localPort: Number($("frp-proxy-local-port").value),
            remotePort: type === "tcp" ? Number($("frp-proxy-remote-port").value) : 0,
            customDomain: type === "tcp" ? "" : $("frp-proxy-domain").value.trim(),
        });
        closeDialog("frp-proxy-dialog");
        toast("FRP 映射已保存");
        await loadFrp();
    } catch (e) {
        notice("frp-proxy-notice", "error", errText(e));
    }
});

async function toggleFrp(proxyID, card) {
    if (frpToggling.has(proxyID)) return;
    const rt = frpRuntime.get(proxyID);
    const running = Boolean(rt?.running);
    const toggle = card.querySelector("[data-frp-toggle]");
    frpToggling.add(proxyID);
    ++frpRuntimeSeq;
    if (toggle) toggle.disabled = true;
    card.classList.add("runtime-busy");
    try {
        if (running) {
            await Frp.Stop(proxyID);
            toast("已停止 frpc");
        } else {
            await Frp.Start(proxyID);
            toast("已启动 frpc");
            await sleep(450);
        }
        const seq = frpRuntimeSeq;
        const rows = (await Frp.Runtime()) ?? [];
        if (seq === frpRuntimeSeq) {
            frpRuntime = new Map(rows.map((r) => [r.id, r]));
            updateFrpCards();
        }
        if (!running && seq === frpRuntimeSeq) {
            const current = frpRuntime.get(proxyID);
            if (current && !current.running && current.exitError) {
                notice("frp-notice", "error", `frpc 启动后退出：${current.exitError}`);
            }
        }
    } catch (e) {
        notice("frp-notice", "error", errText(e));
    } finally {
        frpToggling.delete(proxyID);
        card.classList.remove("runtime-busy");
        if (toggle) toggle.disabled = false;
        scheduleFrpPolling();
    }
}

function scheduleFrpLogRefresh() {
    stopFrpLogTimer();
    if (!frpLogProxy || document.hidden || !$("frp-log-dialog").open) return;
    frpLogTimer = setTimeout(() => loadFrpLogs(true), 1800);
}

async function loadFrpLogs(auto = false) {
    const proxy = frpLogProxy;
    if (!proxy) return;
    if (auto && frpLogInFlight) return;
    const req = ++frpLogRequestId;
    frpLogInFlight = true;
    try {
        const text = (await Frp.Logs(proxy)) ?? "";
        if (req !== frpLogRequestId || proxy !== frpLogProxy) return;
        const box = $("frp-log-output");
        const display = text || "暂无日志";
        if (display !== frpLogLastText) {
            const first = frpLogLastText === null;
            const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 36;
            frpLogLastText = display;
            box.textContent = display;
            if (first || atBottom || !auto) box.scrollTop = box.scrollHeight;
        }
    } catch (e) {
        if (req === frpLogRequestId && proxy === frpLogProxy && !auto) {
            $("frp-log-output").textContent = errText(e);
        }
    } finally {
        if (req === frpLogRequestId) {
            frpLogInFlight = false;
            if (proxy === frpLogProxy) scheduleFrpLogRefresh();
        }
    }
}

function openFrpLogDialog(id) {
    stopFrpLogTimer();
    frpLogProxy = id;
    ++frpLogRequestId;
    frpLogLastText = null;
    frpLogInFlight = false;
    $("frp-log-output").textContent = "读取中…";
    openDialog("frp-log-dialog");
    loadFrpLogs(false);
}

function resetFrpLogState() {
    frpLogProxy = "";
    ++frpLogRequestId;
    frpLogLastText = null;
    frpLogInFlight = false;
    stopFrpLogTimer();
}

$("frp-cards").addEventListener("click", async (ev) => {
    const toggle = ev.target.closest("[data-frp-toggle]");
    if (toggle) {
        await toggleFrp(toggle.dataset.frpToggle, toggle.closest(".tunnel-card"));
        return;
    }
    const edit = ev.target.closest("[data-frp-edit]");
    if (edit) {
        const proxy = frpProxyByID.get(edit.dataset.frpEdit);
        if (proxy) openProxyDialog(proxy);
        return;
    }
    const config = ev.target.closest("[data-frp-config]");
    if (config) {
        try {
            $("frp-config-output").textContent = await Frp.ConfigPreview(config.dataset.frpConfig);
            openDialog("frp-config-dialog");
        } catch (e) {
            notice("frp-notice", "error", errText(e));
        }
        return;
    }
    const log = ev.target.closest("[data-frp-log]");
    if (log) {
        openFrpLogDialog(log.dataset.frpLog);
        return;
    }
    const del = ev.target.closest("[data-frp-delete]");
    if (del) {
        if (!confirm("确定删除该 FRP 映射？")) return;
        try {
            await Frp.DeleteProxy(del.dataset.frpDelete);
            toast("已删除映射");
            await loadFrp();
        } catch (e) {
            notice("frp-notice", "error", errText(e));
        }
    }
});

$("frp-log-dialog").addEventListener("close", resetFrpLogState);

/* ---------- Quick Tunnel (trycloudflare.com) ---------- */
let quickState = { running: false, starting: false, url: "", localService: "", startedAt: "", error: "" };
let quickTimer = null;
let quickSeq = 0;
let quickBusy = false;
let quickLastError = "";

function stopQuickPolling() {
    clearTimeout(quickTimer);
    quickTimer = null;
}

function quickPollingNeeded() {
    return !document.hidden
        && $("page-quick").classList.contains("active")
        && (quickState.running || quickState.starting);
}

function scheduleQuickPolling() {
    stopQuickPolling();
    if (!quickPollingNeeded()) return;
    quickTimer = setTimeout(pollQuickTunnel, 1000);
}

function updateQuickPreview() {
    const protocol = $("quick-protocol").value;
    const host = $("quick-host").value.trim() || "127.0.0.1";
    const port = $("quick-port").value.trim();
    $("quick-service-preview").textContent = port
        ? `将暴露 ${protocol}://${host}:${port}`
        : `默认本机地址 ${host}，只需填写端口。`;
}

function composeQuickService() {
    const protocol = $("quick-protocol").value;
    const host = $("quick-host").value.trim();
    const port = $("quick-port").value.trim();
    if (!host) return { error: "请填写本机地址，例如 127.0.0.1" };
    if (/\s|\//.test(host)) return { error: "本机地址不能包含空白或斜杠" };
    const portNum = Number(port);
    if (!/^\d+$/.test(port) || portNum < 1 || portNum > 65535) return { error: "端口需为 1-65535 的数字" };
    return { service: `${protocol}://${host}:${port}` };
}

function applyQuickState(next) {
    const st = { running: false, starting: false, url: "", localService: "", startedAt: "", error: "", ...(next || {}) };
    quickState = st;
    const showResult = st.running || st.starting || st.url || st.error || (st.localService && st.startedAt);
    $("quick-result").hidden = !showResult;
    const status = $("quick-status");
    if (st.starting) {
        status.className = "tunnel-status";
        status.innerHTML = '<span class="spinner" aria-hidden="true"></span>正在申请临时地址…';
    } else if (st.running && st.url) {
        status.className = "tunnel-status online";
        status.innerHTML = "<i></i>运行中";
    } else if (st.error) {
        status.className = "tunnel-status error";
        status.innerHTML = "<i></i>启动失败";
    } else if (st.running) {
        status.className = "tunnel-status online";
        status.innerHTML = "<i></i>运行中";
    } else {
        status.className = "tunnel-status";
        status.innerHTML = "<i></i>已停止";
    }
    $("quick-url-row").hidden = !st.url;
    $("quick-url").value = st.url || "";
    if (st.starting) {
        $("quick-result-subtitle").textContent = "正在向 Cloudflare 申请临时公网地址，请稍候…";
    } else if (st.url) {
        $("quick-result-subtitle").textContent = "公网地址已生成，可直接复制分享或在浏览器打开";
    } else if (st.error) {
        $("quick-result-subtitle").textContent = "临时隧道未能启动，请查看下方日志";
    } else if (st.localService) {
        $("quick-result-subtitle").textContent = "临时隧道已停止";
    } else {
        $("quick-result-subtitle").textContent = "点击上方按钮启动临时隧道";
    }
    const started = st.startedAt ? new Date(st.startedAt).toLocaleString("zh-CN") : "";
    $("quick-local-summary").textContent = st.localService
        ? `本机服务：${st.localService}${started ? ` · 启动时间：${started}` : ""}`
        : "";
    const startBtn = $("btn-quick-start");
    const stopBtn = $("btn-quick-stop");
    startBtn.disabled = quickBusy || st.running || st.starting;
    $("quick-start-label").textContent = st.starting ? "正在创建…" : st.running ? "运行中" : "启动临时隧道";
    stopBtn.hidden = !(st.running || st.starting);
    stopBtn.disabled = false;
    if (st.error) {
        if (st.error !== quickLastError) notice("quick-notice", "error", `临时隧道：${st.error}`);
    } else if (quickLastError) {
        notice("quick-notice", "", "");
    }
    quickLastError = st.error || "";
}

async function loadQuickLogs() {
    try {
        const text = (await QuickTunnel.Logs()) ?? "";
        const box = $("quick-logs");
        const display = text || "暂无日志";
        if (box.textContent !== display) {
            const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 36;
            box.textContent = display;
            if (atBottom) box.scrollTop = box.scrollHeight;
        }
    } catch {}
}

async function pollQuickTunnel() {
    quickTimer = null;
    if (!quickPollingNeeded()) return;
    const seq = ++quickSeq;
    try {
        const st = await QuickTunnel.Status();
        if (seq !== quickSeq || currentPage() !== "quick") return;
        applyQuickState(st);
        await loadQuickLogs();
    } catch {}
    if (seq === quickSeq && quickPollingNeeded()) scheduleQuickPolling();
}

async function loadQuickTunnel() {
    stopQuickPolling();
    const seq = ++quickSeq;
    try {
        const st = await QuickTunnel.Status();
        if (seq !== quickSeq || currentPage() !== "quick") return;
        applyQuickState(st);
        await loadQuickLogs();
    } catch (e) {
        if (seq === quickSeq) notice("quick-notice", "error", errText(e));
    } finally {
        if (seq === quickSeq) scheduleQuickPolling();
    }
}

$("quick-protocol").addEventListener("change", updateQuickPreview);
for (const id of ["quick-host", "quick-port"]) $(id).addEventListener("input", updateQuickPreview);
$("quick-port-presets").addEventListener("click", (ev) => {
    const chip = ev.target.closest("[data-quick-port-preset]");
    if (!chip) return;
    $("quick-port").value = chip.dataset.quickPortPreset;
    updateQuickPreview();
    $("quick-port").focus();
});

$("btn-quick-start").addEventListener("click", async () => {
    if (quickBusy || quickState.running || quickState.starting) return;
    const composed = composeQuickService();
    if (composed.error) {
        notice("quick-notice", "error", composed.error);
        (composed.error.includes("本机地址") ? $("quick-host") : $("quick-port")).focus();
        return;
    }
    quickBusy = true;
    quickLastError = "";
    notice("quick-notice", "", "");
    try {
        const st = await QuickTunnel.Start(composed.service);
        if (st) applyQuickState(st);
        else await loadQuickTunnel();
        await loadQuickLogs();
        toast("正在创建临时隧道…");
        scheduleQuickPolling();
    } catch (e) {
        notice("quick-notice", "error", errText(e));
    } finally {
        quickBusy = false;
        if (!quickState.running && !quickState.starting) {
            try {
                const st = await QuickTunnel.Status();
                if (st) applyQuickState(st);
            } catch {}
        } else {
            applyQuickState(quickState);
        }
    }
});

$("btn-quick-stop").addEventListener("click", async () => {
    if (quickBusy) return;
    quickBusy = true;
    $("btn-quick-stop").disabled = true;
    try {
        await QuickTunnel.Stop();
        notice("quick-notice", "", "");
        quickLastError = "";
        toast("临时隧道已停止");
        const st = await QuickTunnel.Status();
        applyQuickState(st);
        await loadQuickLogs();
    } catch (e) {
        notice("quick-notice", "error", errText(e));
    } finally {
        quickBusy = false;
        $("btn-quick-stop").disabled = false;
        applyQuickState(quickState);
        scheduleQuickPolling();
    }
});

$("btn-quick-copy").addEventListener("click", async () => {
    const url = $("quick-url").value.trim();
    if (!url) return;
    try {
        await navigator.clipboard.writeText(url);
        toast("已复制临时公网地址");
    } catch {
        $("quick-url").focus();
        $("quick-url").select();
        try {
            document.execCommand("copy");
            toast("已复制临时公网地址");
        } catch {
            notice("quick-notice", "error", "复制失败，请手动选择地址复制");
        }
    }
});

$("btn-quick-open").addEventListener("click", async () => {
    try {
        await QuickTunnel.OpenURL();
    } catch (e) {
        notice("quick-notice", "error", errText(e));
    }
});

/* ---------- ClouDNS ---------- */
let dnsAccounts = [];
let dnsRecords = [];
let dnsZones = [];
let dnsAccountsSeq = 0;
let dnsZonesSeq = 0;
let dnsRecordsSeq = 0;
let dnsLoadSeq = 0;
let dnsLoading = false;
let dnsContext = { accountID: "", zone: "" };

function updateDNSState() {
    $("dns-empty").hidden = dnsLoading || dnsRecords.length > 0;
}

function setDNSLoading(show) {
    dnsLoading = show;
    $("dns-loading").hidden = !show;
    $("btn-dns-refresh").disabled = show;
    $("btn-dns-add").disabled = show;
    $("dns-account-select").disabled = !dnsAccounts.length;
    updateDNSState();
}

async function loadCloudDNSAccounts() {
    const seq = ++dnsAccountsSeq;
    const list = (await CloudDNS.ListAccounts()) ?? [];
    if (seq !== dnsAccountsSeq) return false;
    dnsAccounts = list;
    const select = $("dns-account-select");
    const previous = select.value;
    select.innerHTML = dnsAccounts.length
        ? dnsAccounts.map((a) => `<option value="${escapeHTML(a.id)}">${escapeHTML(a.name)} (${escapeHTML(a.authId)})</option>`).join("")
        : '<option value="">请先添加账号</option>';
    if (previous && dnsAccounts.some((a) => a.id === previous)) {
        select.value = previous;
    } else if (dnsAccounts.length) {
        select.value = dnsAccounts[0].id;
    }
    select.disabled = !dnsAccounts.length;
    return true;
}

function renderDNSZoneOptions() {
    $("dns-zone-options").innerHTML = dnsZones
        .map((zone) => `<option value="${escapeHTML(zone)}"></option>`)
        .join("");
}

async function loadDNSZones() {
    const accountID = $("dns-account-select").value;
    const seq = ++dnsZonesSeq;
    if (!accountID) {
        dnsZones = [];
        renderDNSZoneOptions();
        return { ok: true, error: "" };
    }
    try {
        const rows = (await CloudDNS.ListZones(accountID)) ?? [];
        if (seq !== dnsZonesSeq || $("dns-account-select").value !== accountID) return { ok: false, stale: true, error: "" };
        dnsZones = [...new Set(rows.map((z) => String(z || "").trim().toLowerCase()).filter(Boolean))].sort();
        renderDNSZoneOptions();
        const input = $("dns-zone");
        const current = input.value.trim().toLowerCase();
        if (dnsZones.length && (!current || !dnsZones.includes(current))) {
            input.value = dnsZones[0];
        }
        return { ok: true, error: "" };
    } catch (e) {
        if (seq !== dnsZonesSeq) return { ok: false, stale: true, error: "" };
        dnsZones = [];
        renderDNSZoneOptions();
        return { ok: false, error: errText(e) };
    }
}

function renderDNSRecords() {
    const accountID = dnsContext.accountID;
    const zone = dnsContext.zone;
    $("dns-rows").innerHTML = dnsRecords.map((r) => `
        <tr>
            <td><strong>${escapeHTML(r.host)}</strong></td>
            <td class="mono">${escapeHTML(r.target)}</td>
            <td class="mono">${escapeHTML(r.ttl || 3600)}</td>
            <td class="right"><button class="btn small danger" data-dns-delete="${escapeHTML(r.id)}" data-host="${escapeHTML(r.host)}" data-dns-account="${escapeHTML(accountID)}" data-dns-zone="${escapeHTML(zone)}">删除</button></td>
        </tr>`).join("");
    updateDNSState();
}

async function loadDNSRecords() {
    const accountID = $("dns-account-select").value;
    const zone = $("dns-zone").value.trim();
    const seq = ++dnsRecordsSeq;
    notice("dns-notice", "", "");
    dnsContext = { accountID, zone };
    dnsRecords = [];
    if (!accountID || !zone) {
        setDNSLoading(false);
        renderDNSRecords();
        return;
    }
    setDNSLoading(true);
    renderDNSRecords();
    try {
        const rows = (await CloudDNS.ListRecords(accountID, zone)) ?? [];
        if (seq !== dnsRecordsSeq) return;
        if ($("dns-account-select").value !== accountID || $("dns-zone").value.trim() !== zone) return;
        dnsRecords = rows;
        renderDNSRecords();
    } catch (e) {
        if (seq !== dnsRecordsSeq) return;
        if ($("dns-account-select").value !== accountID || $("dns-zone").value.trim() !== zone) return;
        dnsRecords = [];
        renderDNSRecords();
        notice("dns-notice", "error", errText(e));
    } finally {
        if (seq === dnsRecordsSeq) setDNSLoading(false);
    }
}

async function loadCloudDNS() {
    const seq = ++dnsLoadSeq;
    notice("dns-notice", "", "");
    try {
        await loadCloudDNSAccounts();
        if (seq !== dnsLoadSeq) return;
        const zoneResult = await loadDNSZones();
        if (seq !== dnsLoadSeq) return;
        await loadDNSRecords();
        if (seq === dnsLoadSeq && !zoneResult.ok && !zoneResult.stale && !$("dns-zone").value.trim()) {
            notice("dns-notice", "error", `读取域名列表失败：${zoneResult.error}；可手动输入域名区域`);
        }
    } catch (e) {
        if (seq === dnsLoadSeq) notice("dns-notice", "error", errText(e));
    }
}

$("btn-dns-account").addEventListener("click", () => {
    $("dns-account-name").value = "";
    $("dns-auth-id").value = "";
    $("dns-auth-password").value = "";
    notice("dns-account-notice", "", "");
    openDialog("dns-account-dialog");
});

$("dns-account-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    try {
        await CloudDNS.SaveAccount(
            $("dns-account-name").value.trim(),
            $("dns-auth-id").value.trim(),
            $("dns-auth-password").value,
        );
        closeDialog("dns-account-dialog");
        toast("ClouDNS 账号已加密保存");
        await loadCloudDNS();
    } catch (e) {
        notice("dns-account-notice", "error", errText(e));
    }
});

$("btn-dns-refresh").addEventListener("click", loadDNSRecords);
$("dns-account-select").addEventListener("change", async () => {
    await loadDNSZones();
    await loadDNSRecords();
});
$("dns-zone").addEventListener("change", loadDNSRecords);

$("btn-dns-add").addEventListener("click", () => {
    if (!dnsAccounts.length) {
        notice("dns-notice", "error", "请先添加 ClouDNS 账号");
        return;
    }
    const zone = $("dns-zone").value.trim();
    $("dns-record-zone").value = zone;
    $("dns-record-zone").readOnly = Boolean(zone);
    $("dns-record-host").value = "";
    $("dns-record-target").value = "";
    $("dns-record-ttl").value = "3600";
    notice("dns-record-notice", "", "");
    openDialog("dns-record-dialog");
});

$("dns-record-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    try {
        await CloudDNS.AddCNAME(
            $("dns-account-select").value,
            $("dns-record-zone").value.trim(),
            $("dns-record-host").value.trim(),
            $("dns-record-target").value.trim(),
            Number($("dns-record-ttl").value) || 3600,
        );
        closeDialog("dns-record-dialog");
        toast("CNAME 记录已添加");
        $("dns-zone").value = $("dns-record-zone").value.trim();
        await loadDNSRecords();
    } catch (e) {
        notice("dns-record-notice", "error", errText(e));
    }
});

$("dns-rows").addEventListener("click", async (ev) => {
    const del = ev.target.closest("[data-dns-delete]");
    if (!del) return;
    const accountID = del.dataset.dnsAccount;
    const zone = del.dataset.dnsZone;
    if (!confirm(`确定删除 CNAME ${del.dataset.host}（${zone}）？`)) return;
    del.disabled = true;
    try {
        await CloudDNS.DeleteRecord(accountID, zone, del.dataset.dnsDelete);
        toast("记录已删除");
        if ($("dns-account-select").value === accountID && $("dns-zone").value.trim() === zone) {
            await loadDNSRecords();
        }
    } catch (e) {
        notice("dns-notice", "error", errText(e));
        del.disabled = false;
    }
});

/* ---------- navigation ---------- */
function currentPage() {
    return document.querySelector(".nav-item[aria-current]")?.dataset.page || "";
}

function cancelPageLoads(page) {
    if (page === "tunnels") {
        stopRuntimePolling();
        ++tunnelListSeq;
        ++runtimeSeq;
        tunnelLoading = false;
        setTunnelLoading(false);
    }
    if (page === "quick") {
        stopQuickPolling();
        ++quickSeq;
    }
    if (page === "frp") {
        stopFrpPolling();
        ++frpLoadSeq;
        ++frpRuntimeSeq;
        frpLoading = false;
        setFrpLoading(false);
    }
    if (page === "clouddns") {
        ++dnsLoadSeq;
        ++dnsAccountsSeq;
        ++dnsZonesSeq;
        ++dnsRecordsSeq;
        setDNSLoading(false);
    }
    if (page === "ingress") {
        ++ingressSeq;
        ingressLoading = false;
        ingressSaving = false;
        updateIngressControls();
    }
    if (page === "credentials") ++credentialsSeq;
}

document.querySelectorAll(".nav-item").forEach((btn) => {
    btn.addEventListener("click", () => {
        const page = btn.dataset.page;
        const previousPage = currentPage();
        if (previousPage === page) return;
        cancelPageLoads(previousPage);
        document.querySelector('.nav-item[aria-current]')?.removeAttribute('aria-current');
        btn.setAttribute('aria-current', 'page');
        document.querySelectorAll(".page").forEach((p) => p.classList.toggle("active", p.id === `page-${page}`));
        if (page === "tunnels") loadTunnels();
        if (page === "quick") loadQuickTunnel();
        if (page === "frp") loadFrp();
        if (page === "clouddns") loadCloudDNS();
        if (page === "ingress") loadIngress();
        if (page === "credentials") loadCredentials();
        if (page === "settings") {
            loadBrowserSettings();
            loadDesktopSettings();
        }
    });
});

/* ---------- Cloudflare accounts ---------- */
let accounts = [];
let activeAccount = null;
let accountSwitchSeq = 0;

function accountByID(id) {
    return accounts.find((a) => a.id === id) || null;
}

function renderAccountSelect() {
    const select = $("account-select");
    if (!accounts.length) {
        select.innerHTML = '<option value="">暂无账号</option>';
        select.disabled = true;
    } else {
        select.innerHTML = accounts.map((a) => `<option value="${escapeHTML(a.id)}">${escapeHTML(a.name)}</option>`).join("");
        if (activeAccount) select.value = activeAccount.id;
        select.disabled = false;
    }
    const status = $("account-cert-status");
    status.textContent = !activeAccount ? "没有账号" : activeAccount.certReady ? "证书就绪" : "缺少 cert.pem";
    status.className = `pill ${activeAccount?.certReady ? "" : "off"}`;
}

async function loadAccounts() {
    try {
        accounts = (await Accounts.List()) ?? [];
        activeAccount = accounts.find((a) => a.active) || accounts[0] || null;
        renderAccountSelect();
        warmRouteDomainSuffixes();
        return activeAccount;
    } catch (e) {
        notice("tunnel-notice", "error", errText(e));
        return null;
    }
}

function invalidateTunnelView() {
    ++tunnelListSeq;
    ++runtimeSeq;
    stopRuntimePolling();
    tunnelViews = [];
    tunnelViewByName = new Map();
    runtimeByName = new Map();
    pendingTunnelCreates.clear();
    deletingTunnels.clear();
    cardNodes = new Map();
    cardSigs = new Map();
    $("tunnel-cards").replaceChildren();
    $("tunnel-auth").hidden = true;
    $("tunnel-empty").hidden = true;
}

async function switchAccount(id) {
    const selected = accountByID(id);
    if (!selected) return;
    const seq = ++accountSwitchSeq;
    const previous = activeAccount;
    ++ingressSeq;
    ingressLoading = false;
    ingressSaving = false;
    if (logTunnel) closeLogDialog();
    invalidateTunnelView();
    setTunnelLoading(true);
    notice("tunnel-notice", "", "");
    $("account-select").disabled = true;
    try {
        await Accounts.SetActive(id);
        if (seq !== accountSwitchSeq) return;
        activeAccount = selected;
        renderAccountSelect();
        warmRouteDomainSuffixes();
        await loadTunnels();
        if (seq === accountSwitchSeq && activeAccount?.id === id) {
            toast(`已切换到 ${selected.name || "账号"}`);
        }
    } catch (e) {
        if (seq !== accountSwitchSeq) return;
        const message = errText(e);
        activeAccount = previous || activeAccount;
        renderAccountSelect();
        if (previous) {
            await loadTunnels();
        } else {
            setTunnelLoading(false);
        }
        notice("tunnel-notice", "error", message);
    } finally {
        if (seq === accountSwitchSeq) $("account-select").disabled = false;
    }
}

$("account-select").addEventListener("change", () => {
    switchAccount($("account-select").value);
});

$("btn-import-account").addEventListener("click", async () => {
    const btn = $("btn-import-account");
    try {
        const certPath = await chooseFile("选择 Cloudflare 账号的 cert.pem");
        if (!certPath) return;
        const name = prompt("账号名称（用于区分多个 Cloudflare 账号，可留空）：", "");
        if (name === null) return;
        btn.disabled = true;
        const acc = await Accounts.Import(certPath, name.trim());
        toast(`已导入证书 ${acc.name}`);
        await loadAccounts();
        invalidateTunnelView();
        await loadTunnels();
    } catch (e) {
        notice("tunnel-notice", "error", errText(e));
    } finally {
        btn.disabled = false;
    }
});

/* ---------- tunnels ---------- */
let tunnelViews = [];
let tunnelViewByName = new Map();
const pendingTunnelCreates = new Set();
const deletingTunnels = new Set();
let routeDialogMode = "add";
const ROUTE_CUSTOM = "__custom__";
const ROUTE_SUFFIX_HINT = "选择已有域名后缀，只需填写前缀；例如输入 app 即绑定 app.你的域名。";
let routeDomainSeq = 0;
let routeSuffixTouched = false;
let routeDomainLoading = false;
let routeDomainOptions = [];
const routeDomainCache = new Map();
const routeDomainErrors = new Map();
const routeDomainRequests = new Map();
let runtimeByName = new Map();
let runtimeTimer = null;
let runtimeSeq = 0;
let tunnelListSeq = 0;
let tunnelLoading = false;
let cardNodes = new Map();
let cardSigs = new Map();
let logTunnel = "";
let logTimer = null;
let logLoading = false;
let logRequestId = 0;
let lastLogText = null;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function setTunnelBusy(busy) {
    $("btn-refresh-tunnels").disabled = busy;
    $("btn-new-tunnel").disabled = busy;
    $("tunnel-cards").setAttribute("aria-busy", String(busy));
}

function setTunnelLoading(show) {
    $("tunnel-loading").hidden = !show;
    setTunnelBusy(show);
}

function cancelTunnelListLoad() {
    ++tunnelListSeq;
    tunnelLoading = false;
    setTunnelLoading(false);
}

function statusInfo(t) {
    const managed = runtimeByName.get(t.name);
    const conns = (t.conns || []).length;
    if (managed?.running) return { online: true, running: true, external: false, text: "运行中", error: "" };
    if (managed) return { online: false, running: false, external: false, text: "未运行", error: managed.exitError || "" };
    if (conns > 0) return { online: true, running: false, external: true, text: "已连接（外部）", error: "" };
    return { online: false, running: false, external: false, text: "未运行", error: "" };
}

function tunnelCardHTML(t) {
    const routes = t.routes || [];
    const state = statusInfo(t);
    const routeHTML = routes.length
        ? routes.map((r) => {
            const hasService = Boolean(r.service);
            const dnsTag = r.dnsBound === false ? '<span class="route-tag">未绑 DNS</span>' : "";
            const pathTag = r.path ? `<span class="route-tag path">${escapeHTML(r.path)}</span>` : "";
            const editAttrs = `data-edit-route="${escapeHTML(t.name)}" data-host="${escapeHTML(r.hostname)}" data-path="${escapeHTML(r.path || "")}"`;
            const serviceCell = hasService
                ? `<span class="route-value mono">${escapeHTML(r.service)}</span>
                   <button class="btn small" ${editAttrs}>修改</button>`
                : `<span class="route-value muted">未配置本地端口</span>
                   <button class="btn small" ${editAttrs}>配置端口</button>`;
            return `
            <div class="route-pair ${hasService ? "" : "unconfigured"}">
                <div class="route-line">
                    <span class="route-label">域名</span>
                    <span class="route-value mono">${escapeHTML(r.hostname)}${pathTag}${dnsTag}</span>
                </div>
                <div class="route-line">
                    <span class="route-label">本地</span>
                    ${serviceCell}
                </div>
            </div>`;
        }).join("")
        : `<div class="route-empty">尚未绑定域名<span class="hint">点击「绑定域名」填写域名和本地端口</span></div>`;
    const created = t.createdAt ? new Date(t.createdAt).toLocaleString("zh-CN") : "";
    const action = state.running ? "停止隧道" : "启动隧道";
    const runSwitch = `<button class="run-switch ${state.running ? "on" : ""}" data-run-toggle="${escapeHTML(t.name)}" role="switch" aria-checked="${state.running}" title="${action}" aria-label="${action}"><span></span></button>`;
    return `
        <article class="tunnel-card" data-tunnel-card="${escapeHTML(t.name)}">
            <div class="tunnel-card-head">
                <div class="tunnel-identity">
                    <h2>${escapeHTML(t.name)}</h2>
                    <span class="tunnel-status ${state.online ? "online" : state.error ? "error" : ""}" data-runtime-status title="${escapeHTML(state.error)}"><i></i>${escapeHTML(state.text)}</span>
                </div>
                <div class="tunnel-actions">
                    ${runSwitch}
                    <button class="btn small soft" data-add-route="${escapeHTML(t.name)}">绑定域名</button>
                </div>
            </div>
            <div class="tunnel-routes">${routeHTML}</div>
            <div class="tunnel-card-foot">
                <span class="mono tunnel-id" title="${escapeHTML(t.id)}">${escapeHTML(t.id)}</span>
                <span class="tunnel-time">${escapeHTML(created)}</span>
                <button class="btn small" data-logs="${escapeHTML(t.name)}">日志</button>
                <button class="btn small danger" data-delete="${escapeHTML(t.name)}">删除</button>
            </div>
        </article>`;
}

function pendingTunnelCardHTML(name) {
    return `
        <article class="tunnel-card pending" data-pending-card="${escapeHTML(name)}" aria-busy="true">
            <div class="tunnel-card-head">
                <div class="tunnel-identity">
                    <h2>${escapeHTML(name)}</h2>
                    <span class="tunnel-status"><span class="spinner" aria-hidden="true"></span>正在创建…</span>
                </div>
            </div>
        </article>`;
}

function renderTunnelCards() {
    const html = tunnelViews.map(tunnelCardHTML).join("") + [...pendingTunnelCreates].map(pendingTunnelCardHTML).join("");
    $("tunnel-cards").innerHTML = html;
    $("tunnel-empty").hidden = tunnelViews.length > 0 || pendingTunnelCreates.size > 0;
    indexTunnelCards();
}

function tunnelRuntimeSignature(state) {
    return [state.online, state.running, state.external, state.text, state.error].join("|");
}

function indexTunnelCards() {
    cardNodes = new Map();
    cardSigs = new Map();
    document.querySelectorAll("[data-tunnel-card]").forEach((card) => {
        const name = card.dataset.tunnelCard;
        cardNodes.set(name, {
            status: card.querySelector("[data-runtime-status]"),
            toggle: card.querySelector("[data-run-toggle]"),
        });
        const view = tunnelViewByName.get(name);
        if (view) cardSigs.set(name, tunnelRuntimeSignature(statusInfo(view)));
    });
}

function updateRuntimeUI() {
    for (const [name, nodes] of cardNodes) {
        const view = tunnelViewByName.get(name);
        if (!view) continue;
        const state = statusInfo(view);
        const sig = tunnelRuntimeSignature(state);
        if (cardSigs.get(name) === sig) continue;
        cardSigs.set(name, sig);
        if (nodes.status) {
            nodes.status.className = `tunnel-status ${state.online ? "online" : state.error ? "error" : ""}`;
            nodes.status.innerHTML = `<i></i>${escapeHTML(state.text)}`;
            nodes.status.title = state.error;
        }
        if (nodes.toggle) {
            const action = state.running ? "停止隧道" : "启动隧道";
            nodes.toggle.classList.toggle("on", state.running);
            nodes.toggle.setAttribute("aria-checked", String(state.running));
            nodes.toggle.title = action;
            nodes.toggle.setAttribute("aria-label", action);
        }
    }
}

async function fetchRuntime() {
    const accountID = activeAccount?.id || "";
    const seq = ++runtimeSeq;
    const list = (await Tunnels.Runtime()) ?? [];
    if (seq !== runtimeSeq || (activeAccount?.id || "") !== accountID) return false;
    runtimeByName = new Map(
        list.filter((r) => !accountID || r.accountId === accountID).map((r) => [r.name, r]),
    );
    return true;
}

function canPollTunnels() {
    return !document.hidden && $("page-tunnels").classList.contains("active");
}

function stopRuntimePolling() {
    clearTimeout(runtimeTimer);
    runtimeTimer = null;
}

function startRuntimePolling() {
    stopRuntimePolling();
    if (!tunnelViews.length || !canPollTunnels()) return;
    runtimeTimer = setTimeout(pollRuntime, 2200);
}

async function pollRuntime() {
    runtimeTimer = null;
    if (!tunnelViews.length || !canPollTunnels()) return;
    const accountID = activeAccount?.id || "";
    const seq = ++runtimeSeq;
    try {
        const list = (await Tunnels.Runtime()) ?? [];
        if (seq !== runtimeSeq || (activeAccount?.id || "") !== accountID) return;
        runtimeByName = new Map(
            list.filter((r) => !accountID || r.accountId === accountID).map((r) => [r.name, r]),
        );
        updateRuntimeUI();
    } catch {}
    if (seq === runtimeSeq && canPollTunnels() && tunnelViews.length) {
        runtimeTimer = setTimeout(pollRuntime, 2200);
    }
}

async function loadTunnels() {
    const seq = ++tunnelListSeq;
    const accountID = activeAccount?.id || "";
    ++runtimeSeq;
    stopRuntimePolling();
    notice("tunnel-notice", "", "");
    const hadCards = tunnelViews.length > 0;
    tunnelLoading = true;
    if (hadCards) setTunnelBusy(true);
    else setTunnelLoading(true);
    try {
        const result = await Tunnels.List();
        if (seq !== tunnelListSeq || (activeAccount?.id || "") !== accountID) return;
        if (accountID && result?.accountId && result.accountId !== accountID) return;
        try { await fetchRuntime(); } catch {}
        if (seq !== tunnelListSeq || (activeAccount?.id || "") !== accountID) return;
        const list = result?.tunnels ?? [];
        tunnelViews = list;
        tunnelViewByName = new Map(list.map((t) => [t.name, t]));
        $("tunnel-auth").hidden = true;
        renderTunnelCards();
        if (result?.routesError) {
            notice("tunnel-notice", "error", `部分信息读取失败：${result.routesError}`);
        }
        startRuntimePolling();
    } catch (e) {
        if (seq !== tunnelListSeq) return;
        const message = errText(e);
        const missingCert = message.includes("未找到 cert.pem");
        $("tunnel-auth").hidden = !missingCert;
        if (!missingCert) notice("tunnel-notice", "error", message);
        if (missingCert) resumeLoginIfRunning();
        tunnelViews = [];
        tunnelViewByName = new Map();
        runtimeByName = new Map();
        cardNodes = new Map();
        cardSigs = new Map();
        $("tunnel-cards").replaceChildren();
        $("tunnel-empty").hidden = true;
        stopRuntimePolling();
    } finally {
        if (seq === tunnelListSeq) {
            tunnelLoading = false;
            setTunnelLoading(false);
        }
    }
}

async function toggleTunnel(name, card) {
    if (tunnelLoading || deletingTunnels.has(name)) return;
    const accountID = activeAccount?.id || "";
    const managed = runtimeByName.get(name);
    const wasRunning = Boolean(managed?.running);
    const toggle = card.querySelector("[data-run-toggle]");
    if (toggle) toggle.disabled = true;
    card.classList.add("runtime-busy");
    try {
        if (wasRunning) {
            await Tunnels.Stop(name);
            if ((activeAccount?.id || "") !== accountID) return;
            toast(`已停止 ${name}`);
        } else {
            await Tunnels.Start(name);
            if ((activeAccount?.id || "") !== accountID) return;
            toast(`已启动 ${name}`);
            await sleep(450);
        }
        if ((activeAccount?.id || "") !== accountID) return;
        const applied = await fetchRuntime();
        if (!applied) return;
        updateRuntimeUI();
        if (!wasRunning) {
            const current = runtimeByName.get(name);
            if (current && !current.running) {
                const logs = await Tunnels.Logs(name);
                if ((activeAccount?.id || "") !== accountID) return;
                const last = (logs || "").trim().split("\n").pop() || "隧道进程已退出";
                notice("tunnel-notice", "error", `隧道启动后退出：${last}`);
            }
        }
    } catch (e) {
        if ((activeAccount?.id || "") === accountID) notice("tunnel-notice", "error", errText(e));
    } finally {
        card.classList.remove("runtime-busy");
        if (toggle) toggle.disabled = false;
    }
}

function scheduleLogRefresh() {
    clearTimeout(logTimer);
    logTimer = null;
    if (!logTunnel || document.hidden || !$("log-dialog").open) return;
    logTimer = setTimeout(() => loadLogs(true), 1800);
}

async function loadLogs(auto = false) {
    const name = logTunnel;
    if (!name) return;
    if (auto && logLoading) return;
    const req = ++logRequestId;
    logLoading = true;
    try {
        const text = (await Tunnels.Logs(name)) ?? "";
        if (req !== logRequestId || name !== logTunnel) return;
        const box = $("log-output");
        const display = text || "暂无日志";
        if (display !== lastLogText) {
            const first = lastLogText === null;
            const atBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 36;
            lastLogText = display;
            box.textContent = display;
            if (first || atBottom || !auto) box.scrollTop = box.scrollHeight;
        }
    } catch (e) {
        if (req === logRequestId && name === logTunnel && !auto) {
            $("log-output").textContent = errText(e);
        }
    } finally {
        if (req === logRequestId) {
            logLoading = false;
            if (name === logTunnel) scheduleLogRefresh();
        }
    }
}

function openLogDialog(name) {
    stopLogPolling();
    logTunnel = name;
    ++logRequestId;
    lastLogText = null;
    logLoading = false;
    $("log-dialog-title").textContent = `运行日志 · ${name}`;
    $("log-dialog-subtitle").textContent = "启动隧道后会实时追加；关闭弹窗即停止刷新。";
    $("log-output").textContent = "读取中…";
    if (!$("log-dialog").open) $("log-dialog").showModal();
    loadLogs(false);
}

function stopLogPolling() {
    clearTimeout(logTimer);
    logTimer = null;
}

function resetLogState() {
    ++logRequestId;
    logTunnel = "";
    lastLogText = null;
    logLoading = false;
    stopLogPolling();
}

function closeLogDialog() {
    resetLogState();
    const dialog = $("log-dialog");
    if (dialog.open) dialog.close();
}

$("btn-log-close").addEventListener("click", closeLogDialog);
$("btn-log-refresh").addEventListener("click", () => loadLogs(false));
$("log-dialog").addEventListener("close", resetLogState);
$("log-dialog").addEventListener("click", (ev) => {
    if (ev.target === $("log-dialog")) closeLogDialog();
});

document.addEventListener("visibilitychange", () => {
    if (document.hidden) {
        stopRuntimePolling();
        stopLogPolling();
        stopFrpPolling();
        stopQuickPolling();
    } else {
        if (canPollTunnels()) pollRuntime();
        if (logTunnel && $("log-dialog").open) loadLogs(true);
        if (frpActive()) refreshFrpRuntime();
        if (frpLogProxy && $("frp-log-dialog").open) loadFrpLogs(true);
        if (currentPage() === "quick") pollQuickTunnel();
    }
});

$("btn-refresh-tunnels").addEventListener("click", loadTunnels);

$("btn-new-tunnel").addEventListener("click", async () => {
    if (tunnelLoading) return;
    const raw = prompt("隧道名称（字母、数字、连字符）：", "");
    if (raw === null) return;
    const name = raw.trim();
    if (!name) {
        notice("tunnel-notice", "error", "请填写隧道名称");
        return;
    }
    if (tunnelViewByName.has(name) || pendingTunnelCreates.has(name)) {
        notice("tunnel-notice", "error", `隧道 ${name} 已存在或正在创建`);
        return;
    }
    const accountID = activeAccount?.id || "";
    const btn = $("btn-new-tunnel");
    btn.disabled = true;
    btn.setAttribute("aria-busy", "true");
    notice("tunnel-notice", "", "");
    pendingTunnelCreates.add(name);
    renderTunnelCards();
    try {
        const t = await Tunnels.Create(name);
        pendingTunnelCreates.delete(name);
        if ((activeAccount?.id || "") !== accountID) return;
        const createdName = t?.name || name;
        if (!tunnelViewByName.has(createdName)) {
            const created = {
                id: t?.id || "",
                name: createdName,
                createdAt: t?.createdAt || new Date().toISOString(),
                conns: t?.conns || [],
                routes: t?.routes || [],
            };
            tunnelViews = [...tunnelViews, created];
            tunnelViewByName = new Map(tunnelViews.map((v) => [v.name, v]));
        }
        cancelTunnelListLoad();
        renderTunnelCards();
        startRuntimePolling();
        toast(`已创建隧道 ${createdName}`);
    } catch (e) {
        pendingTunnelCreates.delete(name);
        if ((activeAccount?.id || "") === accountID) {
            renderTunnelCards();
            notice("tunnel-notice", "error", errText(e));
        }
    } finally {
        btn.removeAttribute("aria-busy");
        btn.disabled = tunnelLoading;
    }
});

function normalizeHostname(value) {
    return String(value || "").trim().toLowerCase().replace(/\.$/, "");
}

function validHostname(hostname) {
    if (!hostname || hostname.length > 253) return false;
    const labels = hostname.split(".");
    if (labels.length < 2) return false;
    return labels.every((label) =>
        label.length >= 1 && label.length <= 63 && /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(label));
}

function mergeDomainSuffixes(...lists) {
    const set = new Set();
    for (const list of lists) {
        for (const raw of list || []) {
            const suffix = normalizeHostname(raw);
            if (suffix) set.add(suffix);
        }
    }
    return [...set].sort();
}

function localDomainSuffixes() {
    const set = new Set();
    for (const t of tunnelViews) {
        for (const r of t.routes || []) {
            const host = normalizeHostname(r.hostname);
            const dot = host.indexOf(".");
            if (dot > 0 && dot < host.length - 1 && !host.endsWith(".cfargotunnel.com")) {
                set.add(host.slice(dot + 1));
            }
        }
    }
    return [...set];
}

function fetchRouteDomainSuffixes(accountID) {
    if (!accountID) return Promise.reject(new Error("当前没有可用账号"));
    if (!routeDomainRequests.has(accountID)) {
        const request = Tunnels.DomainSuffixes().then((remote) => {
            const names = mergeDomainSuffixes(remote || []);
            routeDomainCache.set(accountID, names);
            routeDomainErrors.delete(accountID);
            return names;
        }).catch((e) => {
            routeDomainErrors.set(accountID, errText(e));
            throw e;
        }).finally(() => {
            routeDomainRequests.delete(accountID);
        });
        routeDomainRequests.set(accountID, request);
    }
    return routeDomainRequests.get(accountID);
}

function warmRouteDomainSuffixes() {
    const accountID = activeAccount?.id || "";
    if (!accountID || routeDomainCache.has(accountID) || routeDomainRequests.has(accountID)) return;
    fetchRouteDomainSuffixes(accountID).catch(() => {});
}

function setRouteDomainOptions(suffixes, preferred = null) {
    const select = $("route-domain-suffix");
    const options = [...suffixes];
    routeDomainOptions = options;
    const previous = preferred !== null ? preferred : select.value;
    if (!options.length) {
        select.innerHTML = '<option value="">暂无可用域名后缀</option>';
        select.disabled = true;
        return;
    }
    select.disabled = false;
    select.innerHTML = options
        .map((suffix) => `<option value="${escapeHTML(suffix)}">${escapeHTML(suffix)}</option>`)
        .join("");
    select.value = previous && options.includes(previous) ? previous : options[0];
}

function updateRouteSubmitState() {
    const btn = $("btn-route-submit");
    if (!btn) return;
    if (routeDialogMode === "add") {
        const blocked = routeDomainLoading || !routeDomainOptions.length;
        btn.disabled = blocked;
        btn.title = blocked ? (routeDomainLoading ? "正在读取域名后缀…" : "暂无可用域名后缀") : "";
    } else {
        btn.disabled = false;
        btn.title = "";
    }
}

function prepareRouteDomainSuffixes(force = false) {
    const accountID = activeAccount?.id || "";
    const seq = ++routeDomainSeq;
    const cached = routeDomainCache.get(accountID) || [];
    const local = localDomainSuffixes();
    const known = cached.length ? cached : local;
    const cachedError = routeDomainErrors.get(accountID) || "";
    routeSuffixTouched = false;
    $("btn-route-domain-retry").hidden = true;
    if (known.length) {
        setRouteDomainOptions(known);
        routeDomainLoading = false;
        $("route-domain-hint").textContent = cachedError
            ? "未能刷新云端域名列表，已使用已缓存的域名后缀。"
            : ROUTE_SUFFIX_HINT;
        $("btn-route-domain-retry").hidden = !cachedError;
        updateRouteSubmitState();
    } else {
        routeDomainLoading = true;
        routeDomainOptions = [];
        const select = $("route-domain-suffix");
        select.disabled = true;
        select.innerHTML = '<option value="">正在读取域名后缀…</option>';
        $("route-domain-hint").textContent = "正在读取当前账号的域名后缀…";
        updateRouteSubmitState();
    }
    if (cached.length && !cachedError && !force) return;
    fetchRouteDomainSuffixes(accountID).then((names) => {
        if (seq !== routeDomainSeq || !$("route-dialog").open || routeDialogMode !== "add" || (activeAccount?.id || "") !== accountID) return;
        routeDomainLoading = false;
        const current = $("route-domain-suffix").value;
        const options = names.length ? names : mergeDomainSuffixes(localDomainSuffixes(), routeDomainCache.get(accountID) || []);
        setRouteDomainOptions(options, routeSuffixTouched ? current : "");
        $("route-domain-hint").textContent = options.length
            ? ROUTE_SUFFIX_HINT
            : "当前账号下没有可用域名后缀，请先在 Cloudflare 添加域名。";
        $("btn-route-domain-retry").hidden = true;
        updateRouteSubmitState();
    }).catch((e) => {
        if (seq !== routeDomainSeq || !$("route-dialog").open || routeDialogMode !== "add" || (activeAccount?.id || "") !== accountID) return;
        routeDomainLoading = false;
        const current = $("route-domain-suffix").value;
        const fallback = mergeDomainSuffixes(routeDomainCache.get(accountID) || [], localDomainSuffixes());
        if (fallback.length) {
            setRouteDomainOptions(fallback, routeSuffixTouched ? current : "");
            $("route-domain-hint").textContent = "未能读取云端域名列表，已使用当前可用的域名后缀。";
        } else {
            setRouteDomainOptions([]);
            $("route-domain-hint").textContent = `读取域名后缀失败：${errText(e)}`;
        }
        $("btn-route-domain-retry").hidden = false;
        updateRouteSubmitState();
    });
}

function parseServiceForForm(service) {
    const raw = String(service || "").trim();
    if (!raw) return { protocol: "http", host: "127.0.0.1", port: "", custom: "" };
    if (/^\d+$/.test(raw)) return { protocol: "http", host: "127.0.0.1", port: raw, custom: "" };
    const match = raw.match(/^([a-zA-Z][a-zA-Z0-9+.-]*):\/\/([^/\s:?#]+)(?::(\d{1,5}))?\/?$/);
    if (match && ["http", "https", "ssh", "tcp", "rdp"].includes(match[1].toLowerCase()) && match[3]) {
        return { protocol: match[1].toLowerCase(), host: match[2], port: match[3], custom: "" };
    }
    return { protocol: ROUTE_CUSTOM, host: "127.0.0.1", port: "", custom: raw };
}

function syncRouteServiceMode() {
    const custom = $("route-protocol").value === ROUTE_CUSTOM;
    $("route-custom-service-field").hidden = !custom;
    $("route-service-host-field").hidden = custom;
    $("route-port-field").hidden = custom;
    $("route-port-presets").hidden = custom;
    $("route-service-builder").classList.toggle("custom", custom);
    updateRouteServicePreview();
}

function updateRouteServicePreview() {
    const protocol = $("route-protocol").value;
    const hint = $("route-service-preview");
    if (protocol === ROUTE_CUSTOM) {
        hint.textContent = "请输入完整本地服务地址，例如 http://127.0.0.1:8080 或 ssh://localhost:22。";
        return;
    }
    const host = $("route-service-host").value.trim() || "127.0.0.1";
    const port = $("route-port").value.trim();
    hint.textContent = port
        ? `将使用 ${protocol}://${host}:${port}`
        : `默认本机地址 ${host}，只需填写端口。`;
}

function openRouteDialog(mode, tunnel, hostname = "", path = "") {
    routeDialogMode = mode;
    const view = tunnelViewByName.get(tunnel);
    const route = hostname
        ? (view?.routes || []).find((r) => r.hostname === hostname && (r.path || "") === path)
        : null;
    const parsed = parseServiceForForm(mode === "edit" ? (route?.service || "") : "");
    $("route-tunnel").value = tunnel;
    $("route-path").value = path;
    $("route-path").readOnly = mode === "edit";
    $("route-hostname").value = normalizeHostname(hostname);
    $("route-prefix").value = "";
    $("route-service").value = parsed.custom;
    $("route-protocol").value = parsed.protocol;
    $("route-service-host").value = parsed.host;
    $("route-port").value = parsed.port;
    $("route-domain-block").hidden = mode === "edit";
    $("route-dialog-title").textContent = mode === "edit" ? "配置本地端口" : "绑定域名";
    $("route-dialog-subtitle").textContent = mode === "edit"
        ? `为 ${hostname}${path || ""} 指定本机服务地址`
        : `通过隧道 ${tunnel} 暴露本机服务`;
    $("btn-route-submit").textContent = mode === "edit" ? "保存端口" : "保存并绑定";
    notice("route-dialog-notice", "", "");
    syncRouteServiceMode();
    $("route-dialog").showModal();
    if (mode === "add") prepareRouteDomainSuffixes();
    else updateRouteSubmitState();
    const focusEl = mode === "edit"
        ? ($("route-protocol").value === ROUTE_CUSTOM ? $("route-service") : $("route-port"))
        : $("route-prefix");
    setTimeout(() => focusEl.focus(), 0);
}

function closeRouteDialog() {
    const dialog = $("route-dialog");
    ++routeDomainSeq;
    routeDomainLoading = false;
    if (dialog.open) dialog.close();
}

$("btn-route-close").addEventListener("click", closeRouteDialog);
$("btn-route-cancel").addEventListener("click", closeRouteDialog);
$("route-dialog").addEventListener("click", (ev) => {
    if (ev.target === $("route-dialog")) closeRouteDialog();
});
$("route-domain-suffix").addEventListener("change", () => {
    routeSuffixTouched = true;
});
$("btn-route-domain-retry").addEventListener("click", () => prepareRouteDomainSuffixes(true));
$("route-protocol").addEventListener("change", syncRouteServiceMode);
for (const id of ["route-service-host", "route-port", "route-service"]) {
    $(id).addEventListener("input", updateRouteServicePreview);
}
$("route-port-presets").addEventListener("click", (ev) => {
    const chip = ev.target.closest("[data-port-preset]");
    if (!chip) return;
    $("route-port").value = chip.dataset.portPreset;
    updateRouteServicePreview();
    $("route-port").focus();
});

$("route-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const tunnel = $("route-tunnel").value;
    let hostname = normalizeHostname($("route-hostname").value);
    if (routeDialogMode === "add") {
        if (routeDomainLoading) {
            notice("route-dialog-notice", "error", "正在读取域名后缀，请稍候…");
            return;
        }
        const suffix = $("route-domain-suffix").value;
        if (!suffix || !routeDomainOptions.includes(suffix)) {
            notice("route-dialog-notice", "error", "未读取到可用域名后缀，请点击「重试」刷新");
            return;
        }
        const prefix = $("route-prefix").value.trim().toLowerCase().replace(/^\.+|\.+$/g, "");
        if (!prefix) {
            notice("route-dialog-notice", "error", "请填写域名前缀");
            $("route-prefix").focus();
            return;
        }
        if (!/^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$/.test(prefix) || prefix.includes("..")) {
            notice("route-dialog-notice", "error", "前缀仅支持字母、数字、连字符和点，且不能以连字符或点开头结尾");
            $("route-prefix").focus();
            return;
        }
        hostname = `${prefix}.${suffix}`;
        if (!validHostname(hostname)) {
            notice("route-dialog-notice", "error", "域名格式不正确，请检查前缀和域名后缀");
            $("route-prefix").focus();
            return;
        }
        $("route-hostname").value = hostname;
    }
    if (!hostname) {
        notice("route-dialog-notice", "error", "请填写要绑定的域名");
        return;
    }
    const path = $("route-path").value.trim();
    if (path && (!path.startsWith("/") || /\s/.test(path))) {
        notice("route-dialog-notice", "error", "路径需以 / 开头且不含空白");
        $("route-path").focus();
        return;
    }
    const protocol = $("route-protocol").value;
    let service = "";
    if (protocol === ROUTE_CUSTOM) {
        service = $("route-service").value.trim();
        if (!service) {
            notice("route-dialog-notice", "error", "请填写完整本地服务地址");
            $("route-service").focus();
            return;
        }
    } else {
        const host = $("route-service-host").value.trim();
        const port = $("route-port").value.trim();
        if (!host) {
            notice("route-dialog-notice", "error", "请填写本机地址，例如 127.0.0.1");
            $("route-service-host").focus();
            return;
        }
        if (/\s|\//.test(host)) {
            notice("route-dialog-notice", "error", "本机地址不能包含空白或斜杠");
            $("route-service-host").focus();
            return;
        }
        const portNum = Number(port);
        if (!/^\d+$/.test(port) || portNum < 1 || portNum > 65535) {
            notice("route-dialog-notice", "error", "端口需为 1-65535 的数字");
            $("route-port").focus();
            return;
        }
        service = `${protocol}://${host}:${port}`;
    }
    const btn = $("btn-route-submit");
    btn.disabled = true;
    btn.textContent = routeDialogMode === "edit" ? "保存中…" : "绑定中…";
    try {
        const wasRunning = Boolean(runtimeByName.get(tunnel)?.running);
        if (path) {
            await Tunnels.BindRoutePath(tunnel, hostname, path, service);
        } else {
            await Tunnels.BindRoute(tunnel, hostname, service);
        }
        if (wasRunning) await Tunnels.Restart(tunnel);
        closeRouteDialog();
        toast(wasRunning ? `已保存并重启 ${tunnel}` : routeDialogMode === "edit" ? `已保存 ${hostname}${path} 的本地端口` : `已绑定 ${hostname}${path}`);
        await loadTunnels();
    } catch (e) {
        notice("route-dialog-notice", "error", errText(e));
    } finally {
        btn.textContent = routeDialogMode === "edit" ? "保存端口" : "保存并绑定";
        updateRouteSubmitState();
    }
});

$("tunnel-cards").addEventListener("click", async (ev) => {
    const runToggle = ev.target.closest("[data-run-toggle]");
    if (runToggle) {
        await toggleTunnel(runToggle.dataset.runToggle, runToggle.closest(".tunnel-card"));
        return;
    }
    const logsBtn = ev.target.closest("[data-logs]");
    if (logsBtn) {
        openLogDialog(logsBtn.dataset.logs);
        return;
    }
    const addBtn = ev.target.closest("[data-add-route]");
    if (addBtn) {
        openRouteDialog("add", addBtn.dataset.addRoute);
        return;
    }
    const editBtn = ev.target.closest("[data-edit-route]");
    if (editBtn) {
        openRouteDialog("edit", editBtn.dataset.editRoute, editBtn.dataset.host, editBtn.dataset.path || "");
        return;
    }
    const delBtn = ev.target.closest("[data-delete]");
    if (delBtn) {
        const del = delBtn.dataset.delete;
        if (deletingTunnels.has(del)) return;
        if (!confirm(`确定删除隧道 ${del}？此操作不可撤销。`)) return;
        const accountID = activeAccount?.id || "";
        deletingTunnels.add(del);
        const card = delBtn.closest(".tunnel-card");
        const toggle = card?.querySelector("[data-run-toggle]");
        delBtn.disabled = true;
        delBtn.textContent = "删除中…";
        if (toggle) toggle.disabled = true;
        card?.classList.add("runtime-busy");
        try {
            await Tunnels.Delete(del, true);
            if ((activeAccount?.id || "") !== accountID) return;
            tunnelViews = tunnelViews.filter((t) => t.name !== del);
            tunnelViewByName = new Map(tunnelViews.map((t) => [t.name, t]));
            runtimeByName.delete(del);
            deletingTunnels.delete(del);
            if (logTunnel === del) closeLogDialog();
            cancelTunnelListLoad();
            renderTunnelCards();
            if (tunnelViews.length) startRuntimePolling();
            else stopRuntimePolling();
            toast(`已删除 ${del}`);
        } catch (e) {
            deletingTunnels.delete(del);
            if ((activeAccount?.id || "") === accountID) {
                delBtn.disabled = false;
                delBtn.textContent = "删除";
                if (toggle) toggle.disabled = false;
                card?.classList.remove("runtime-busy");
                notice("tunnel-notice", "error", errText(e));
            }
        }
    }
});

/* ---------- ingress ---------- */
let ingressState = { tunnel: "", credentialsFile: "", ingress: [] };
let ingressSeq = 0;
let ingressLoading = false;
let ingressSaving = false;

function isCatchAll(rule) {
    return !rule.hostname && !rule.path && rule.service === "http_status:404";
}

function updateIngressEmpty() {
    $("ingress-empty").hidden = ingressLoading || ingressState.ingress.length > 0;
}

function updateIngressControls() {
    const busy = ingressLoading || ingressSaving;
    $("btn-ingress-add").disabled = busy;
    $("btn-ingress-save").disabled = busy;
    $("btn-ingress-validate").disabled = busy;
    $("ingress-loading").hidden = !ingressLoading;
    $("ingress-rows").setAttribute("aria-busy", String(busy));
    $("ingress-rows").querySelectorAll("input, button").forEach((el) => { el.disabled = ingressSaving; });
    updateIngressEmpty();
}

function setIngressLoading(show) {
    ingressLoading = show;
    updateIngressControls();
}

function renderIngress() {
    const rules = ingressState.ingress;
    const rows = $("ingress-rows");
    rows.innerHTML = rules.map((r, i) => `
        <tr>
            <td data-label="域名"><input type="text" aria-label="域名" data-field="hostname" data-index="${i}" value="${escapeHTML(r.hostname || "")}" placeholder="例如 ssh.example.com"/></td>
            <td data-label="路径"><input type="text" aria-label="路径" data-field="path" data-index="${i}" value="${escapeHTML(r.path || "")}" placeholder="可选，如 /api"/></td>
            <td data-label="源站服务"><input type="text" aria-label="源站服务" data-field="service" data-index="${i}" value="${escapeHTML(r.service || "")}" placeholder="例如 ssh://localhost:22"/></td>
            <td class="right"><button class="btn small danger" data-remove="${i}">删除</button></td>
        </tr>`).join("");
    $("ingress-rows").querySelectorAll("input, button").forEach((el) => { el.disabled = ingressSaving; });
    updateIngressEmpty();
}

function syncIngressFromDOM() {
    const rules = [];
    document.querySelectorAll("#ingress-rows tr").forEach((tr) => {
        const hostname = tr.querySelector('[data-field="hostname"]').value.trim();
        const path = tr.querySelector('[data-field="path"]').value.trim();
        const service = tr.querySelector('[data-field="service"]').value.trim();
        rules.push({ hostname, path, service });
    });
    return rules;
}

async function loadIngress() {
    const seq = ++ingressSeq;
    notice("ingress-notice", "", "");
    ingressState = { tunnel: "", credentialsFile: "", ingress: [] };
    $("ingress-rows").replaceChildren();
    setIngressLoading(true);
    try {
        const cfg = await Ingress.Load();
        if (seq !== ingressSeq) return;
        ingressState = {
            tunnel: cfg.tunnel || "",
            credentialsFile: cfg.credentialsFile || "",
            ingress: (cfg.ingress || []).filter((r) => !isCatchAll(r)),
        };
        renderIngress();
    } catch (e) {
        if (seq !== ingressSeq) return;
        ingressState = { tunnel: "", credentialsFile: "", ingress: [] };
        renderIngress();
        notice("ingress-notice", "error", errText(e));
    } finally {
        if (seq === ingressSeq) setIngressLoading(false);
    }
}

$("btn-ingress-add").addEventListener("click", () => {
    if (ingressLoading || ingressSaving) return;
    const current = syncIngressFromDOM();
    ingressState.ingress = [...current, { hostname: "", path: "", service: "" }];
    renderIngress();
    const inputs = $("ingress-rows").querySelectorAll('[data-field="hostname"]');
    inputs[inputs.length - 1]?.focus();
});

$("ingress-rows").addEventListener("click", (ev) => {
    if (ingressSaving) return;
    const idx = ev.target.closest("[data-remove]")?.dataset.remove;
    if (idx === undefined) return;
    const current = syncIngressFromDOM();
    current.splice(Number(idx), 1);
    ingressState.ingress = current;
    renderIngress();
});

$("btn-ingress-save").addEventListener("click", async () => {
    if (ingressLoading || ingressSaving) return;
    const rules = syncIngressFromDOM().filter((r) => r.hostname || r.path || r.service);
    const seen = new Set();
    for (const r of rules) {
        if (!r.hostname) {
            notice("ingress-notice", "error", "请填写域名");
            return;
        }
        if (r.path && !r.path.startsWith("/")) {
            notice("ingress-notice", "error", "路径需以 / 开头");
            return;
        }
        if (!r.service) {
            notice("ingress-notice", "error", "每条规则都需要填写服务（源站）地址");
            return;
        }
        const key = `${r.hostname.toLowerCase()}\u0000${r.path}`;
        if (seen.has(key)) {
            notice("ingress-notice", "error", `存在重复规则：${r.hostname}${r.path}`);
            return;
        }
        seen.add(key);
    }
    const payloadRules = rules.map((r) => (r.path
        ? { hostname: r.hostname, path: r.path, service: r.service }
        : { hostname: r.hostname, service: r.service }));
    const cfg = {
        tunnel: ingressState.tunnel,
        credentialsFile: ingressState.credentialsFile,
        ingress: [...payloadRules, { service: "http_status:404" }],
    };
    const seq = ingressSeq;
    ingressSaving = true;
    updateIngressControls();
    try {
        await Ingress.Save(cfg);
        if (seq !== ingressSeq) return;
        ingressState.ingress = rules;
        notice("ingress-notice", "ok", "已保存");
        toast("端口规则已保存");
    } catch (e) {
        if (seq === ingressSeq) notice("ingress-notice", "error", errText(e));
    } finally {
        if (seq === ingressSeq) {
            ingressSaving = false;
            updateIngressControls();
        }
    }
});

$("btn-ingress-validate").addEventListener("click", async () => {
    if (ingressLoading || ingressSaving) return;
    const seq = ingressSeq;
    ingressSaving = true;
    updateIngressControls();
    try {
        await Ingress.Validate();
        if (seq === ingressSeq) notice("ingress-notice", "ok", "校验通过");
    } catch (e) {
        if (seq === ingressSeq) notice("ingress-notice", "error", errText(e));
    } finally {
        if (seq === ingressSeq) {
            ingressSaving = false;
            updateIngressControls();
        }
    }
});

/* ---------- credentials ---------- */
let credentialsSeq = 0;

async function loadCredentials() {
    const seq = ++credentialsSeq;
    notice("cred-notice", "", "");
    try {
        const has = await Credentials.HasServiceToken();
        if (seq !== credentialsSeq) return;
        $("cred-status").textContent = has
            ? "已保存（Secret 不会回显）"
            : "尚未录入";
        if (has) {
            const masked = await Credentials.MaskedID();
            if (seq !== credentialsSeq) return;
            $("cred-id").placeholder = `已保存：${masked}`;
        }
    } catch (e) {
        if (seq === credentialsSeq) notice("cred-notice", "error", errText(e));
    }
}

$("btn-save-token").addEventListener("click", async () => {
    const id = $("cred-id").value.trim();
    const secret = $("cred-secret").value;
    try {
        await Credentials.SaveServiceToken(id, secret);
        notice("cred-notice", "ok", "Service Token 已加密保存");
        loadCredentials();
    } catch (e) {
        notice("cred-notice", "error", errText(e));
    } finally {
        $("cred-secret").value = "";
    }
});

$("btn-preview-ssh").addEventListener("click", async () => {
    try {
        const text = await Credentials.SSHConfigPreview(
            $("ssh-alias").value.trim(),
            $("ssh-host").value.trim(),
            $("ssh-user").value.trim(),
        );
        $("ssh-preview").textContent = text;
        $("ssh-preview").hidden = false;
    } catch (e) {
        notice("cred-notice", "error", errText(e));
    }
});

$("btn-write-wrapper").addEventListener("click", async () => {
    try {
        const path = await Credentials.WriteWrapper();
        notice("cred-notice", "ok", `包装脚本已写入：${path}`);
    } catch (e) {
        notice("cred-notice", "error", errText(e));
    }
});

/* ---------- init ---------- */
async function init() {
    await loadBrowserSettings();
    await loadDesktopSettings();
    await loadAccounts();
    try {
        const v = await Tunnels.Version();
        const number = v.match(/\b\d+\.\d+\.\d+\b/);
        $("version").textContent = number ? `v${number[0]}` : "版本未知";
        $("settings-version").textContent = v || "版本未知";
    } catch (e) {
        $("version").textContent = "不可用";
        $("settings-version").textContent = errText(e);
    }
    loadTunnels();
}

init();
