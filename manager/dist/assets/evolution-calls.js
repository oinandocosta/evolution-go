import { mountCallDialer } from "/call/pilot/ui/dialer.mjs";

const root = document.getElementById("root");
let current;

function apiKey() {
    try {
        const stored = JSON.parse(localStorage.getItem("evolution-auth"));
        const manager = stored?.state ?? stored;
        if (new URL(manager?.apiUrl || location.origin, location.href).origin === location.origin) return manager?.apiKey;
    } catch { return undefined; }
}

async function request(path, method, callerSignal, audio = false) {
    const key = apiKey();
    if (!key) throw new Error("Entre no Manager deste servidor para abrir o discador.");
    const response = await fetch(path, {
        method, headers: { apikey: key }, cache: "no-store",
        signal: audio ? callerSignal : AbortSignal.any([callerSignal, AbortSignal.timeout(12000)]),
    });
    if (audio && response.ok) return response.blob();
    const data = await response.json().catch(() => ({}));
    if (response.status === 401) throw new Error("Entre novamente no Manager para abrir o discador.");
    if (!response.ok) throw new Error(data.error || "A operação do discador está indisponível.");
    return data;
}

function update() {
    const instanceId = /^\/manager\/instances\/([0-9a-f-]+)\/settings\/?$/i.exec(location.pathname)?.[1];
    const key = apiKey();
    if (!key || !/^\/manager(?:\/|$)/.test(location.pathname) || /^\/manager\/login\/?$/.test(location.pathname)) {
        current?.dialer.destroy();
        current = undefined;
        return;
    }
    const main = root.querySelector("main");
    if (!main) return;
    const heading = main.querySelector("h1");
    const readyId = heading?.textContent === "Configurações" ? instanceId : undefined;
    const name = readyId ? heading.nextElementSibling?.textContent : undefined;

    if (current?.key === key) {
        if (readyId && readyId !== current.route) current.dialer.suggestInstance(readyId, name);
        current.route = readyId;
        return;
    }
    current?.dialer.destroy();

    const instancePath = (id) => "/call/pilot/instances/" + encodeURIComponent(id);
    const recordingPath = (id, callId) => instancePath(id) + "/recordings/" + encodeURIComponent(callId);
    current = {
        key,
        route: readyId,
        dialer: mountCallDialer(document.body, {
            instanceId: readyId,
            instanceName: name,
            loadInstances: async (signal) => {
                const overview = await request("/dashboard/api/overview", "GET", signal);
                return overview.instances.map(({ id, name, state }) => ({
                    id, name,
                    description: { unpaired: "A parear", disconnected: "Desconectada" }[state],
                }));
            },
            inspectInstance: (signal, id) => request(instancePath(id), "GET", signal),
            enableInstance: (signal, id) => request(instancePath(id) + "/enable", "POST", signal),
            getTicket: async (signal, id) => {
                const data = await request(instancePath(id) + "/ticket", "POST", signal);
                const url = new URL("/call/pilot/socket", location.origin);
                url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
                return { ticket: data.ticket, url };
            },
            recording: {
                audio: (signal, id, callId) => request(recordingPath(id, callId) + "/audio", "GET", signal, true),
                transcript: (signal, id, callId, start) => request(recordingPath(id, callId) + "/transcript", start ? "POST" : "GET", signal),
            },
        }),
    };
}

new MutationObserver(update).observe(root, { childList: true, subtree: true });
window.addEventListener("popstate", update);
update();
