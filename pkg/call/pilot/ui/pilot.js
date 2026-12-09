import { openCallSocket } from "./client.mjs";
import { BrowserCallAudio } from "./browser-audio.mjs";

const get = (id) => document.getElementById(id);
const status = get("status");
const error = get("error");
const connection = get("connection");
const controls = get("call-controls");
const number = get("number");
let socket;
let state;
let pending = false;
const media = new BrowserCallAudio();

function showError(message = "") {
    error.textContent = message;
    error.hidden = !message;
}

function render() {
    const connected = Boolean(state);
    const idle = !state || ["idle", "ended"].includes(state.phase);
    const incoming = state?.phase === "ringing" && state.direction === "incoming";
    const labels = {
        idle: "Aguardando chamada",
        calling: "Chamando",
        ringing: incoming ? "Chamada recebida" : "Chamando",
        connecting: "Conectando o áudio",
        active: "Em chamada",
        ended: "Chamada encerrada",
    };
    const label = connected ? labels[state.phase] : pending ? "Conectando à instância" : "Conecte a instância de teste.";
    if (status.textContent !== label) status.textContent = label;
    connection.hidden = connected;
    controls.hidden = !connected;
    get("connect").disabled = pending;
    get("dial").hidden = !idle;
    get("dial-button").disabled = pending;
    get("call-actions").hidden = idle;
    get("answer").hidden = !incoming;
    get("reject").hidden = !incoming;
    get("hangup").hidden = idle || incoming;
    for (const id of ["answer", "reject", "hangup"]) get(id).disabled = pending;
    const peer = [state?.contactName, state?.number].filter(Boolean).join(" · ") || state?.peer || "";
    get("peer").textContent = peer;
    get("peer").hidden = !peer;
    get("audio-counts").hidden = !state?.callId;
    get("sent").textContent = state?.sentFrames || 0;
    get("received").textContent = state?.receivedFrames || 0;
}

function receiveState(update) {
    const changedPhase = state?.phase !== update.phase || state?.callId !== update.callId;
    state = update;
    if (changedPhase) pending = false;
    if (changedPhase && state.phase === "ended") media.stop({ playEndedTone: true });
    render();
}

function receiveError(message) {
    pending = false;
    showError(message);
    if (!state || ["idle", "ended", "ringing"].includes(state.phase)) media.stop();
    render();
}

connection.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (pending) return;
    pending = true;
    render();
    showError();
    try {
        const response = await fetch("/call/pilot/ticket", {
            method: "POST",
            headers: { apikey: get("apikey").value },
            signal: AbortSignal.timeout(10000),
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok) throw new Error(data.error || "A chave da instância não foi aceita.");

        const url = new URL("/call/pilot/socket", location.href);
        url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
        socket = await openCallSocket({
            url,
            ticket: data.ticket,
            onState: receiveState,
            onError: receiveError,
            onAudio: (pcm) => media.play(pcm),
            onClose: (code) => {
                socket = undefined;
                state = undefined;
                pending = false;
                media.stop();
                if (code !== 1000) showError("Conexão encerrada. Confira a instância e reconecte.");
                render();
                get("apikey").focus();
            },
        });
    } catch (problem) {
        pending = false;
        showError(problem.message || "Conexão indisponível. Tente novamente.");
        render();
    }
});

async function startCall(action) {
    if (pending || !state || !socket?.connected) return;
    const link = socket;
    const current = state.callId;
    const target = number.value.trim();
    if (action === "dial" && !/^\+?[1-9][0-9]{1,14}$/.test(target)) {
        showError("Digite o telefone completo com o código do país.");
        number.focus();
        return;
    }

    pending = true;
    showError();
    render();
    try {
        if (!await media.start(state, (frame) => {
            if (state?.phase === "active") link.sendAudio(frame);
        })) return;
        const expected = action === "answer" ? state?.callId === current && state.phase === "ringing" :
            ["idle", "ended"].includes(state?.phase);
        if (socket !== link || !link.connected || !expected) {
            media.stop();
            pending = false;
            showError("O estado da chamada mudou. Tente novamente.");
            render();
            return;
        }

        link.command(action, { number: target, callId: current });
    } catch (problem) {
        media.stop();
        pending = false;
        showError(problem.name === "NotAllowedError" ?
            "Permita o microfone no navegador e tente novamente." : problem.message || "O microfone está indisponível.");
        render();
    }
}

function control(action) {
    if (pending || !socket?.connected || !state?.callId) return;
    showError();
    pending = true;
    render();
    socket.command(action, { callId: state.callId });
}

get("dial").addEventListener("submit", (event) => {
    event.preventDefault();
    startCall("dial");
});
get("answer").addEventListener("click", () => startCall("answer"));
get("reject").addEventListener("click", () => control("reject"));
get("hangup").addEventListener("click", () => control("hangup"));
get("disconnect").addEventListener("click", () => socket?.close());
window.addEventListener("pagehide", () => {
    media.stop();
    socket?.close();
});
render();
