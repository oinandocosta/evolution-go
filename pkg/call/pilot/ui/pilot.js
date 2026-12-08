"use strict";

const get = (id) => document.getElementById(id);
const status = get("status");
const error = get("error");
const connection = get("connection");
const controls = get("call-controls");
const number = get("number");
let socket;
let state;
let pending = false;
let media;
let mediaVersion = 0;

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
    get("peer").textContent = state?.peer || "";
    get("peer").hidden = !state?.peer;
    get("audio-counts").hidden = !state?.callId;
    get("sent").textContent = state?.sentFrames || 0;
    get("received").textContent = state?.receivedFrames || 0;
}

function stopMedia() {
    mediaVersion++;
    if (!media) return;
    media.node?.disconnect();
    media.stream?.getTracks().forEach((track) => track.stop());
    media.context.close().catch(() => {});
    media = undefined;
}

async function startMedia() {
    if (!navigator.mediaDevices?.getUserMedia || !window.AudioContext) {
        throw new Error("Use HTTPS ou localhost para liberar o microfone.");
    }

    stopMedia();
    const version = mediaVersion;
    const next = { context: new AudioContext({ sampleRate: state.sampleRate }), playAt: 0 };
    media = next;
    const samples = state.frameSamples;
    await next.context.resume();
    const stream = await navigator.mediaDevices.getUserMedia({
        audio: { channelCount: 1, echoCancellation: true },
    });
    if (version !== mediaVersion) {
        stream.getTracks().forEach((track) => track.stop());
        return false;
    }
    next.stream = stream;
    await next.context.audioWorklet.addModule("/call/pilot/ui/capture.js");
    if (version !== mediaVersion) return false;

    next.node = new AudioWorkletNode(next.context, "pilot-capture", {
        channelCount: 1,
        processorOptions: { frameSamples: samples },
    });
    next.context.createMediaStreamSource(stream).connect(next.node);
    // The worklet captures frames; its output is silence, so there is no microphone loopback.
    next.node.connect(next.context.destination);
    next.node.port.onmessage = ({ data }) => {
        if (state?.phase === "active" && socket?.readyState === WebSocket.OPEN &&
            socket.bufferedAmount < samples * 2 * 4) {
            socket.send(data);
        }
    };
    return true;
}

function play(pcm) {
    if (!media || !state || pcm.byteLength !== state.frameSamples * 2) return;
    const { context } = media;
    if (context.state !== "running") return;
    const now = context.currentTime;
    if (media.playAt > now + .32) return;
    if (media.playAt < now) media.playAt = now + .06;
    const packet = new DataView(pcm);
    const buffer = context.createBuffer(1, state.frameSamples, state.sampleRate);
    const samples = buffer.getChannelData(0);
    for (let i = 0; i < samples.length; i++) {
        samples[i] = packet.getInt16(i * 2, true) / 32768;
    }
    const source = context.createBufferSource();
    source.buffer = buffer;
    source.connect(context.destination);
    source.start(media.playAt);
    media.playAt += buffer.duration;
}

function receive(message) {
    if (typeof message !== "string") {
        play(message);
        return;
    }
    const update = JSON.parse(message);
    if (update.type === "error") {
        pending = false;
        showError(update.message);
        if (!state || ["idle", "ended", "ringing"].includes(state.phase)) stopMedia();
    } else if (update.type === "state") {
        const changedPhase = state?.phase !== update.phase || state?.callId !== update.callId;
        state = update;
        if (changedPhase) pending = false;
        if (state.phase === "ended") stopMedia();
    }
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
        const link = new WebSocket(url);
        socket = link;
        link.binaryType = "arraybuffer";
        const deadline = setTimeout(() => link.close(), 10000);
        link.addEventListener("open", () => link.send(JSON.stringify({ ticket: data.ticket })));
        link.addEventListener("message", (event) => {
            clearTimeout(deadline);
            if (socket === link) receive(event.data);
        });
        link.addEventListener("close", (event) => {
            clearTimeout(deadline);
            if (socket !== link) return;
            socket = undefined;
            state = undefined;
            pending = false;
            stopMedia();
            if (event.code !== 1000) showError("Conexão encerrada. Confira a instância e reconecte.");
            render();
            get("apikey").focus();
        });
    } catch (problem) {
        pending = false;
        showError(problem.message || "Conexão indisponível. Tente novamente.");
        render();
    }
});

async function startCall(action) {
    if (pending || !state || socket?.readyState !== WebSocket.OPEN) return;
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
        if (!await startMedia()) return;
        const expected = action === "answer" ? state?.callId === current && state.phase === "ringing" :
            ["idle", "ended"].includes(state?.phase);
        if (socket !== link || link.readyState !== WebSocket.OPEN || !expected) {
            stopMedia();
            pending = false;
            showError("O estado da chamada mudou. Tente novamente.");
            render();
            return;
        }

        link.send(JSON.stringify({ action, number: target, callId: current }));
    } catch (problem) {
        stopMedia();
        pending = false;
        showError(problem.name === "NotAllowedError" ?
            "Permita o microfone no navegador e tente novamente." : problem.message || "O microfone está indisponível.");
        render();
    }
}

function control(action) {
    if (pending || socket?.readyState !== WebSocket.OPEN || !state?.callId) return;
    showError();
    pending = true;
    render();
    socket.send(JSON.stringify({ action, callId: state.callId }));
}

get("dial").addEventListener("submit", (event) => {
    event.preventDefault();
    startCall("dial");
});
get("answer").addEventListener("click", () => startCall("answer"));
get("reject").addEventListener("click", () => control("reject"));
get("hangup").addEventListener("click", () => control("hangup"));
get("disconnect").addEventListener("click", () => socket?.close(1000));
window.addEventListener("pagehide", () => {
    stopMedia();
    socket?.close(1000);
});
render();
