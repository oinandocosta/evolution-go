import { BrowserCallAudio } from "./browser-audio.mjs";
import { openCallSocket } from "./client.mjs";

const phoneIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M22 16.9v3a2 2 0 0 1-2.2 2 18 18 0 0 1-8-2.9 18 18 0 0 1-5.8-5.8 18 18 0 0 1-2.9-8A2 2 0 0 1 5.1 3h3a2 2 0 0 1 2 1.7l.4 2.8a2 2 0 0 1-.6 2.1L8.6 11a14 14 0 0 0 4.4 4.4l1.4-1.3a2 2 0 0 1 2.1-.6l2.8.4a2 2 0 0 1 2.7 3z"/></svg>`;
const hangupIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M5.2 15.9H2.8a1.4 1.4 0 0 1-1.4-1.4v-1.9c0-.7.4-1.3 1-1.7a17.1 17.1 0 0 1 19.2 0c.6.4 1 1 1 1.7v1.9a1.4 1.4 0 0 1-1.4 1.4h-2.4a1.7 1.7 0 0 1-1.6-1.1l-.8-2.1a11.9 11.9 0 0 0-8.8 0l-.8 2.1a1.7 1.7 0 0 1-1.6 1.1z"/></svg>`;
const micIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 10v1a7 7 0 0 0 14 0v-1m-7 8v4m-3 0h6"/></svg>`;
const mutedIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="m3 3 18 18M15 9V5a3 3 0 0 0-5.9-.6M9 9v2a3 3 0 0 0 4.8 2.4M5 10v1a7 7 0 0 0 12.4 4.5M19 10v1.2M12 18v4m-3 0h6"/></svg>`;
const deviceIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M3 14v-3a9 9 0 0 1 18 0v3m0 4c0 2-2 3-5 3h-3"/><rect x="3" y="12" width="5" height="7" rx="2"/><rect x="16" y="12" width="5" height="7" rx="2"/></svg>`;
const recordIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="3" fill="currentColor" stroke="none"/></svg>`;
const waveformIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M3 10v4m4-7v10m5-14v18m5-14v10m4-7v4"/></svg>`;
const playIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="m8 5 11 7-11 7z"/></svg>`;
const downloadIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M12 3v12m-4-4 4 4 4-4M4 16v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4"/></svg>`;
const transcriptIcon = `<svg aria-hidden="true" viewBox="0 0 24 24"><path d="M7 3h7l4 4v14H7zM14 3v5h4M10 12h5m-5 4h5"/></svg>`;
const callPhases = { idle: "Disponível", calling: "Ligando", connecting: "Conectando áudio", active: "Em chamada", ended: "Chamada encerrada" };
let dialerCount = 0;
const dialerTemplate = `
    <button type="button" class="evogo-dialer-launcher" data-dialer="launcher" aria-expanded="false">${phoneIcon} Chamadas</button>
    <section class="evogo-dialer-panel" data-dialer="panel" aria-label="Discador WhatsApp" hidden>
        <header class="evogo-dialer-header">
            <div class="evogo-dialer-heading"><span class="evogo-dialer-heading-icon">${phoneIcon}</span><div><h2>Chamadas</h2><p data-dialer="instance"></p></div></div>
            <button type="button" data-dialer="minimize" aria-label="Recolher discador" title="Recolher discador"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12h14"/></svg></button>
        </header>
        <div class="evogo-dialer-body">
            <label class="evogo-dialer-field" data-dialer="instanceField" hidden>Instância do WhatsApp
                <select data-dialer="instanceSelect"><option value="">Selecione uma instância</option></select>
            </label>
            <div class="evogo-dialer-call-card" data-dialer="callCard" hidden>
                <p data-dialer="peer" class="evogo-dialer-peer" hidden></p>
                <p data-dialer="peerNumber" class="evogo-dialer-peer-number" hidden></p>
                <div class="evogo-dialer-state"><span role="status" data-dialer="status"></span><output data-dialer="duration" aria-label="Duração da chamada" aria-live="off" hidden></output></div>
            </div>
            <p data-dialer="warning" class="evogo-dialer-note" hidden>A recusa automática está ligada nas configurações da instância.</p>
            <p data-dialer="error" role="alert" class="evogo-dialer-error" hidden></p>
            <button type="button" data-dialer="connect">Conectar discador</button>
            <button type="button" data-dialer="enable" class="evogo-dialer-primary" hidden>Ativar chamadas</button>
            <label class="evogo-dialer-record-option" data-dialer="recordOption" hidden>
                <span class="evogo-dialer-recorder-icon">${recordIcon}</span>
                <span><strong>Gravar esta chamada</strong><small data-dialer="recordHint">Avise o contato antes de gravar.</small></span>
                <input type="checkbox" role="switch" data-dialer="record" aria-label="Gravar esta chamada">
            </label>
            <section class="evogo-dialer-recording" data-dialer="recording" aria-label="Gravação da chamada" hidden>
                <div class="evogo-dialer-record-heading">
                    <span class="evogo-dialer-recorder-icon">${waveformIcon}</span>
                    <p data-dialer="recordingStatus" role="status"></p>
                </div>
            </section>
            <form data-dialer="form" hidden>
                <label class="evogo-dialer-field">Número com código do país<input data-dialer="number" type="tel" inputmode="tel" autocomplete="off" placeholder="+55" maxlength="28" required></label>
                <div class="evogo-dialer-keypad" data-dialer="keypad" aria-label="Teclado numérico"></div>
                <button type="submit" class="evogo-dialer-primary" data-dialer="dial">${phoneIcon} Ligar</button>
            </form>
            <button type="button" class="evogo-dialer-record-link" data-dialer="openRecording" aria-haspopup="dialog" hidden>
                <span class="evogo-dialer-recorder-icon">${waveformIcon}</span>
                <span>Última gravação</span>
                <span class="evogo-dialer-record-link-action" aria-hidden="true">Ver</span>
            </button>
            <div class="evogo-dialer-actions" data-dialer="incoming" hidden>
                <button type="button" class="evogo-dialer-primary" data-dialer="answer">${phoneIcon} Atender</button>
                <button type="button" class="evogo-dialer-danger" data-dialer="reject">${hangupIcon} Recusar</button>
            </div>
            <div class="evogo-dialer-audio" data-dialer="audio" hidden>
                <button type="button" data-dialer="mute" aria-pressed="false"><span data-dialer="muteIcon" class="evogo-dialer-tool-icon">${micIcon}</span><span data-dialer="muteLabel">Mutar</span></button>
                <button type="button" data-dialer="devices" aria-expanded="false"><span class="evogo-dialer-tool-icon">${deviceIcon}</span>Microfone</button>
            </div>
            <label data-dialer="deviceField" class="evogo-dialer-field" hidden>Microfone<select data-dialer="microphone"><option value="">Padrão do sistema</option></select></label>
            <button type="button" data-dialer="hangup" class="evogo-dialer-end" hidden><span>${hangupIcon}</span>Desligar</button>
            <button type="button" data-dialer="disconnect" hidden>Desconectar discador</button>
        </div>
    </section>
    <dialog class="evogo-dialer-record-dialog" data-dialer="recordingDialog">
        <header class="evogo-dialer-header">
            <div class="evogo-dialer-heading"><span class="evogo-dialer-heading-icon">${waveformIcon}</span><h2 data-dialer="recordingTitle">Última gravação</h2></div>
            <button type="button" data-dialer="closeRecording" aria-label="Fechar gravação" autofocus><svg viewBox="0 0 24 24" aria-hidden="true"><path d="m6 6 12 12M6 18 18 6"/></svg></button>
        </header>
        <div class="evogo-dialer-body">
            <p class="evogo-dialer-note">WAV estéreo · Operador à esquerda, contato à direita</p>
            <div class="evogo-dialer-record-actions" data-dialer="recordingActions" hidden>
                <button type="button" data-dialer="loadAudio" aria-expanded="false">${playIcon}<span data-dialer="listenLabel">Ouvir</span></button>
                <button type="button" data-dialer="download">${downloadIcon}<span data-dialer="downloadLabel">Baixar WAV</span></button>
            </div>
            <audio data-dialer="playback" controls preload="none" aria-label="Áudio da chamada" hidden></audio>
            <p data-dialer="recordingError" class="evogo-dialer-error" role="alert" hidden></p>
            <div class="evogo-dialer-transcript" data-dialer="transcript" hidden>
                <button type="button" data-dialer="transcribe" aria-expanded="false">${transcriptIcon}<span data-dialer="transcribeLabel">Gerar transcrição</span></button>
                <p data-dialer="transcriptStatus" class="evogo-dialer-note" role="status" hidden></p>
                <ol data-dialer="segments" hidden aria-label="Trechos da transcrição"></ol>
            </div>
        </div>
    </dialog>`;

