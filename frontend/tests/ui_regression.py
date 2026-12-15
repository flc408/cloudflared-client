"""Repeatable UI regressions against the real frontend and isolated mock bindings."""

from __future__ import annotations

import argparse
import os
import sys
import traceback
from contextlib import contextmanager
from pathlib import Path

from playwright.sync_api import sync_playwright

sys.path.insert(0, str(Path(__file__).resolve().parent))
from harness import HarnessServer, edge_path, init_script


def account(id_: str, name: str, active: bool = False) -> dict:
    return {"id": id_, "name": name, "certPath": f"C:/mock/{id_}/cert.pem", "configPath": f"C:/mock/{id_}/config.yml", "legacy": False, "active": active, "certReady": True}


def tunnel(name: str, host: str = "", service: str = "", idx: int = 0) -> dict:
    routes = []
    if host:
        routes.append({"hostname": host, "service": service, "dnsBound": True})
    return {"id": f"12345678-1111-2222-3333-{idx:012d}", "name": name, "createdAt": "2026-12-15T08:00:00Z", "conns": [], "routes": routes}


@contextmanager
def open_page(fixture: dict, viewport: dict | None = None, extra_init: str = ""):
    fixture = {"accounts": [account("a", "账号 A", True)], **fixture}
    with HarnessServer(fixture, extra_init) as server:
        with sync_playwright() as p:
            browser = p.chromium.launch(executable_path=edge_path(), headless=True)
            context = browser.new_context(viewport=viewport or {"width": 1000, "height": 580}, device_scale_factor=1)
            page = context.new_page()
            errors: list[str] = []
            page.on("pageerror", lambda e: errors.append(str(e)))
            page.on("console", lambda m: errors.append(m.text) if m.type == "error" else None)

            def route_handler(route, request):
                if request.url.startswith(server.url):
                    route.continue_()
                else:
                    route.abort()

            page.route("**/*", route_handler)
            page.add_init_script(init_script(fixture, extra_init))
            page.goto(server.url, wait_until="load")
            try:
                yield page, errors
            finally:
                context.close()
                browser.close()


def names_of(page) -> list[str]:
    return page.eval_on_selector_all("[data-tunnel-card]", "els => els.map(e => e.dataset.tunnelCard)")


def call_count(page, name: str) -> int:
    return page.evaluate("(name) => window.__callCount(name)", name)


def test_account_switch_late_response():
    fixture = {
        "accounts": [account("a", "账号 A", True), account("b", "账号 B")],
        "tunnels": {
            "a": [tunnel("A-initial", "a.example.com", "http://127.0.0.1:8080")],
            "b": [tunnel("B-current", "b.example.com", "http://127.0.0.1:9090")],
        },
    }
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="A-initial"]')
        page.evaluate(
            """() => {
                window.__hooks.TunnelsList = () => new Promise((resolve) => {
                    delete window.__hooks.TunnelsList;
                    window.__releaseOldList = () => resolve({
                        accountId: "a",
                        tunnels: [{ id: "late", name: "A-late", createdAt: "2026-12-15T08:00:00Z", conns: [], routes: [] }],
                    });
                });
            }"""
        )
        page.click("#btn-refresh-tunnels")
        page.wait_for_function("() => typeof window.__releaseOldList === 'function'")
        page.select_option("#account-select", "b")
        page.wait_for_selector('[data-tunnel-card="B-current"]')
        page.evaluate("() => window.__releaseOldList()")
        page.wait_for_timeout(250)
        got = names_of(page)
        assert got == ["B-current"], f"late account A response overthrew B: {got}"
        assert page.input_value("#account-select") == "b"
        assert not errors, errors


