"""Headless browser harness: serves the real frontend with mock Wails bindings."""

from __future__ import annotations

import json
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

ROOT = Path(__file__).resolve().parents[1]

SERVICES = {
    "tunnelservice.js": ("Tunnels", ["BindRoute", "BindRoutePath", "Create", "Delete", "DomainSuffixes", "List", "LoginStatus", "Logs", "Restart", "RouteDNS", "Runtime", "Start", "StartLogin", "StartNewAccountLogin", "CancelLogin", "Stop", "Version"]),
    "ingressservice.js": ("Ingress", ["Load", "Save", "Validate"]),
    "credentialservice.js": ("Credentials", ["HasServiceToken", "MaskedID", "SSHConfigPreview", "SaveServiceToken", "WriteWrapper"]),
    "settingsservice.js": ("Settings", ["GetBrowser", "SaveBrowser", "SaveFrpcExe", "GetDesktopSettings", "SaveDesktopSettings"]),
    "accountservice.js": ("Accounts", ["Active", "Import", "List", "SetActive"]),
    "clouddnsservice.js": ("CloudDNS", ["AddCNAME", "DeleteRecord", "ListAccounts", "ListRecords", "ListZones", "SaveAccount"]),
    "frpservice.js": ("Frp", ["ConfigPreview", "DeleteProxy", "DeleteServer", "FrpcStatus", "ListProxies", "ListServers", "Logs", "Runtime", "SaveProxy", "SaveServer", "SetFrpcExe", "Start", "Stop", "WriteConfig"]),
    "quicktunnelservice.js": ("QuickTunnel", ["Logs", "OpenURL", "Start", "Status", "Stop"]),
}

MODULE_JS = {
    filename: "\n".join(
        [f"const api = () => window.__mocks.{key};"]
        + [f"export function {m}(...args) {{ return api().{m}(...args); }}" for m in methods]
    )
    for filename, (key, methods) in SERVICES.items()
}

RUNTIME_JS = """
export const Dialogs = {
    OpenFile: async (...args) => {
        if (window.__mocks.Dialogs?.OpenFile) return window.__mocks.Dialogs.OpenFile(...args);
        return [];
    },
};
export const Events = {};
"""


