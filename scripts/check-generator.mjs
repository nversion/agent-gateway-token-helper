#!/usr/bin/env node
// Checks the setup generator in docs/index.html without a browser: loads the AGW module
// from the page, generates every file for a few configurations, and verifies that the
// output parses (JSON, plist via plutil where available, TOML shape, .reg shape).
// scripts/linting.sh runs it. Usage: node scripts/check-generator.mjs [--write <dir>] [--update-golden]
//
// The files under internal/harness/testdata/generator are the generator's output that
// "agw-token setup" is tested against. Each must equal what the generator makes now;
// --update-golden rewrites them.

import { readFileSync, writeFileSync, mkdirSync, readdirSync } from "node:fs";
import { createRequire } from "node:module";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { dirname, join, relative } from "node:path";
import vm from "node:vm";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const html = readFileSync(join(root, "docs/index.html"), "utf8");
const m = html.match(/<script>\n([\s\S]*?)\n<\/script>/);
if (!m) { throw new Error("no <script> block in docs/index.html"); }

// Run the page script with no document: only the AGW module is defined.
const sandbox = { module: { exports: {} }, console };
vm.runInNewContext(m[1], sandbox, { filename: "docs/index.html" });
const AGW = sandbox.module.exports;
if (!AGW || !AGW.cards) { throw new Error("AGW module not exported"); }

const base = {
    provider: "entra", gateway: "https://agw.example.com/", mcpUrl: "", tenant: "", entraClientId: "", hd: "",
    googleClientId: "", googleClientSecret: "", profile: "work",
    issuer: "", clientId: "", scopes: "openid email profile offline_access", redirectPort: "",
    winDir: "C:\\Program Files\\Agent Gateway helper\\", macDir: "/usr/local/bin/", linuxDir: "/opt/agw/bin",
    hive: "HKLM", regInts: "dword", noBetas: "", ttl: "240", timeout: "300", org: "Contoso \"Quotes\" & Co", prefix: "com.contoso.",
    proxyPort: "18484", copilotModel: "claude-sonnet", copilotApi: "messages", geminiModel: ""
};
const configs = {
    entra: base,
    entraTenant: { ...base, tenant: "contoso.onmicrosoft.com", hive: "HKCU", regInts: "string", mcpUrl: "https://agw.example.com/mcp" },
    google: { ...base, provider: "google", hd: "example.com", ttl: "1800" },
    // No registry access: the Windows file for Claude Desktop is a Claude Code settings.json.
    noRegistry: { ...base, hive: "none", noBetas: "1", ttl: "1800" },
    // Own client registrations for the presets: agw-token.json carries the client, the harness files do not change.
    entraClient: { ...base, tenant: "contoso.onmicrosoft.com", entraClientId: "00001111-AAAA-2222-bbbb-3333cccc4444" },
    googleClient: { ...base, provider: "google", googleClientId: "123456789012-abc.apps.googleusercontent.com", googleClientSecret: "GOCSPX-not-a-secret" },
    custom: { ...base, provider: "custom", issuer: "https://idp.example.com/realms/main", clientId: "agent-gateway", redirectPort: "8400+",
        proxyPort: "19000", copilotApi: "chat-completions", geminiModel: "gemini-4-hydrogen" }
};
const uuids = { profile: "11111111-2222-4333-8444-555555555555", payload: "66666666-7777-4888-9999-AAAAAAAAAAAA" };
const plutil = spawnSync("plutil", ["-help"]).status !== null;
const writeDir = process.argv.indexOf("--write") >= 0 ? process.argv[process.argv.indexOf("--write") + 1] : null;

const goldenDir = join(root, "internal/harness/testdata/generator");
const updateGolden = process.argv.includes("--update-golden");
const golden = new Set(readdirSync(goldenDir, { recursive: true, withFileTypes: true })
    .filter((e) => e.isFile()).map((e) => relative(goldenDir, join(e.parentPath, e.name)).replaceAll("\\", "/")));

let failures = 0, files = 0;
const fail = (msg) => { failures++; console.error("FAIL " + msg); };
const expect = (cond, msg) => { if (!cond) { fail(msg); } };