def test_quick_tunnel_flow():
    fixture = {"quickTunnel": {"running": False, "starting": False, "url": "", "localService": "", "startedAt": "", "error": ""}}
    with open_page(fixture) as (page, errors):
        page.click('[data-page="quick"]')
        page.wait_for_selector("#page-quick.active")
        page.click('[data-quick-port-preset="8080"]')
        assert page.input_value("#quick-port") == "8080"
        assert "http://127.0.0.1:8080" in page.text_content("#quick-service-preview")
        page.click("#btn-quick-start")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'QuickTunnel.Start')")
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'QuickTunnel.Start')")
        assert calls[-1] == {"name": "QuickTunnel.Start", "args": ["http://127.0.0.1:8080"]}, calls
        page.wait_for_function("() => !document.getElementById('quick-result').hidden")
        page.wait_for_function("() => document.getElementById('quick-status').textContent.includes('正在')")
        assert page.is_disabled("#btn-quick-start")
        assert not page.locator("#btn-quick-stop").is_hidden()
        page.evaluate(
            """() => {
                window.__state.quickTunnel = {
                    running: true, starting: false, url: "https://demo-quick.trycloudflare.com",
                    localService: "http://127.0.0.1:8080", startedAt: "2026-12-16T00:00:00Z", error: "",
                };
                window.__state.quickLogs = "INF Requesting new quick Tunnel\\nhttps://demo-quick.trycloudflare.com";
            }"""
        )
        page.wait_for_function(
            "() => document.getElementById('quick-url').value === 'https://demo-quick.trycloudflare.com'",
            timeout=4000,
        )
        assert "运行中" in page.text_content("#quick-status")
        assert not page.locator("#quick-url-row").is_hidden()
        assert "demo-quick" in page.text_content("#quick-logs")
        page.evaluate(
            """() => {
                Object.defineProperty(navigator, "clipboard", {
                    value: { writeText: async (t) => { window.__copied = t; } },
                    configurable: true,
                });
            }"""
        )
        page.click("#btn-quick-copy")
        page.wait_for_function("() => window.__copied === 'https://demo-quick.trycloudflare.com'")
        page.click("#btn-quick-open")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'QuickTunnel.OpenURL')")
        page.click("#btn-quick-stop")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'QuickTunnel.Stop')")
        page.wait_for_function("() => document.getElementById('quick-status').textContent.includes('已停止')")
        assert page.locator("#btn-quick-stop").is_hidden()
        assert page.is_enabled("#btn-quick-start")
        assert not errors, errors


def test_quick_tunnel_start_error_is_shown():
    fixture = {"quickTunnel": {"running": False, "starting": False, "url": "", "localService": "", "startedAt": "", "error": ""}}
    with open_page(fixture) as (page, errors):
        page.click('[data-page="quick"]')
        page.wait_for_selector("#page-quick.active")
        page.evaluate(
            """() => {
                window.__hooks.QuickTunnelStart = async () => { throw new Error("quick tunnel provisioning failed: 429"); };
            }"""
        )
        page.fill("#quick-port", "3000")
        page.click("#btn-quick-start")
        page.wait_for_function("() => !document.getElementById('quick-notice').hidden")
        assert "429" in page.text_content("#quick-notice")
        assert page.is_enabled("#btn-quick-start")
        assert not errors, errors


def test_logs_refresh_and_stop_after_close():
    fixture = {
        "tunnels": {"a": [tunnel("Dashboard", "project-0.example.org", "http://127.0.0.1:8080")]},
        "frpServers": [{"id": "s1", "name": "demo", "addr": "frp.example.net", "port": 7000, "hasToken": True}],
        "frpProxies": [{"id": "p1", "name": "ssh-demo", "serverId": "s1", "serverName": "demo", "serverAddr": "frp.example.net", "type": "tcp", "localIp": "127.0.0.1", "localPort": 22, "remotePort": 23261, "customDomain": "", "link": "frp.example.net:23261"}],
        "frpRuntime": [],
    }
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="Dashboard"]')
        page.click('[data-logs="Dashboard"]')
        page.wait_for_selector("#log-dialog[open]")
        page.wait_for_timeout(250)
        assert page.text_content("#log-output") == "暂无日志", "empty Cloudflare log stayed on loading placeholder"
        page.wait_for_timeout(2200)
        cf_reads = call_count(page, "Tunnels.Logs")
        assert cf_reads >= 2, f"Cloudflare log was not refreshed automatically: {cf_reads} reads"
        page.evaluate('() => { window.__state.tunnelLogs["Dashboard"] = "line one\\nline two"; }')
        page.wait_for_function("() => document.getElementById('log-output').textContent.includes('line two')", timeout=3500)
        page.click("#btn-log-close")
        before = call_count(page, "Tunnels.Logs")
        page.wait_for_timeout(2100)
        assert call_count(page, "Tunnels.Logs") == before, "Cloudflare log polling continued after closing"

        page.click('[data-page="frp"]')
        page.wait_for_selector('[data-frp-card="p1"]')
        page.click('[data-frp-log="p1"]')
        page.wait_for_selector("#frp-log-dialog[open]")
        page.wait_for_timeout(250)
        page.wait_for_timeout(2200)
        frp_reads = call_count(page, "Frp.Logs")
        assert frp_reads >= 2, f"FRP log was not refreshed automatically: {frp_reads} reads"
        page.evaluate('() => { window.__state.frpLogs["p1"] = "frp ready"; }')
        page.wait_for_function("() => document.getElementById('frp-log-output').textContent.includes('frp ready')", timeout=3500)
        assert not errors, errors