def init_script(fixture: dict, extra: str = "") -> str:
    """Build an init script exposing fixture state and mock service methods."""
    data = json.dumps(fixture, ensure_ascii=False)
    return f"""
const FIXTURE = {data};
const clone = (v) => (v == null ? v : JSON.parse(JSON.stringify(v)));
const active = () => (FIXTURE.accounts.find((a) => a.active) || FIXTURE.accounts[0] || {{}});
window.__state = {{
    activeAccount: active().id || "",
    accounts: FIXTURE.accounts || [],
    domains: FIXTURE.domains || [],
    tunnels: FIXTURE.tunnels || {{}},
    runtimes: FIXTURE.runtimes || {{}},
    tunnelLogs: FIXTURE.tunnelLogs || {{}},
    frpServers: FIXTURE.frpServers || [],
    frpProxies: FIXTURE.frpProxies || [],
    frpRuntime: FIXTURE.frpRuntime || [],
    frpLogs: FIXTURE.frpLogs || {{}},
    dnsAccounts: FIXTURE.dnsAccounts || [],
    dnsZones: FIXTURE.dnsZones || {{}},
    dnsRecords: FIXTURE.dnsRecords || {{}},
    ingressConfig: FIXTURE.ingressConfig || {{ tunnel: "", credentialsFile: "", ingress: [] }},
    desktopSettings: FIXTURE.desktopSettings || {{ minimizeToTray: false, launchAtStartup: false }},
    quickTunnel: FIXTURE.quickTunnel || {{ running: false, starting: false, url: "", localService: "", startedAt: "", error: "" }},
    quickLogs: FIXTURE.quickLogs || "",
    tunnelLog: [],
}};
window.__calls = [];
window.__hooks = {{}};
window.__savedIngress = null;
window.__savedFrpcExe = null;
const rec = (name, args) => {{ window.__calls.push({{ name, args }}); }};
const callCount = (name) => window.__calls.filter((c) => c.name === name).length;
window.__callCount = callCount;
const ok = async () => {{}};
const errLog = [];
window.__mocks = {{
    Tunnels: {{
        BindRoute: async (...a) => {{ rec("Tunnels.BindRoute", a); }},
        BindRoutePath: async (...a) => {{ rec("Tunnels.BindRoutePath", a); }},
        Create: async (name) => {{ rec("Tunnels.Create", [name]); return {{ id: "new-id", name }}; }},
        Delete: async (...a) => {{ rec("Tunnels.Delete", a); }},
        DomainSuffixes: async (...a) => {{
            rec("Tunnels.DomainSuffixes", a);
            if (window.__hooks.DomainSuffixes) return window.__hooks.DomainSuffixes(...a);
            return clone(window.__state.domains);
        }},
        List: async (...a) => {{
            rec("Tunnels.List", a);
            if (window.__hooks.TunnelsList) return window.__hooks.TunnelsList(...a);
            const id = window.__state.activeAccount;
            return {{ accountId: id, tunnels: clone(window.__state.tunnels[id] || []), routesError: "" }};
        }},
        LoginStatus: async () => {{
            if (window.__hooks.LoginStatus) return window.__hooks.LoginStatus();
            return {{ running: false, error: "", certReady: true, mode: "", accountId: "", accountName: "" }};
        }},
        Logs: async (name) => {{
            rec("Tunnels.Logs", [name]);
            if (window.__hooks.TunnelLogs) return window.__hooks.TunnelLogs(name);
            return window.__state.tunnelLogs[name] || "";
        }},
        Restart: async (...a) => {{ rec("Tunnels.Restart", a); }},
        RouteDNS: async (...a) => {{ rec("Tunnels.RouteDNS", a); }},
        Runtime: async (...a) => {{
            rec("Tunnels.Runtime", a);
            if (window.__hooks.TunnelRuntime) return window.__hooks.TunnelRuntime(...a);
            return clone(window.__state.runtimes[window.__state.activeAccount] || []);
        }},
        Start: async (...a) => {{ rec("Tunnels.Start", a); }},
        StartLogin: async () => {{ rec("Tunnels.StartLogin", []); }},
        StartNewAccountLogin: async (name) => {{
            rec("Tunnels.StartNewAccountLogin", [name]);
            if (window.__hooks.StartNewAccountLogin) return window.__hooks.StartNewAccountLogin(name);
        }},
        CancelLogin: async () => {{
            rec("Tunnels.CancelLogin", []);
            if (window.__hooks.CancelLogin) return window.__hooks.CancelLogin();
        }},
        Stop: async (...a) => {{ rec("Tunnels.Stop", a); }},
        Version: async () => "cloudflared version 2026.12.0",
    }},
    Ingress: {{
        Load: async () => clone(window.__state.ingressConfig),
        Save: async (cfg) => {{ rec("Ingress.Save", [cfg]); window.__savedIngress = clone(cfg); }},
        Validate: async () => {{ rec("Ingress.Validate", []); }},
    }},
    Credentials: {{
        HasServiceToken: async () => false,
        MaskedID: async () => "masked-id",
        SaveServiceToken: async () => {{}},
        SSHConfigPreview: async () => "Host demo\\n  HostName example.com",
        WriteWrapper: async () => "C:\\\\Tools\\\\demo.ps1",
    }},
    Dialogs: {{
        OpenFile: async () => [],
    }},
    Settings: {{
        GetBrowser: async () => ({{ loginBrowser: "default", customBrowserExe: "" }}),
        SaveBrowser: async () => {{}},
        SaveFrpcExe: async () => {{}},
        GetDesktopSettings: async () => {{
            if (window.__hooks.GetDesktopSettings) return window.__hooks.GetDesktopSettings();
            return clone(window.__state.desktopSettings);
        }},
        SaveDesktopSettings: async (minimizeToTray, launchAtStartup) => {{
            rec("Settings.SaveDesktopSettings", [minimizeToTray, launchAtStartup]);
            if (window.__hooks.SaveDesktopSettings) return window.__hooks.SaveDesktopSettings(minimizeToTray, launchAtStartup);
            window.__state.desktopSettings = {{ minimizeToTray, launchAtStartup }};
        }},
    }},
    Accounts: {{
        Active: async () => clone(active()),
        Import: async () => clone(active()),
        List: async () => window.__state.accounts.map((a) => ({{ ...a, active: a.id === window.__state.activeAccount }})),
        SetActive: async (id) => {{
            rec("Accounts.SetActive", [id]);
            window.__state.activeAccount = id;
        }},
    }},
    CloudDNS: {{
        AddCNAME: async (...a) => {{ rec("CloudDNS.AddCNAME", a); }},
        DeleteRecord: async (...a) => {{ rec("CloudDNS.DeleteRecord", a); }},
        ListAccounts: async () => clone(window.__state.dnsAccounts),
        ListZones: async (accountID) => {{
            rec("CloudDNS.ListZones", [accountID]);
            if (window.__hooks.DNSZones) return window.__hooks.DNSZones(accountID);
            return clone(window.__state.dnsZones[accountID] || []);
        }},
        ListRecords: async (accountID, zone) => {{
            rec("CloudDNS.ListRecords", [accountID, zone]);
            if (window.__hooks.DNSRecords) return window.__hooks.DNSRecords(accountID, zone);
            return clone(window.__state.dnsRecords[accountID] || []);
        }},
        SaveAccount: async (...a) => {{ rec("CloudDNS.SaveAccount", a); }},
    }},
    Frp: {{
        ConfigPreview: async () => "serverAddr = \\"demo.example.net\\"",
        DeleteProxy: async (...a) => {{ rec("Frp.DeleteProxy", a); }},
        DeleteServer: async (...a) => {{ rec("Frp.DeleteServer", a); }},
        FrpcStatus: async () => (["C:\\\\Tools\\\\frpc.exe", true]),
        ListProxies: async () => clone(window.__state.frpProxies),
        ListServers: async () => clone(window.__state.frpServers),
        Logs: async (id) => {{
            rec("Frp.Logs", [id]);
            if (window.__hooks.FrpLogs) return window.__hooks.FrpLogs(id);
            return window.__state.frpLogs[id] || "";
        }},
        Runtime: async () => {{
            if (window.__hooks.FrpRuntime) return window.__hooks.FrpRuntime();
            return clone(window.__state.frpRuntime);
        }},
        SaveProxy: async (...a) => {{ rec("Frp.SaveProxy", a); }},
        SaveServer: async (...a) => {{ rec("Frp.SaveServer", a); }},
        SetFrpcExe: async (path) => {{
            rec("Frp.SetFrpcExe", [path]);
            if (window.__hooks.SetFrpcExe) return window.__hooks.SetFrpcExe(path);
            window.__savedFrpcExe = path;
        }},
        Start: async (...a) => {{ rec("Frp.Start", a); }},
        Stop: async (...a) => {{ rec("Frp.Stop", a); }},
        WriteConfig: async () => "config.toml",
    }},
    QuickTunnel: {{
        Logs: async () => {{
            if (window.__hooks.QuickTunnelLogs) return window.__hooks.QuickTunnelLogs();
            return window.__state.quickLogs;
        }},
        OpenURL: async () => {{
            rec("QuickTunnel.OpenURL", []);
            if (window.__hooks.QuickTunnelOpenURL) return window.__hooks.QuickTunnelOpenURL();
        }},
        Start: async (service) => {{
            rec("QuickTunnel.Start", [service]);
            if (window.__hooks.QuickTunnelStart) return window.__hooks.QuickTunnelStart(service);
            window.__state.quickTunnel = {{
                running: true, starting: true, url: "", localService: service,
                startedAt: "2026-12-16T00:00:00Z", error: "",
            }};
            return clone(window.__state.quickTunnel);
        }},
        Status: async () => {{
            if (window.__hooks.QuickTunnelStatus) return window.__hooks.QuickTunnelStatus();
            return clone(window.__state.quickTunnel);
        }},
        Stop: async () => {{
            rec("QuickTunnel.Stop", []);
            if (window.__hooks.QuickTunnelStop) return window.__hooks.QuickTunnelStop();
            window.__state.quickTunnel = {{
                ...window.__state.quickTunnel, running: false, starting: false, url: "", error: "",
            }};
            return clone(window.__state.quickTunnel);
        }},
    }},
}};
{extra}
"""