// A badly formed configuration must be reported, not silently generated.
const bad = AGW.validate(AGW.derive({ ...base, gateway: "http://plain", ttl: "0", timeout: "900", winDir: "relative" }));
expect(bad.problems.length >= 4, "validation should report four problems, got " + JSON.stringify(bad.problems));
const badClient = AGW.validate(AGW.derive({ ...base, provider: "google", googleClientId: "123456789012-abc.apps.googleusercontent.com" }));
expect(badClient.problems.length === 1 && /client secret/.test(badClient.problems[0]), "a Google client ID without its secret must be reported, got " + JSON.stringify(badClient.problems));
const badEntra = AGW.validate(AGW.derive({ ...base, entraClientId: "not-a-guid" }));
expect(badEntra.problems.length === 1 && /GUID/.test(badEntra.problems[0]), "an Entra client ID that is not a GUID must be reported, got " + JSON.stringify(badEntra.problems));
const badProxy = AGW.validate(AGW.derive({ ...base, proxyPort: "70000", copilotModel: "", geminiModel: "models/x" }));
expect(badProxy.problems.length === 3, "a bad proxy port and model names must be reported, got " + JSON.stringify(badProxy.problems));

// The marker a card's file must carry, or null. GitHub Copilot and Antigravity's config.json
// go through the proxy without one until someone has checked that they keep a path in their
// base URL; commands to paste belong to no known harness.
function markerOf(k) {
    if (k.harness === "desktop") { return { id: k.file === "settings.json" ? "claude-code" : "claude-desktop" }; }
    if (k.harness === "code") { return { id: "claude-code" }; }
    if (k.harness === "codex") { return { id: "codex" }; }
    if (k.harness === "gemini" && k.file === ".env") { return { id: "gemini-cli", proxy: true }; }
    if (k.harness === "antigravity" && k.file !== "config.json") { return { id: "antigravity" }; }
    return null;
}