def test_static_cards_do_not_rewrite_dom():
    fixture = {
        "accounts": [account("a", "账号 A", True)],
        "tunnels": {"a": [tunnel(f"Tunnel-{i}", f"app-{i}.example.org", "http://127.0.0.1:8080", i) for i in range(100)]},
        "runtimes": {"a": []},
    }
    with open_page(fixture) as (page, errors):
        page.wait_for_function("() => document.querySelectorAll('[data-tunnel-card]').length === 100")
        page.evaluate(
            """() => {
                window.__mut = 0;
                window.__observer = new MutationObserver((records) => { window.__mut += records.length; });
                window.__observer.observe(document.getElementById('tunnel-cards'), {
                    subtree: true, childList: true, attributes: true, characterData: true,
                });
            }"""
        )
        page.wait_for_timeout(2600)
        mutations = page.evaluate("() => window.__mut")
        assert mutations == 0, f"static status polling rewrote DOM {mutations} times"
        page.evaluate(
            """() => {
                window.__observer.disconnect();
                window.__mutCards = [];
                window.__observer = new MutationObserver((records) => {
                    for (const rec of records) {
                        const el = rec.target.nodeType === 1 ? rec.target : rec.target.parentElement;
                        const card = el && el.closest('[data-tunnel-card]');
                        if (card) window.__mutCards.push(card.dataset.tunnelCard);
                    }
                });
                window.__observer.observe(document.getElementById('tunnel-cards'), {
                    subtree: true, childList: true, attributes: true, characterData: true,
                });
                window.__state.runtimes["a"] = [{ accountId: "a", name: "Tunnel-0", running: true, startedAt: "2026-12-15T08:00:00Z", exitError: "" }];
            }"""
        )
        page.wait_for_function(
            "() => document.querySelector('[data-tunnel-card=\"Tunnel-0\"] [data-runtime-status]').textContent.includes('运行中')",
            timeout=4500,
        )
        touched = sorted(set(page.evaluate("() => window.__mutCards")))
        assert touched == ["Tunnel-0"], f"status update touched unrelated cards: {touched[:10]}"
        assert not errors, errors


def layout_metrics(page) -> dict:
    return page.evaluate(
        """() => {
            const vw = document.documentElement.clientWidth;
            const nav = [...document.querySelectorAll('.nav-item')].map((el) => {
                const r = el.getBoundingClientRect();
                return { text: el.textContent.trim(), left: r.left, right: r.right, scrollWidth: el.scrollWidth, clientWidth: el.clientWidth };
            });
            const badNav = nav.filter((r) => r.left < -0.5 || r.right > vw + 0.5 || r.scrollWidth > r.clientWidth + 1);
            const badButtons = [];
            for (const card of document.querySelectorAll('.tunnel-card')) {
                const cr = card.getBoundingClientRect();
                for (const button of card.querySelectorAll('button')) {
                    const br = button.getBoundingClientRect();
                    if (br.left < cr.left - 0.5 || br.right > cr.right + 0.5) {
                        badButtons.push(card.dataset.tunnelCard + ':' + button.textContent.trim());
                    }
                }
            }
            const active = document.querySelector('.page.active');
            return {
                vw, badNav, badButtons,
                overflow: document.documentElement.scrollWidth - vw,
                pageOverflow: active ? active.scrollWidth - active.clientWidth : 0,
            };
        }"""
    )


def test_narrow_layout_no_crop():
    fixture = {
        "tunnels": {
            "a": [
                tunnel("long-tunnel-name-dashboard", "development-application-preview-01.internal.example.org", "http://127.0.0.1:8080", 0),
                tunnel("Staging-01", "staging.example.org", "ssh://localhost:22", 1),
            ]
        }
    }
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="long-tunnel-name-dashboard"]')
        for width, height in ((1000, 580), (480, 590), (320, 520)):
            page.set_viewport_size({"width": width, "height": height})
            page.wait_for_timeout(100)
            m = layout_metrics(page)
            assert not m["badNav"], f"{width}px navigation cropped: {m['badNav']}"
            assert not m["badButtons"], f"{width}px buttons overflow cards: {m['badButtons']}"
            assert m["overflow"] <= 1, f"{width}px document overflows by {m['overflow']}px"
            assert m["pageOverflow"] <= 1, f"{width}px page overflows by {m['pageOverflow']}px"
            screens_dir = os.environ.get("UI_SCREENS_DIR")
            if screens_dir:
                Path(screens_dir).mkdir(parents=True, exist_ok=True)
                page.screenshot(path=str(Path(screens_dir) / f"after-{width}.png"))
        assert not errors, errors