class HarnessServer:
    def __init__(self, fixture: dict, extra_init: str = ""):
        self.fixture = fixture
        self.extra_init = extra_init
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), self._handler())
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)

    @property
    def url(self) -> str:
        host, port = self.server.server_address[:2]
        return f"http://{host}:{port}/"

    def __enter__(self):
        self.thread.start()
        return self

    def __exit__(self, *args):
        self.server.shutdown()
        self.server.server_close()

    def _handler(self):
        harness = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def send_bytes(self, status: int, body: bytes, content_type: str):
                self.send_response(status)
                self.send_header("Content-Type", content_type)
                self.send_header("Content-Length", str(len(body)))
                self.send_header("Cache-Control", "no-store")
                self.end_headers()
                self.wfile.write(body)

            def do_GET(self):
                path = urlparse(self.path).path
                if path in ("/", "/index.html"):
                    html = (ROOT / "index.html").read_text(encoding="utf-8")
                    importmap = '<script type="importmap">{"imports":{"@wailsio/runtime":"/tests/wails-runtime.js"}}</script>'
                    html = html.replace("<head>", "<head>\n" + importmap, 1)
                    self.send_bytes(200, html.encode("utf-8"), "text/html; charset=utf-8")
                    return
                if path == "/style.css":
                    self.send_bytes(200, (ROOT / "public" / "style.css").read_bytes(), "text/css; charset=utf-8")
                    return
                if path == "/src/main.js":
                    self.send_bytes(200, (ROOT / "src" / "main.js").read_bytes(), "text/javascript; charset=utf-8")
                    return
                if path == "/tests/wails-runtime.js":
                    self.send_bytes(200, RUNTIME_JS.encode(), "text/javascript; charset=utf-8")
                    return
                prefix = "/bindings/cloudflared-client/services/"
                if path.startswith(prefix) and path[len(prefix):] in MODULE_JS:
                    self.send_bytes(200, MODULE_JS[path[len(prefix):]].encode(), "text/javascript; charset=utf-8")
                    return
                self.send_bytes(404, b"not found", "text/plain")

        return Handler


def edge_path() -> str:
    for candidate in (
        os.environ.get("MSEDGE_PATH", ""),
        r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe",
        r"C:\Program Files\Microsoft\Edge\Application\msedge.exe",
    ):
        if candidate and Path(candidate).exists():
            return candidate
    raise RuntimeError("未找到 Microsoft Edge，可设置 MSEDGE_PATH")