function duration(total) {
    const seconds = Math.max(0, Math.floor(total || 0));
    const hours = Math.floor(seconds / 3600);
    const parts = [Math.floor(seconds / 60) % 60, seconds % 60].map((part) => String(part).padStart(2, "0"));
    return (hours ? hours + ":" : "") + parts.join(":");
}

/** getTicket(signal, instanceId) resolves { ticket, url } from the host application's backend. */
export function mountCallDialer(container, { instanceId, instanceName, loadInstances, getTicket, inspectInstance, enableInstance, recording, onState, onMinimize }) {
    const host = document.createElement("div");
    host.className = "evogo-dialer";
    host.innerHTML = dialerTemplate;
    container.append(host);
    const fields = Object.fromEntries([...host.querySelectorAll("[data-dialer]")].map((el) => [el.dataset.dialer, el]));
    const fieldId = `evogo-dialer-${++dialerCount}`;
    fields.recordHint.id = `${fieldId}-record-hint`;
    fields.record.setAttribute("aria-describedby", fields.recordHint.id);
    fields.recordingDialog.id = `${fieldId}-recording`;
    fields.recordingTitle.id = `${fieldId}-recording-title`;
    fields.recordingDialog.setAttribute("aria-labelledby", fields.recordingTitle.id);
    fields.openRecording.setAttribute("aria-controls", fields.recordingDialog.id);
    fields.playback.id = `${fieldId}-playback`;
    fields.loadAudio.setAttribute("aria-controls", fields.playback.id);
    fields.segments.id = `${fieldId}-transcript`;
    fields.transcribe.setAttribute("aria-controls", fields.segments.id);
    const lifetime = new AbortController();
    const media = new BrowserCallAudio();
    let selectedId = instanceId || "";
    let selectedName = instanceName || "";
    let choices = [];
    let loadingInstances = false;
    let request;
    let state;
    let session;
    let instance;
    let pending = "";
    let switching = false;
    let devicesOpen = false;
    let opened = false;
    let recordRequest = new AbortController();
    let audioURL;
    let audioLoading = "";
    let audioOpen = false;
    let transcriptPending = false;
    let transcriptReady = false;
    let transcriptOpen = false;

    const idle = () => !state || state.phase === "idle" || state.phase === "ended";
    const incoming = () => state?.phase === "ringing" && state.direction === "incoming";
    const canEnable = () => !!(enableInstance && instance?.paired && !instance.enabled);
    const ringback = () => state?.direction === "outgoing" && (state.phase === "calling" || state.phase === "ringing");

    function showError(message = "") {
        fields.error.textContent = message;
        fields.error.hidden = !message;
    }

    function render() {
        media.setRingtone(!pending && incoming());
        const showInstancePicker = !!loadInstances && !state && !pending;
        const name = instance?.name || selectedName || "WhatsApp";
        fields.instance.textContent = name;
        fields.instance.title = name;
        fields.instance.hidden = showInstancePicker;
        fields.instanceField.hidden = !showInstancePicker;
        fields.instanceSelect.disabled = loadingInstances;
        fields.panel.hidden = !opened;
        fields.launcher.hidden = opened;
        fields.launcher.setAttribute("aria-expanded", String(opened));
        const ringingLabel = incoming() ? "Chamada recebida" : "Chamando";
        const label = pending || (state ? callPhases[state.phase] || ringingLabel : "Discador desconectado");
        if (fields.status.textContent !== label) fields.status.textContent = label;
        fields.callCard.hidden = !selectedId;
        fields.callCard.dataset.phase = pending ? "pending" : state?.phase || "disconnected";
        const contactName = state?.contactName || state?.contact?.name;
        const peerNumber = state?.number || "";
        const identity = contactName || peerNumber || (state?.peer ? "Contato do WhatsApp" : "");
        if (fields.peer.textContent !== identity) fields.peer.textContent = identity;
        fields.peer.hidden = !identity;
        const detail = contactName && contactName !== peerNumber ? peerNumber : "";
        if (fields.peerNumber.textContent !== detail) fields.peerNumber.textContent = detail;
        fields.peerNumber.hidden = !detail;
        fields.duration.textContent = duration(state?.durationSeconds);
        fields.duration.hidden = !state?.connectedAt;
        fields.warning.hidden = !instance?.rejectIncoming;
        fields.connect.hidden = !selectedId || !!state || canEnable();
        fields.connect.disabled = !!pending;
        fields.enable.hidden = !canEnable();
        fields.enable.disabled = !!pending;
        fields.form.hidden = !state || !idle();
        fields.dial.disabled = !!pending;
        fields.incoming.hidden = !incoming();
        fields.hangup.hidden = idle() || incoming();
        fields.audio.hidden = !state;
        fields.devices.setAttribute("aria-expanded", String(devicesOpen));
        fields.deviceField.hidden = !state || !devicesOpen;
        fields.microphone.disabled = switching || !!pending;
        fields.disconnect.hidden = !state || !idle();
        for (const action of ["answer", "reject", "hangup"]) fields[action].disabled = !!pending;
        fields.muteLabel.textContent = media.muted ? "Reativar" : "Mutar";
        if (fields.mute.getAttribute("aria-pressed") !== String(media.muted)) fields.muteIcon.innerHTML = media.muted ? mutedIcon : micIcon;
        fields.mute.setAttribute("aria-label", media.muted ? "Reativar microfone" : "Mutar");
        fields.mute.setAttribute("aria-pressed", String(media.muted));
        renderRecording();
    }

    function renderRecording() {
        fields.recordOption.hidden = !state?.recordingAvailable || (!idle() && !incoming());
        fields.record.disabled = !!pending;
        const status = state?.recordingStatus;
        const saved = status === "ready" || status === "partial";
        const hasAudio = saved && !!recording?.audio;
        const hasTranscript = saved && !!recording?.transcript && !!state?.transcriptionAvailable;
        const showDetails = idle() && (hasAudio || hasTranscript);
        const text = {
            recording: state?.phase === "active" ? "Gravando em estéreo" : "",
            saving: "Salvando gravação…",
            ready: showDetails ? "" : "Gravação salva",
            partial: showDetails ? "" : "Gravação parcial salva",
            empty: "A chamada terminou sem áudio gravado.",
            failed: "Não foi possível gravar a chamada.",
        }[status];
        fields.recording.hidden = !text;
        fields.recording.dataset.status = status || "";
        if (fields.recordingStatus.textContent !== (text || "")) fields.recordingStatus.textContent = text || "";
        fields.openRecording.hidden = !showDetails;
        fields.openRecording.disabled = !!pending;
        const title = status === "partial" ? "Gravação parcial" : "Última gravação";
        if (fields.recordingTitle.textContent !== title) fields.recordingTitle.textContent = title;
        if (!showDetails && fields.recordingDialog.open) fields.recordingDialog.close();
        fields.recordingActions.hidden = !hasAudio;
        fields.loadAudio.disabled = fields.download.disabled = !!audioLoading;
        fields.loadAudio.setAttribute("aria-expanded", String(audioOpen));
        fields.listenLabel.textContent = audioLoading === "play" ? "Carregando…" : audioOpen ? "Ocultar player" : "Ouvir";
        fields.downloadLabel.textContent = audioLoading === "download" ? "Preparando…" : "Baixar WAV";
        fields.playback.hidden = !audioOpen;
        fields.transcript.hidden = !hasTranscript;
        fields.transcribe.disabled = transcriptPending;
        fields.transcribe.setAttribute("aria-expanded", String(transcriptOpen));
        fields.transcribeLabel.textContent = transcriptPending ? "Transcrevendo…" :
            transcriptOpen ? "Ocultar transcrição" : transcriptReady ? "Ver transcrição" : "Gerar transcrição";
        fields.transcriptStatus.hidden = !fields.transcriptStatus.textContent || (transcriptReady && !transcriptOpen);
        fields.segments.hidden = !transcriptOpen || !fields.segments.childElementCount;
    }

    function clearRecording() {
        if (fields.recordingDialog.open) fields.recordingDialog.close();
        recordRequest.abort();
        recordRequest = new AbortController();
        if (audioURL) URL.revokeObjectURL(audioURL);
        audioURL = undefined;
        audioLoading = "";
        audioOpen = false;
        transcriptPending = transcriptReady = transcriptOpen = false;
        fields.playback.pause();
        fields.playback.removeAttribute("src");
        fields.playback.load();
        fields.recordingError.textContent = fields.transcriptStatus.textContent = "";
        fields.recordingError.hidden = true;
        fields.segments.replaceChildren();
    }

    async function loadAudio(download = false) {
        if (audioLoading) return;
        if (audioOpen && !download) {
            fields.playback.pause();
            audioOpen = false;
            renderRecording();
            return;
        }
        const { signal } = recordRequest;
        audioLoading = download ? "download" : "play";
        fields.recordingError.hidden = true;
        renderRecording();
        try {
            if (!audioURL) {
                const blob = await recording.audio(signal, selectedId, state.callId);
                signal.throwIfAborted();
                audioURL = URL.createObjectURL(blob);
                fields.playback.src = audioURL;
            }
            if (download) {
                const link = document.createElement("a");
                link.href = audioURL;
                link.download = "ligacao.wav";
                link.click();
            } else if (fields.recordingDialog.open) {
                audioOpen = true;
                void fields.playback.play().catch(() => {});
            }
        } catch (error) {
            if (!signal.aborted) {
                fields.recordingError.textContent = error.message;
                fields.recordingError.hidden = false;
            }
        } finally {
            if (!signal.aborted) {
                audioLoading = "";
                renderRecording();
            }
        }
    }

    async function transcribe() {
        if (transcriptPending) return;
        if (transcriptReady) {
            transcriptOpen = !transcriptOpen;
            renderRecording();
            return;
        }
        const { signal } = recordRequest;
        const id = selectedId;
        const callId = state.callId;
        transcriptPending = true;
        const transcribingLabel = "Identificando as falas do operador e do contato.";
        fields.transcriptStatus.textContent = transcribingLabel;
        renderRecording();
        try {
            let result = await recording.transcript(signal, id, callId, true);
            while (result.status === "processing" && !signal.aborted) {
                const untilRetry = Date.parse(result.retryAt) - Date.now();
                const message = untilRetry > 0
                    ? "Limite de uso atingido. A transcrição será retomada automaticamente."
                    : transcribingLabel;
                if (fields.transcriptStatus.textContent !== message) fields.transcriptStatus.textContent = message;
                const pollInterval = untilRetry > 0 ? Math.min(15000, Math.max(1000, untilRetry)) : 1000;
                await new Promise((resolve) => setTimeout(resolve, pollInterval));
                signal.throwIfAborted();
                result = await recording.transcript(signal, id, callId, false);
            }
            signal.throwIfAborted();
            if (result.status !== "ready") {
                throw new Error(result.failure === "rate_limit"
                    ? "O transcritor atingiu o limite de uso. Tente novamente mais tarde."
                    : "Não foi possível concluir a transcrição. Tente novamente.");
            }
            const segments = result.segments || [];
            for (const segment of segments) {
                const item = document.createElement("li");
                const speaker = document.createElement("strong");
                speaker.textContent = duration(segment.startSeconds) + " · " + (segment.speaker === "operator" ? "Operador" : "Contato");
                item.append(speaker, document.createTextNode(segment.text));
                fields.segments.append(item);
            }
            transcriptReady = transcriptOpen = true;
            fields.transcriptStatus.textContent = segments.length ? "Transcrição pronta" : "Nenhuma fala reconhecida na gravação.";
        } catch (error) {
            if (!signal.aborted) fields.transcriptStatus.textContent = error.message;
        } finally {
            if (!signal.aborted) {
                transcriptPending = false;
                renderRecording();
            }
        }
    }

    function populateInstances() {
        const rows = selectedId && !choices.some((choice) => choice.id === selectedId)
            ? [{ id: selectedId, name: selectedName || selectedId }, ...choices] : choices;
        const options = rows.map(({ id, name, description }) => new Option(description ? `${name} · ${description}` : name, id));
        fields.instanceSelect.replaceChildren(new Option("Selecione uma instância", ""), ...options);
        fields.instanceSelect.value = selectedId;
    }

    async function listInstances() {
        if (!loadInstances || loadingInstances) return;
        loadingInstances = true;
        render();
        try {
            choices = await loadInstances(lifetime.signal);
            if (!lifetime.signal.aborted) populateInstances();
        } catch {
            if (!lifetime.signal.aborted && !selectedId) showError("Não foi possível carregar as instâncias. Reabra o discador para tentar novamente.");
        } finally {
            loadingInstances = false;
            render();
        }
    }

    async function listInputs() {
        const inputs = await media.inputs().catch(() => []);
        const active = media.deviceId;
        const options = inputs.map(({ deviceId, label }, index) => new Option(label || `Microfone ${index + 1}`, deviceId));
        if (active && !inputs.some(({ deviceId }) => deviceId === active)) options.push(new Option("Microfone selecionado", active));
        fields.microphone.replaceChildren(new Option("Padrão do sistema", ""), ...options);
        fields.microphone.value = active;
    }

    async function connect(enable = false) {
        if (!selectedId || pending || state || lifetime.signal.aborted) return;
        media.prepareRingtone();
        const id = selectedId;
        const attempt = new AbortController();
        request = attempt;
        const signal = AbortSignal.any([lifetime.signal, attempt.signal]);
        pending = enable ? "Ativando nesta instância" : "Conectando à instância";
        showError();
        render();
        try {
            instance = enable ? await enableInstance(signal, id) : await inspectInstance?.(signal, id);
            if (instance && instance.instanceId !== id) throw new Error("A instância selecionada mudou. Abra o discador novamente.");
            if (enable && !instance?.ready) {
                for (let attempt = 0; attempt < 16 && !instance?.ready && !signal.aborted; attempt++) {
                    await new Promise((resolve) => setTimeout(resolve, 1000));
                    signal.throwIfAborted();
                    instance = await inspectInstance(signal, id);
                }
            }
            if (instance && !instance.paired) throw new Error("Pareie o WhatsApp desta instância para usar o discador.");
            if (canEnable()) {
                showError("A primeira ativação reconecta esta instância usando o pareamento atual.");
                return;
            }
            if (instance && !instance.ready) throw new Error("Conecte esta instância ao WhatsApp no Manager e tente novamente.");
            const { url, ticket } = await getTicket(signal, id);
            session = await openCallSocket({
                url, ticket, instanceId: id, signal,
                onState: (update) => {
                    if (signal.aborted) return;
                    const reviewingRecording = fields.recordingDialog.open;
                    if (state?.callId !== update.callId) clearRecording();
                    const changedPhase = state?.phase !== update.phase || state?.callId !== update.callId;
                    if (changedPhase) pending = "";
                    state = update;
                    if (incoming()) opened = true;
                    if (changedPhase && state.phase === "ended") media.stop({ playEndedTone: true });
                    else media.setRingback(ringback());
                    render();
                    if (reviewingRecording && incoming() && !fields.recordingDialog.open) fields.answer.focus();
                    onState?.(update);
                },
                onAudio: (pcm) => media.play(pcm),
                onError: (message) => {
                    if (signal.aborted) return;
                    pending = "";
                    if (idle() || incoming()) media.stop();
                    showError(message);
                    render();
                },
                onClose: (code) => {
                    if (signal.aborted) return;
                    const restoreFocus = document.activeElement === fields.disconnect;
                    clearRecording();
                    fields.record.checked = false;
                    state = session = undefined;
                    pending = "";
                    media.stop();
                    media.closeRingtone();
                    if (code !== 1000) showError("O discador perdeu a conexão com a instância.");
                    render();
                    if (restoreFocus) (loadInstances ? fields.instanceSelect : fields.connect).focus();
                },
            });
            void listInputs();
        } catch (error) {
            if (!signal.aborted) showError(error.message);
        } finally {
            if (request === attempt) {
                pending = "";
                if (!session) media.closeRingtone();
                render();
            }
        }
    }

    function closeSession() {
        clearRecording();
        fields.record.checked = false;
        request?.abort();
        request = undefined;
        session?.close();
        state = session = instance = undefined;
        pending = "";
        media.stop();
        media.closeRingtone();
    }

    function selectInstance(id, name) {
        if (pending || !idle() || selectedId === id) return;
        closeSession();
        selectedId = id;
        selectedName = name;
        showError();
        populateInstances();
        render();
    }

    async function call(action) {
        if (pending || !session?.connected || !state) return;
        const activeSession = session;
        const callId = state.callId;
        const number = fields.number.value.trim().replace(/[\s().-]/g, "");
        const record = !!state.recordingAvailable && fields.record.checked;
        if (action === "dial" && !/^\+?[1-9][0-9]{1,14}$/.test(number)) {
            showError("Digite o telefone completo com o código do país.");
            fields.number.focus();
            return;
        }
        showError();
        pending = action === "dial" ? "Ligando" : "Atendendo";
        render();
        try {
            if (!await media.start(state, (pcm) => { if (state?.phase === "active") activeSession.sendAudio(pcm); })) return;
            const unchanged = action === "dial" ? idle() : incoming() && state.callId === callId;
            if (!unchanged || session !== activeSession || !activeSession.command(action, { number, callId, record })) {
                throw new Error("A chamada mudou de estado. Tente novamente.");
            }
            fields.record.checked = false;
            if (action === "dial") media.setRingback(true);
            void listInputs();
        } catch (error) {
            media.stop();
            pending = "";
            showError(error.name === "NotAllowedError" ? "Permita o microfone no navegador e tente novamente." : error.message);
            render();
        }
    }

    async function switchInput() {
        switching = true;
        render();
        try {
            await media.selectInput(fields.microphone.value);
            showError();
        } catch {
            fields.microphone.value = media.deviceId;
            showError("Não foi possível usar esse microfone. A seleção anterior foi mantida.");
        } finally {
            switching = false;
            render();
        }
    }

    function minimize() {
        opened = false;
        render();
        fields.launcher.focus();
        onMinimize?.();
    }

    function open(number) {
        if (typeof number === "string" && idle()) fields.number.value = number.slice(0, fields.number.maxLength);
        opened = true;
        if (state) media.prepareRingtone();
        render();
        fields.minimize.focus();
        if (!state) {
            if (loadInstances) void listInstances();
            else void connect();
        }
    }

    for (const digit of "123456789+0⌫") {
        const key = document.createElement("button");
        key.type = "button";
        key.textContent = digit;
        if (digit === "⌫") key.setAttribute("aria-label", "Apagar dígito");
        key.addEventListener("click", () => {
            const input = fields.number;
            const start = input.selectionStart ?? input.value.length;
            const end = input.selectionEnd ?? start;
            if (digit === "⌫") input.setRangeText("", end === start ? Math.max(0, start - 1) : start, end, "end");
            else if (input.value.length - end + start < input.maxLength) input.setRangeText(digit, start, end, "end");
        });
        fields.keypad.append(key);
    }

    fields.launcher.addEventListener("click", () => open());
    fields.minimize.addEventListener("click", minimize);
    fields.panel.addEventListener("keydown", (event) => { if (event.key === "Escape") minimize(); });
    for (const action of ["connect", "enable"]) fields[action].addEventListener("click", () => {
        fields.minimize.focus();
        void connect(action === "enable");
    });
    fields.instanceSelect.addEventListener("change", () => {
        const id = fields.instanceSelect.value;
        selectInstance(id, choices.find((choice) => choice.id === id)?.name || "");
    });
    fields.form.addEventListener("submit", (event) => { event.preventDefault(); void call("dial"); });
    fields.answer.addEventListener("click", () => void call("answer"));
    for (const action of ["hangup", "reject"]) fields[action].addEventListener("click", () => {
        if (!pending && state?.callId && session?.command(action, { callId: state.callId })) {
            fields.record.checked = false;
            media.setRingback(false);
            pending = "Encerrando";
            render();
        }
    });
    fields.disconnect.addEventListener("click", () => session?.close());
    fields.openRecording.addEventListener("click", () => fields.recordingDialog.showModal());
    fields.closeRecording.addEventListener("click", () => fields.recordingDialog.close());
    fields.recordingDialog.addEventListener("close", () => fields.playback.pause());
    fields.loadAudio.addEventListener("click", () => void loadAudio());
    fields.download.addEventListener("click", () => void loadAudio(true));
    fields.transcribe.addEventListener("click", () => void transcribe());
    fields.microphone.addEventListener("change", () => void switchInput());
    fields.mute.addEventListener("click", () => { media.setMuted(!media.muted); render(); });
    fields.devices.addEventListener("click", () => {
        devicesOpen = !devicesOpen;
        render();
        if (devicesOpen) {
            void listInputs();
            fields.microphone.focus();
        }
    });
    navigator.mediaDevices?.addEventListener("devicechange", listInputs, { signal: lifetime.signal });
    window.addEventListener("pagehide", () => { closeSession(); render(); }, { signal: lifetime.signal });
    populateInstances();
    render();

    return {
        get isBusy() { return !idle() || !!pending; },
        get isOpen() { return opened || !!state; },
        get isExpanded() { return opened; },
        open,
        suggestInstance(id, name) { if (!selectedId) selectInstance(id, name); },
        destroy() { lifetime.abort(); closeSession(); host.remove(); },
    };
}