def test_dns_stale_response_ignored():
    fixture = {
        "dnsAccounts": [{"id": "d1", "name": "DNS 1", "authId": "one"}, {"id": "d2", "name": "DNS 2", "authId": "two"}],
        "dnsRecords": {
            "d1": [{"id": "r1", "host": "current-one", "type": "CNAME", "target": "one.example.net", "ttl": 3600}],
            "d2": [{"id": "r2", "host": "new-two", "type": "CNAME", "target": "two.example.net", "ttl": 3600}],
        },
    }
    with open_page(fixture) as (page, errors):
        page.click('[data-page="clouddns"]')
        page.wait_for_function("() => document.querySelectorAll('#dns-account-select option').length === 2")
        page.evaluate(
            """() => {
                window.__hooks.DNSRecords = () => new Promise((resolve) => {
                    delete window.__hooks.DNSRecords;
                    window.__releaseOldDNS = () => resolve([
                        { id: "old", host: "old-one", type: "CNAME", target: "old.example.net", ttl: 3600 },
                    ]);
                });
            }"""
        )
        page.fill("#dns-zone", "example.com")
        page.dispatch_event("#dns-zone", "change")
        page.wait_for_function("() => typeof window.__releaseOldDNS === 'function'")
        page.select_option("#dns-account-select", "d2")
        page.wait_for_selector("#dns-rows tr")
        page.wait_for_function("() => document.getElementById('dns-rows').textContent.includes('new-two')")
        page.evaluate("() => window.__releaseOldDNS()")
        page.wait_for_timeout(250)
        body = page.text_content("#dns-rows")
        assert "new-two" in body and "old-one" not in body, f"stale DNS records overwrote current selection: {body}"
        assert not errors, errors


def test_dns_zone_autofill_from_account():
    fixture = {
        "dnsAccounts": [{"id": "d1", "name": "DNS 1", "authId": "one"}],
        "dnsZones": {"d1": ["example.com", "demo.org"]},
        "dnsRecords": {
            "d1": [{"id": "r1", "host": "www", "type": "CNAME", "target": "tunnel.example.net", "ttl": 3600}],
        },
    }
    with open_page(fixture) as (page, errors):
        page.click('[data-page="clouddns"]')
        page.wait_for_function("() => document.getElementById('dns-zone').value === 'demo.org'")
        options = page.eval_on_selector_all("#dns-zone-options option", "els => els.map(e => e.value)")
        assert options == ["demo.org", "example.com"], options
        page.wait_for_function("() => document.getElementById('dns-rows').textContent.includes('www')")
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'CloudDNS.ListRecords')")
        assert calls and calls[-1]["args"] == ["d1", "demo.org"], calls
        page.click("#btn-dns-add")
        page.wait_for_selector("#dns-record-dialog[open]")
        assert page.input_value("#dns-record-zone") == "demo.org"
        assert page.locator("#dns-record-zone").is_editable() is False
        assert not errors, errors


def test_ingress_path_preserved_from_ui():
    fixture = {
        "ingressConfig": {
            "tunnel": "demo",
            "credentialsFile": "C:/mock/a/cred.json",
            "ingress": [
                {"hostname": "app.example.com", "path": "/api", "service": "http://127.0.0.1:8080"},
                {"service": "http_status:404"},
            ],
        }
    }
    with open_page(fixture) as (page, errors):
        page.click('[data-page="ingress"]')
        page.wait_for_selector('#ingress-rows [data-field="hostname"]')
        path_input = page.locator('#ingress-rows [data-field="path"]')
        assert path_input.count() == 1, "ingress UI does not expose path field"
        assert path_input.input_value() == "/api", f"path not shown: {path_input.input_value()!r}"
        page.fill('#ingress-rows [data-field="service"]', "http://127.0.0.1:9090")
        page.click("#btn-ingress-save")
        page.wait_for_function("() => window.__savedIngress !== null")
        saved = page.evaluate("() => window.__savedIngress")
        rules = saved["ingress"]
        assert rules[0] == {"hostname": "app.example.com", "path": "/api", "service": "http://127.0.0.1:9090"}, rules
        assert rules[-1]["service"] == "http_status:404" and not rules[-1].get("hostname"), rules
        assert not errors, errors


def test_frp_stale_runtime_after_toggle():
    fixture = {
        "frpServers": [{"id": "s1", "name": "demo", "addr": "frp.example.net", "port": 7000, "hasToken": True}],
        "frpProxies": [{"id": "p1", "name": "ssh-demo", "serverId": "s1", "serverName": "demo", "serverAddr": "frp.example.net", "type": "tcp", "localIp": "127.0.0.1", "localPort": 22, "remotePort": 23261, "customDomain": "", "link": "frp.example.net:23261"}],
        "frpRuntime": [],
    }
    with open_page(fixture) as (page, errors):
        page.click('[data-page="frp"]')
        page.wait_for_selector('[data-frp-card="p1"]')
        page.evaluate(
            """() => {
                window.__hooks.FrpRuntime = () => new Promise((resolve) => {
                    delete window.__hooks.FrpRuntime;
                    window.__releaseOldFrpRuntime = () => resolve([]);
                });
                window.__mocks.Frp.Start = async (id) => {
                    window.__state.frpRuntime = [{ id, running: true, startedAt: "2026-12-15T08:00:00Z", exitError: "" }];
                };
            }"""
        )
        page.wait_for_function("() => typeof window.__releaseOldFrpRuntime === 'function'", timeout=4000)
        page.click('[data-frp-toggle="p1"]')
        page.wait_for_function(
            "() => document.querySelector('[data-frp-card=\"p1\"] [data-frp-status]').textContent.includes('运行中')",
            timeout=2500,
        )
        page.evaluate("() => window.__releaseOldFrpRuntime()")
        page.wait_for_timeout(300)
        status = page.text_content('[data-frp-card="p1"] [data-frp-status]')
        checked = page.get_attribute('[data-frp-toggle="p1"]', "aria-checked")
        assert "运行中" in status and checked == "true", f"stale FRP runtime overwrote toggle: {status!r} checked={checked}"
        assert not errors, errors