for (const [name, form] of Object.entries(configs)) {
    const c = AGW.derive(form);
    const v = AGW.validate(c);
    expect(v.problems.length === 0, name + ": unexpected problems " + JSON.stringify(v.problems));
    const cards = AGW.cards(c, uuids);
    const seen = new Set();
    for (const k of cards) {
        files++;
        const id = `${name}/${k.harness}/${k.os}/${k.file}`;
        expect(!seen.has(id), id + ": duplicate card"); seen.add(id);
        expect(typeof k.content === "string" && k.content.length > 0, id + ": empty content");
        expect(k.content.endsWith("\n"), id + ": no trailing newline");
        expect(Array.isArray(k.steps) && k.steps.length > 0 && k.steps.every((s) => typeof s === "string"), id + ": steps");
        // agw-token setup would write the same settings, so the steps offer it.
        const setup = k.steps.find((s) => s.includes(" setup "));
        const bySetup = (k.harness === "desktop" && ((k.os === "windows" && c.hive === "HKLM") || k.os === "linux")) || (k.harness === "code" && k.file === "settings.json" && !c.noBetas) ||
            k.harness === "codex" || k.file === ".env" || (k.harness === "copilot" && c.copilotApi === "messages") ||
            (k.harness === "antigravity" && k.file !== "config.json");
        expect(!!setup === bySetup, id + ": setup step " + setup);
        if (setup) {
            expect(setup.includes(" --gateway " + c.gateway) && setup.includes("--ttl " + c.ttl) === (c.ttl !== 240) && setup.includes("--profile work") === (c.args.length > 0), id + ": setup flags " + setup);
        }
        // Every harness file names its harness for the sign-in page, and says which version that needs.
        const marker = markerOf(k);
        const marked = marker && (marker.proxy
            ? k.content.includes("http://127.0.0.1:" + c.proxyPort + "/.agw/harness/" + marker.id + "\n")
            // Shell words, or neighbouring array elements whatever the format's quoting.
            : k.content.replace(/&quot;|[\\",\s]+/g, " ").replace(/ +/g, " ").includes("--harness " + marker.id));
        expect(marker ? marked : !/--harness|\.agw\/harness/.test(k.content), id + ": harness marker " + JSON.stringify(marker));
        expect(k.steps.some((s) => s.includes("agw-token 1.2.0 or later")) === !!marker, id + ": minimum version step");
        expect(!/undefined|NaN|\[object/.test(k.content), id + ": placeholder leaked into output");
        const hl = AGW.highlight(k.content, AGW.langOf(k.file));
        expect(hl.replace(/<span class="tk-[a-z]+">|<\/span>/g, "") === AGW.xml(k.content), id + ": highlighting changed the text");
        const goldenFile = `${name}/${k.harness}/${k.os}/${k.file}`;
        if (golden.delete(goldenFile)) {
            if (updateGolden) { writeFileSync(join(goldenDir, goldenFile), k.content); }
            else { expect(readFileSync(join(goldenDir, goldenFile), "utf8") === k.content, goldenFile + ": differs from internal/harness/testdata/generator; change internal/harness too, then run with --update-golden"); }
        }
        if (writeDir) {
            const dir = join(writeDir, name, k.harness, k.os);
            mkdirSync(dir, { recursive: true });
            writeFileSync(join(dir, k.file), k.content);
        }
        switch (k.file.split(".").pop()) {
            case "json": {
                let o;
                try { o = JSON.parse(k.content); } catch (e) { fail(id + ": invalid JSON: " + e.message); break; }
                if (k.file === "managed-settings.json") {
                    expect(o.inferenceCredentialHelper === c.path.linux, id + ": helper path");
                    expect(typeof o.inferenceCredentialHelperTtlSec === "number", id + ": Linux integers are numbers");
                }
                if (k.file === "agw-token.json") {
                    const p = o.profiles[c.provider === "custom" ? c.profile : "default"];
                    expect(p, id + ": profile missing");
                    if (c.ttl >= 300) { expect(p["min-valid"] === "31m", id + ": min-valid, got " + p["min-valid"]); }
                    if (c.provider !== "custom") {
                        expect(p["client-id"] === (c.clientId || undefined), id + ": client-id, got " + p["client-id"]);
                        expect(p["client-secret"] === (c.clientSecret || undefined), id + ": client-secret, got " + p["client-secret"]);
                    }
                }
                if (k.file === "chatLanguageModels.json") {
                    expect(Array.isArray(o) && o.length === 1 && o[0].vendor === "customendpoint", id + ": provider group");
                    expect(!("apiKey" in o[0]), id + ": no apiKey: VS Code only reads its own secret reference");
                    expect(o[0].apiType === c.copilotApi, id + ": apiType");
                    const mdl = o[0].models[0];
                    for (const key of ["id", "name", "url", "toolCalling", "vision", "maxOutputTokens", "maxInputTokens"]) { expect(key in mdl, id + ": model needs " + key); }
                    expect(mdl.url === "http://127.0.0.1:" + c.proxyPort && mdl.id === c.copilotModel, id + ": model url and id");
                    expect(mdl.requestHeaders && mdl.requestHeaders["x-api-key"] === "REPLACE-WITH-agw-token-proxy-key", id + ": local key placeholder in x-api-key");
                }
                if (k.harness === "gemini") {
                    expect(o.security.auth.selectedType === "gemini-api-key", id + ": selectedType");
                    expect((o.model && o.model.name) === (c.geminiModel || undefined), id + ": model name");
                    expect(o.privacy.usageStatisticsEnabled === false, id + ": usage statistics");
                }
                if (k.file === "admin_settings.json") {
                    // Machine-wide: the gateway itself and agw-token as the helper, never a key.
                    expect(k.os !== "windows", id + ": the CLI ignores the helper in this file on Windows");
                    expect(o.gateway.enabled === true && o.gateway.url === c.gateway, id + ": gateway");
                    expect(o.gateway.apiKeyHelper === [c.path[k.os], ...c.args, "--harness antigravity"].join(" ") && !("apiKey" in o.gateway), id + ": helper with full path, no key");
                } else if (k.harness === "antigravity") {
                    // The file-based setup goes through the proxy; the key is a placeholder.
                    expect(o.gateway.enabled === true && o.gateway.url === "http://127.0.0.1:" + c.proxyPort, id + ": gateway is the proxy");
                    expect(typeof o.gateway.apiKey === "string" && !o.gateway.apiKey.startsWith("agw-local-") && !("apiKeyHelper" in o.gateway), id + ": placeholder key, no helper");
                    expect(!("models" in o), id + ": the gateway decides the models");
                }
                if (k.file === "settings.json" && k.harness !== "gemini") {
                    expect(o.env.CLAUDE_CODE_API_KEY_HELPER_TTL_MS === String(c.ttl * 1000), id + ": TTL ms");
                    expect(o.env.ANTHROPIC_BASE_URL === c.gateway && o.apiKeyHelper === [c.binary, ...c.args, "--harness claude-code"].join(" "), id + ": gateway and helper");
                    expect(o.env.CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS === (c.noBetas ? "1" : undefined), id + ": experimental betas");
                }
                if (k.file === ".mcp.json") { expect(/ --harness claude-code --output headers$/.test(o.mcpServers.gateway.headersHelper), id + ": headersHelper"); }
                break;
            }
            case "reg": {
                expect(k.content.startsWith("Windows Registry Editor Version 5.00\r\n\r\n["), id + ": header");
                expect(!/[^\r]\n/.test(k.content), id + ": must be CRLF throughout");
                expect(k.content.includes(`[${c.hive === "HKLM" ? "HKEY_LOCAL_MACHINE" : "HKEY_CURRENT_USER"}\\SOFTWARE\\Policies\\Claude]`), id + ": hive");
                expect(k.content.includes('"inferenceCredentialHelperWindows"="C:\\\\Program Files\\\\Agent Gateway helper\\\\' + c.binary + '.exe"'), id + ": escaped path");
                const ttlLine = c.regInts === "dword" ? '"inferenceCredentialHelperTtlSec"=dword:' + c.ttl.toString(16).padStart(8, "0") : `"inferenceCredentialHelperTtlSec"="${c.ttl}"`;
                expect(k.content.includes(ttlLine + "\r\n"), id + ": TTL line, wanted " + ttlLine);
                expect(k.content.includes('"inferenceCredentialHelperArgs"="[' + (c.args.length ? '\\"--profile\\",\\"work\\",' : "") + '\\"--harness\\",\\"claude-desktop\\"]"'), id + ": args encoding");
                break;
            }
            case "plist":
            case "mobileconfig": {
                expect(k.content.includes("<key>inferenceCredentialHelper</key>\n" + (k.file.endsWith("plist") ? "\t" : "\t\t\t") + "<string>" + c.path.macos + "</string>"), id + ": helper path");
                expect(!k.content.includes("<key>inferenceCredentialHelperWindows</key>"), id + ": Windows key in macOS file");
                expect(k.content.includes("<string>" + c.ttl + "</string>"), id + ": TTL as string");
                if (k.file.endsWith("mobileconfig")) {
                    expect(k.content.includes("<string>com.anthropic.claudefordesktop</string>"), id + ": PayloadType");
                    expect(k.content.includes("&quot;Quotes&quot; &amp; Co"), id + ": XML escaping");
                }
                if (plutil) {
                    const r = spawnSync("plutil", ["-lint", "-s", "-"], { input: k.content });
                    expect(r.status === 0, id + ": plutil -lint: " + String(r.stderr || r.stdout));
                }
                break;
            }
            case "toml": {
                const lines = k.content.split("\n");
                expect(lines[0] === 'model_provider = "gateway"', id + ": first line");
                expect(k.content.includes("base_url = \"https://agw.example.com/v1\""), id + ": base_url");
                const cmd = lines.find((l) => l.startsWith("command = "));
                if (k.os === "windows") { expect(cmd === "command = 'C:\\Program Files\\Agent Gateway helper\\" + c.binary + ".exe'", id + ": windows command " + cmd); }
                else { expect(cmd === `command = "${c.path[k.os]}"`, id + ": command " + cmd); }
                const args = lines.find((l) => l.startsWith("args = "));
                expect(args === (c.args.length ? 'args = ["--profile", "work", "--harness", "codex"]' : 'args = ["--harness", "codex"]'), id + ": args line " + args);
                expect(k.content.includes("refresh_interval_ms = " + c.ttl * 1000), id + ": refresh interval");
                expect(k.content.includes("timeout_ms = " + c.timeout * 1000), id + ": timeout");
                break;
            }
            case "env":
                expect(k.content.includes("\nGOOGLE_GEMINI_BASE_URL=http://127.0.0.1:" + c.proxyPort + "/.agw/harness/gemini-cli\n"), id + ": base URL");
                expect(/\nGEMINI_API_KEY=\S+\n/.test(k.content), id + ": key line");
                break;
            case "ps1":
            case "sh":
                if (k.harness === "antigravity") {
                    // Gateway mode: the gateway itself, agw-token as the helper, never a key.
                    const args = " " + [...c.args, "--harness antigravity"].join(" ");
                    expect(k.snippet === true, id + ": the variables are a snippet");
                    if (k.os === "windows") {
                        expect(k.content.includes('SetEnvironmentVariable("AGY_LLM_GATEWAY_URL", "' + c.gateway + '", "User")\n'), id + ": gateway URL");
                        expect(k.content.includes('SetEnvironmentVariable("AGY_LLM_GATEWAY_API_KEY_HELPER", "`"C:\\Program Files\\Agent Gateway helper\\' + c.binary + '.exe`"' + args + '", "User")\n'), id + ": helper command");
                    } else {
                        expect(k.content.includes("\nexport AGY_LLM_GATEWAY_URL=" + c.gateway + "\n"), id + ": gateway URL");
                        expect(k.content.includes("\nexport AGY_LLM_GATEWAY_API_KEY_HELPER=" + "'" + c.path[k.os] + args + "'" + "\n"), id + ": helper command");
                    }
                    expect(!/API_KEY=|agw-local-|GATEWAY_MODELS/.test(k.content), id + ": no key and no model list in the snippet");
                    break;
                }
            // falls through
            case "cmd":
                expect(k.snippet === true, id + ": commands are a snippet");
                // Paths with spaces are quoted; plain Unix paths are left as they are.
                expect(k.content.includes("\n" + (k.os === "windows" ? '"' + c.namedPath.windows + '"' : c.namedPath[k.os]) + "\n"), id + ": bare command quoting");
                expect(k.content.includes("--output headers\n"), id + ": headers command");
                expect(k.content.includes(" login" + (c.args.length ? " " + c.args.join(" ") : "") + "\n"), id + ": login command before flags");
                break;
            default:
                fail(id + ": unknown file type");
        }
    }
    const harnesses = new Set(cards.map((k) => k.harness));
    for (const h of ["desktop", "code", "codex", "copilot", "gemini", "antigravity", "other"]) { expect(harnesses.has(h), name + ": no cards for " + h); }
    expect(harnesses.has("json") === AGW.needsConfigFile(c), name + ": agw-token.json presence");
    const winDesktop = cards.filter((k) => k.harness === "desktop" && k.os === "windows").map((k) => k.file).join();
    expect(winDesktop === (c.hive === "none" ? "settings.json" : "claude-gateway.reg"), name + ": Windows file for Claude Desktop, got " + winDesktop);
    for (const os of ["windows", "macos", "linux"]) { expect(cards.some((k) => k.harness === "desktop" && k.os === os), name + ": no Claude Desktop file for " + os); }
    // The proxy steps start it with the gateway and the flags that select the configuration.
    for (const k of cards.filter((k) => k.harness === "copilot" || (k.harness === "gemini" && k.file === ".env") || (k.harness === "antigravity" && k.file === "config.json"))) {
        const install = k.steps.find((s) => s.includes(" proxy install"));
        expect(install && install.includes(" proxy install" + (c.args.length ? " " + c.args.join(" ") : "") + " --gateway " + c.gateway), name + "/" + k.harness + "/" + k.os + ": proxy install step " + install);
        expect(install && install.includes("--proxy-listen") === (c.proxyPort !== 18484), name + "/" + k.harness + "/" + k.os + ": --proxy-listen only for another port");
    }
}

for (const f of golden) { fail("internal/harness/testdata/generator/" + f + ": the generator no longer makes this file"); }

// Spot checks on the highlighter.
expect(AGW.highlight('{"a": 1}', "json") === '{<span class="tk-key">&quot;a&quot;</span>: <span class="tk-num">1</span>}', "json highlighting");
expect(AGW.highlight("<b>x</b>", "") === "&lt;b&gt;x&lt;/b&gt;", "unknown language is escaped");

console.log(`${files} generated files checked across ${Object.keys(configs).length} configurations` + (plutil ? " (plist linted with plutil)" : " (plutil not available, plist lint skipped)"));
if (failures) { console.error(failures + " check(s) failed"); process.exit(1); }
