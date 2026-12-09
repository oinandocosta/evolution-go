import { BrowserCallAudio } from "./browser-audio.mjs";
import { openCallSocket } from "./client.mjs";

/** Connect the portal's own interface to an authorized call session. */
export async function connectCallController({ url, ticket, instanceId, signal, onState, onError, onClose }) {
    const media = new BrowserCallAudio();
    const address = new URL(url, location.href);
    if (address.protocol === "http:") address.protocol = "ws:";
    if (address.protocol === "https:") address.protocol = "wss:";
    let state;
    let starting = false;
    let pending;

    function idle() {
        return state && (state.phase === "idle" || state.phase === "ended");
    }

    function incoming() {
        return state?.direction === "incoming" && state.phase === "ringing";
    }

    const session = await openCallSocket({
        url: address, ticket, instanceId, signal,
        onState(update) {
            const changed = state?.callId !== update.callId || state?.phase !== update.phase;
            if (changed || update.ready === false) pending = undefined;
            state = Object.freeze(update);
            if (changed && state.phase === "ended") media.stop({ playEndedTone: true });
            else if (state.ready === false) media.stop();
            else media.setRingback(pending === "dial" || (state.direction === "outgoing" && ["calling", "ringing"].includes(state.phase)));
            onState?.(state);
        },
        onAudio(pcm) {
            if (state?.phase === "active") media.play(pcm);
        },
        onError(message) {
            pending = undefined;
            if (idle() || incoming()) media.stop();
            onError?.(message);
        },
        onClose(code) {
            state = undefined;
            pending = undefined;
            media.stop();
            onClose?.(code);
        },
    });

    async function start(action, number, record) {
        const canStart = () => action === "dial" ? idle() && state.available !== false : incoming();
        if (starting || pending || !session.connected || !canStart()) throw new Error("Ação indisponível nesta chamada.");
        const callId = state.callId;
        starting = true;
        try {
            if (!await media.start(state, (pcm) => { if (state?.phase === "active") session.sendAudio(pcm); }) ||
                !canStart() || state.callId !== callId || !session.command(action, { number, callId, record })) {
                throw new Error("O estado da chamada mudou. Tente novamente.");
            }
            pending = action;
            if (action === "dial") media.setRingback(true);
        } catch (error) {
            media.stop();
            throw error;
        } finally {
            starting = false;
        }
    }

    function control(action) {
        if (starting || pending || !state?.callId || idle() || incoming() !== (action === "reject") ||
            !session.command(action, { callId: state.callId })) return false;
        pending = action;
        media.setRingback(false);
        return true;
    }

    return {
        get state() { return state; },
        get muted() { return media.muted; },
        get input() { return media.deviceId; },
        dial(number, { record } = {}) { return start("dial", number.trim().replace(/[\s().-]/g, ""), record); },
        answer({ record } = {}) { return start("answer", undefined, record); },
        reject() { return control("reject"); },
        hangup() { return control("hangup"); },
        mute(muted = true) { media.setMuted(muted); },
        inputs() { return media.inputs(); },
        selectInput(deviceId) { return media.selectInput(deviceId); },
        close() { session.close(); media.stop(); },
    };
}