def test_route_path_submit_uses_path_binding():
    fixture = {
        "tunnels": {
            "a": [
                {
                    "id": "11111111-1111-1111-1111-111111111111",
                    "name": "alpha",
                    "createdAt": "2026-12-15T08:00:00Z",
                    "conns": [],
                    "routes": [{"hostname": "app.example.com", "path": "/api", "service": "http://127.0.0.1:8080", "dnsBound": True}],
                }
            ]
        }
    }
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-edit-route="alpha"]')
        page.click('[data-edit-route="alpha"]')
        page.wait_for_selector("#route-dialog[open]")
        assert page.input_value("#route-path") == "/api"
        assert page.locator("#route-path").is_editable() is False
        assert page.locator("#route-domain-block").is_hidden()
        assert page.input_value("#route-protocol") == "http"
        assert page.input_value("#route-service-host") == "127.0.0.1"
        assert page.input_value("#route-port") == "8080"
        page.fill("#route-port", "9090")
        page.click("#btn-route-submit")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'Tunnels.BindRoutePath')")
        calls = page.evaluate("() => window.__calls.filter(c => c.name.startsWith('Tunnels.BindRoute'))")
        assert calls == [{"name": "Tunnels.BindRoutePath", "args": ["alpha", "app.example.com", "/api", "http://127.0.0.1:9090"]}], calls
        assert not errors, errors


def test_route_form_domain_suffix_and_port_assist():
    fixture = {
        "domains": ["example.net", "example.org"],
        "tunnels": {"a": [tunnel("demo")]},
    }
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="demo"]')
        page.click('[data-add-route="demo"]')
        page.wait_for_selector("#route-dialog[open]")
        page.wait_for_function(
            "() => [...document.querySelectorAll('#route-domain-suffix option')].some(o => o.value === 'example.net')"
        )
        options = page.eval_on_selector_all("#route-domain-suffix option", "els => els.map(e => e.value)")
        assert "example.net" in options and "example.org" in options, options
        assert "__custom__" not in options, f"unexpected custom domain option: {options}"
        assert page.locator("#route-custom-host").count() == 0, "full domain input should be removed"
        page.select_option("#route-domain-suffix", "example.net")
        page.fill("#route-prefix", "App")
        page.fill("#route-path", "/api")
        assert page.input_value("#route-protocol") == "http"
        assert page.input_value("#route-service-host") == "127.0.0.1"
        page.click('[data-port-preset="8080"]')
        assert page.input_value("#route-port") == "8080"
        assert "http://127.0.0.1:8080" in page.text_content("#route-service-preview")
        page.click("#btn-route-submit")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'Tunnels.BindRoutePath')")
        calls = page.evaluate("() => window.__calls.filter(c => c.name.startsWith('Tunnels.BindRoute'))")
        assert calls == [{
            "name": "Tunnels.BindRoutePath",
            "args": ["demo", "app.example.net", "/api", "http://127.0.0.1:8080"],
        }], calls
        assert call_count(page, "Tunnels.DomainSuffixes") >= 1
        assert not errors, errors


def test_frp_and_browser_path_assists():
    fixture = {
        "frpServers": [{"id": "s1", "name": "demo", "addr": "frp.example.net", "port": 7000, "hasToken": True}],
        "frpProxies": [],
        "frpRuntime": [],
    }
    with open_page(fixture) as (page, errors):
        page.evaluate(
            """() => {
                window.__mocks.Dialogs.OpenFile = async () => ["C:/Tools/frpc.exe"];
            }"""
        )
        page.click('[data-page="frp"]')
        page.wait_for_selector("#frp-servers .frp-server-chip")
        page.click("#btn-pick-frpc")
        page.wait_for_function("() => document.getElementById('frpc-exe').value === 'C:/Tools/frpc.exe'")
        page.click("#btn-frp-add")
        page.wait_for_selector("#frp-proxy-dialog[open]")
        page.click('[data-frp-port-preset="22"]')
        assert page.input_value("#frp-proxy-local-port") == "22"
        page.click('[data-close-dialog="frp-proxy-dialog"]')

        page.click('[data-page="settings"]')
        page.select_option("#login-browser", "custom")
        page.wait_for_function("() => !document.getElementById('custom-browser-field').hidden")
        page.evaluate(
            """() => {
                window.__mocks.Dialogs.OpenFile = async () => ["D:/Apps/msedge.exe"];
            }"""
        )
        page.click("#btn-pick-browser")
        page.wait_for_function("() => document.getElementById('custom-browser-exe').value === 'D:/Apps/msedge.exe'")
        assert not errors, errors


def test_route_form_domain_load_retry():
    fixture = {"tunnels": {"a": [tunnel("demo")]}}
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="demo"]')
        page.evaluate(
            """() => {
                window.__hooks.DomainSuffixes = async () => { throw new Error("forbidden"); };
            }"""
        )
        page.click('[data-add-route="demo"]')
        page.wait_for_selector("#route-dialog[open]")
        page.wait_for_function("() => !document.getElementById('btn-route-domain-retry').hidden")
        assert "forbidden" in page.text_content("#route-domain-hint")
        assert page.is_disabled("#btn-route-submit")
        assert page.locator("#route-custom-host").count() == 0
        page.evaluate(
            """() => {
                window.__hooks.DomainSuffixes = async () => ["example.net"];
            }"""
        )
        page.click("#btn-route-domain-retry")
        page.wait_for_function(
            "() => [...document.querySelectorAll('#route-domain-suffix option')].some(o => o.value === 'example.net')"
        )
        assert page.locator("#btn-route-domain-retry").is_hidden()
        page.fill("#route-prefix", "ssh")
        page.select_option("#route-protocol", "ssh")
        page.fill("#route-service-host", "localhost")
        page.fill("#route-port", "22")
        page.click("#btn-route-submit")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'Tunnels.BindRoute')")
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'Tunnels.BindRoute')")
        assert calls == [{
            "name": "Tunnels.BindRoute",
            "args": ["demo", "ssh.example.net", "ssh://localhost:22"],
        }], calls
        assert not errors, errors


def test_external_connection_keeps_switch():
    flaky = tunnel("flaky", "flaky.example.com", "http://127.0.0.1:3212")
    flaky["conns"] = [{"id": "stale-connection"}]
    fixture = {"tunnels": {"a": [flaky]}, "runtimes": {"a": []}}
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="flaky"]')
        toggle = page.locator('[data-run-toggle="flaky"]')
        assert toggle.count() == 1, "run switch disappeared when tunnel list reported connections"
        assert page.get_attribute('[data-run-toggle="flaky"]', "aria-checked") == "false"
        assert "已连接（外部）" in page.text_content('[data-tunnel-card="flaky"] [data-runtime-status]')
        page.evaluate(
            """() => {
                window.__mocks.Tunnels.Start = async (name) => {
                    window.__state.runtimes["a"] = [{ accountId: "a", name, running: true, startedAt: "2026-12-15T08:00:00Z", exitError: "" }];
                };
                window.__mocks.Tunnels.Stop = async (name) => {
                    window.__state.runtimes["a"] = [{ accountId: "a", name, running: false, startedAt: "2026-12-15T08:00:00Z", exitError: "" }];
                };
            }"""
        )
        page.click('[data-run-toggle="flaky"]')
        page.wait_for_function("() => document.getElementById('tunnel-cards').textContent.includes('运行中')")
        assert page.get_attribute('[data-run-toggle="flaky"]', "aria-checked") == "true"
        assert page.locator('[data-run-toggle="flaky"]').count() == 1
        page.click('[data-run-toggle="flaky"]')
        page.wait_for_function(
            "() => document.querySelector('[data-tunnel-card=\"flaky\"] [data-runtime-status]').textContent.includes('未运行')"
        )
        assert page.locator('[data-run-toggle="flaky"]').count() == 1
        assert page.get_attribute('[data-run-toggle="flaky"]', "aria-checked") == "false"
        assert not errors, errors


def test_create_tunnel_optimistic_feedback():
    fixture = {"tunnels": {"a": [tunnel("old", "old.example.com", "http://127.0.0.1:8080")]}}
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="old"]')
        list_calls = call_count(page, "Tunnels.List")
        page.evaluate(
            """() => {
                window.__hooks.TunnelsList = () => new Promise(() => {});
                window.__mocks.Tunnels.Create = (name) => {
                    window.__createName = name;
                    return new Promise((resolve) => {
                        window.__releaseCreate = () => resolve({
                            id: "new-id", name, createdAt: "2026-12-15T09:00:00Z", conns: [], routes: [],
                        });
                    });
                };
            }"""
        )
        page.once("dialog", lambda d: d.accept("fresh"))
        page.click("#btn-new-tunnel")
        page.wait_for_selector('[data-pending-card="fresh"]')
        assert "正在创建" in page.text_content('[data-pending-card="fresh"]')
        assert page.is_disabled("#btn-new-tunnel")
        assert page.evaluate("() => window.__createName") == "fresh"
        page.evaluate("() => window.__releaseCreate()")
        page.wait_for_selector('[data-tunnel-card="fresh"]')
        assert page.locator('[data-pending-card="fresh"]').count() == 0
        assert page.locator('[data-tunnel-card="old"]').count() == 1
        assert not page.is_disabled("#btn-new-tunnel")
        page.wait_for_timeout(250)
        assert call_count(page, "Tunnels.List") == list_calls, "create must not block on a full tunnel reload"
        assert not errors, errors


def test_delete_tunnel_optimistic_feedback():
    fixture = {"tunnels": {"a": [
        tunnel("keep", "keep.example.com", "http://127.0.0.1:8080", 0),
        tunnel("gone", "gone.example.com", "http://127.0.0.1:9090", 1),
    ]}}
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="gone"]')
        list_calls = call_count(page, "Tunnels.List")
        page.evaluate(
            """() => {
                window.__hooks.TunnelsList = () => new Promise(() => {});
                window.__mocks.Tunnels.Delete = (name, force) => {
                    window.__calls.push({ name: "Tunnels.Delete", args: [name, force] });
                    return new Promise((resolve) => {
                        window.__releaseDelete = () => resolve();
                    });
                };
            }"""
        )
        page.once("dialog", lambda d: d.accept())
        page.click('[data-delete="gone"]')
        page.wait_for_function("() => typeof window.__releaseDelete === 'function'")
        del_btn = page.locator('[data-delete="gone"]')
        assert del_btn.is_disabled()
        assert "删除中" in del_btn.text_content()
        assert "runtime-busy" in (page.get_attribute('[data-tunnel-card="gone"]', "class") or "")
        page.evaluate("() => window.__releaseDelete()")
        page.wait_for_function("() => !document.querySelector('[data-tunnel-card=\"gone\"]')")
        assert page.locator('[data-tunnel-card="keep"]').count() == 1
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'Tunnels.Delete')")
        assert calls == [{"name": "Tunnels.Delete", "args": ["gone", True]}], calls
        page.wait_for_timeout(250)
        assert call_count(page, "Tunnels.List") == list_calls, "delete must not block on a full tunnel reload"
        assert not errors, errors


def test_desktop_integration_switches():
    fixture = {"desktopSettings": {"minimizeToTray": False, "launchAtStartup": False}}
    with open_page(fixture) as (page, errors):
        page.click('[data-page="settings"]')
        page.wait_for_function("() => !document.getElementById('toggle-minimize-tray').disabled")
        assert page.get_attribute("#toggle-minimize-tray", "aria-checked") == "false"
        assert page.get_attribute("#toggle-autostart", "aria-checked") == "false"
        page.click("#toggle-minimize-tray")
        page.wait_for_function("() => document.getElementById('toggle-minimize-tray').getAttribute('aria-checked') === 'true'")
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'Settings.SaveDesktopSettings')")
        assert calls == [{"name": "Settings.SaveDesktopSettings", "args": [True, False]}], calls
        page.click("#toggle-autostart")
        page.wait_for_function("() => document.getElementById('toggle-autostart').getAttribute('aria-checked') === 'true'")
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'Settings.SaveDesktopSettings')")
        assert calls[-1] == {"name": "Settings.SaveDesktopSettings", "args": [True, True]}, calls
        page.evaluate(
            """() => {
                window.__hooks.SaveDesktopSettings = async () => { throw new Error('registry denied'); };
            }"""
        )
        page.click("#toggle-autostart")
        page.wait_for_function("() => !document.getElementById('settings-notice').hidden")
        assert "registry denied" in page.text_content("#settings-notice")
        assert page.get_attribute("#toggle-autostart", "aria-checked") == "true"
        assert page.locator("#toggle-autostart").is_enabled()
        assert not errors, errors


def test_account_browser_add_flow():
    fixture = {"accounts": [account("a", "账号 A", True)], "tunnels": {"a": [tunnel("old", "old.example.com", "http://127.0.0.1:8080")]}}
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="old"]')
        page.evaluate(
            """() => {
                window.__hooks.StartNewAccountLogin = async (name) => { window.__loginName = name; };
                window.__hooks.LoginStatus = () => {
                    if (!window.__loginName) return { running: true, error: "", certReady: false, mode: "add", accountId: "", accountName: "" };
                    if (!window.__state.accounts.some((a) => a.id === "acc-b")) {
                        window.__state.accounts.push({ id: "acc-b", name: window.__loginName, certPath: "C:/mock/b/cert.pem", configPath: "C:/mock/b/config.yml", legacy: false, active: true, certReady: true });
                        window.__state.tunnels["acc-b"] = [{ id: "b-tunnel", name: "B-after-login", createdAt: "2026-12-15T08:00:00Z", conns: [], routes: [] }];
                    }
                    window.__state.activeAccount = "acc-b";
                    return { running: false, error: "", certReady: false, mode: "add", accountId: "acc-b", accountName: window.__loginName };
                };
            }"""
        )
        page.once("dialog", lambda d: d.accept("工作账号"))
        page.click("#btn-add-account")
        page.wait_for_function("() => window.__calls.some(c => c.name === 'Tunnels.StartNewAccountLogin')")
        page.wait_for_selector('[data-tunnel-card="B-after-login"]', timeout=3000)
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'Tunnels.StartNewAccountLogin')")
        assert calls == [{"name": "Tunnels.StartNewAccountLogin", "args": ["工作账号"]}], calls
        assert page.input_value("#account-select") == "acc-b"
        assert "授权成功" in page.text_content("#tunnel-notice")
        assert not page.is_disabled("#btn-add-account")
        assert page.text_content("#btn-add-account") == "浏览器添加账号"
        assert not errors, errors


def test_import_cert_cancel_is_silent():
    fixture = {"tunnels": {"a": []}}
    with open_page(fixture) as (page, errors):
        page.evaluate(
            """() => {
                window.__mocks.Dialogs.OpenFile = async () => { throw new Error("Dialog.OpenFile failed, error getting selection: cancelled by user"); };
            }"""
        )
        page.click("#btn-import-account")
        page.wait_for_timeout(250)
        assert page.locator("#tunnel-notice").is_hidden()
        assert page.text_content("#btn-import-account") == "导入证书文件"
        assert not errors, errors


def test_account_login_can_be_cancelled():
    fixture = {"tunnels": {"a": [tunnel("old", "old.example.com", "http://127.0.0.1:8080")]}}
    with open_page(fixture) as (page, errors):
        page.wait_for_selector('[data-tunnel-card="old"]')
        page.evaluate(
            """() => {
                window.__hooks.LoginStatus = () => ({ running: true, error: "", certReady: false, mode: "add", accountId: "", accountName: "" });
            }"""
        )
        page.once("dialog", lambda d: d.accept("工作账号"))
        page.click("#btn-add-account")
        page.wait_for_function("() => !document.getElementById('btn-cancel-account-login').hidden")
        assert page.text_content("#btn-add-account") == "等待浏览器授权…"
        assert page.is_disabled("#btn-add-account")
        page.click("#btn-cancel-account-login")
        page.wait_for_function("() => document.getElementById('btn-cancel-account-login').hidden")
        assert page.text_content("#btn-add-account") == "浏览器添加账号"
        assert not page.is_disabled("#btn-add-account")
        assert "已取消浏览器授权" in page.text_content("#tunnel-notice")
        calls = page.evaluate("() => window.__calls.filter(c => c.name === 'Tunnels.CancelLogin')")
        assert len(calls) == 1, calls
        assert not errors, errors


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--test", action="append", dest="tests")
    parser.add_argument("--screens-dir")
    args = parser.parse_args()
    if args.screens_dir:
        os.environ["UI_SCREENS_DIR"] = args.screens_dir
    tests = [
        ("account_switch", test_account_switch_late_response),
        ("quick_tunnel", test_quick_tunnel_flow),
        ("quick_error", test_quick_tunnel_start_error_is_shown),
        ("logs", test_logs_refresh_and_stop_after_close),
        ("static_cards", test_static_cards_do_not_rewrite_dom),
        ("narrow_layout", test_narrow_layout_no_crop),
        ("dns_race", test_dns_stale_response_ignored),
        ("dns_zone_assist", test_dns_zone_autofill_from_account),
        ("ingress_path", test_ingress_path_preserved_from_ui),
        ("frp_race", test_frp_stale_runtime_after_toggle),
        ("route_path", test_route_path_submit_uses_path_binding),
        ("route_assist", test_route_form_domain_suffix_and_port_assist),
        ("route_custom", test_route_form_domain_load_retry),
        ("path_assists", test_frp_and_browser_path_assists),
        ("toggle_external", test_external_connection_keeps_switch),
        ("create_fast", test_create_tunnel_optimistic_feedback),
        ("delete_fast", test_delete_tunnel_optimistic_feedback),
        ("desktop_settings", test_desktop_integration_switches),
        ("account_browser_add", test_account_browser_add_flow),
        ("import_cancel", test_import_cert_cancel_is_silent),
        ("account_login_cancel", test_account_login_can_be_cancelled),
    ]
    failed = 0
    for name, fn in tests:
        if args.tests and name not in args.tests:
            continue
        try:
            fn()
            print(f"PASS {name}")
        except Exception:
            failed += 1
            print(f"FAIL {name}")
            traceback.print_exc()
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
