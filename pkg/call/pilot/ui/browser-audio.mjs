function callTone(context, length, notes) {
    const rate = context.sampleRate;
    const sound = context.createBuffer(1, Math.round(length * rate), rate);
    const samples = sound.getChannelData(0);
    const fadeSamples = .012 * rate;
    for (const { offset, duration, frequency } of notes) {
        const start = Math.round(offset * rate);
        const size = Math.round(duration * rate);
        for (let i = 0; i < size; i++) {
            const fade = Math.min(1, i / fadeSamples, (size - 1 - i) / fadeSamples);
            samples[start + i] = .065 * fade * Math.sin((2 * Math.PI * frequency * i) / rate);
        }
    }
    return sound;
}

/** Microphone capture and playback for the PCM format announced by the pilot. */
export class BrowserCallAudio {
    constructor() {
        this.current = null;
        this.ringtone = null;
        this.deviceId = "";
        this.muted = false;
        this.inputRevision = 0;
    }

    async start({ sampleRate, frameSamples }, onFrame) {
        if (!navigator.mediaDevices?.getUserMedia || !window.AudioContext) {
            throw new Error("Use HTTPS ou localhost para liberar o microfone.");
        }
        this.stop();
        const media = { context: new AudioContext({ sampleRate }), frameSamples, playAt: 0 };
        this.current = media;
        try {
            await media.context.resume();
            await media.context.audioWorklet.addModule(new URL("./capture.js", import.meta.url));
            if (this.current !== media) return false;

            const node = new AudioWorkletNode(media.context, "pilot-capture", {
                channelCount: 1,
                processorOptions: { frameSamples },
            });
            media.node = node;
            // The worklet emits silence at its output, avoiding microphone loopback.
            node.connect(media.context.destination);
            node.port.onmessage = ({ data }) => {
                if (this.current === media && !this.muted) onFrame(data);
            };
            return await this.selectInput(this.deviceId);
        } catch (error) {
            if (this.current === media) this.stop();
            throw error;
        }
    }

    async inputs() {
        const devices = await navigator.mediaDevices?.enumerateDevices() ?? [];
        return devices.filter(({ kind, deviceId }) => kind === "audioinput" && deviceId && deviceId !== "default" && deviceId !== "communications");
    }

    async selectInput(deviceId) {
        const media = this.current;
        if (!media?.node) {
            this.deviceId = deviceId;
            return true;
        }
        const revision = ++this.inputRevision;
        const audio = { channelCount: 1, echoCancellation: true };
        if (deviceId) audio.deviceId = { exact: deviceId };
        const stream = await navigator.mediaDevices.getUserMedia({ audio });
        if (this.current !== media || revision !== this.inputRevision) {
            stream.getTracks().forEach((track) => track.stop());
            return false;
        }

        try {
            const source = media.context.createMediaStreamSource(stream);
            stream.getAudioTracks().forEach((track) => { track.enabled = !this.muted; });
            source.connect(media.node);
            media.source?.disconnect();
            media.stream?.getTracks().forEach((track) => track.stop());
            media.source = source;
            media.stream = stream;
            this.deviceId = deviceId;
            return true;
        } catch (error) {
            stream.getTracks().forEach((track) => track.stop());
            throw error;
        }
    }

    setMuted(muted) {
        this.muted = muted;
        this.current?.stream?.getAudioTracks().forEach((track) => { track.enabled = !muted; });
    }

    // Prepare playback during the operator's click, before an incoming offer arrives.
    prepareRingtone() {
        if (!window.AudioContext) return;
        try {
            this.ringtone ??= { context: new AudioContext(), source: null };
            const { context } = this.ringtone;
            if (context.state !== "running") void context.resume().catch(() => {});
        } catch {
            // The call session remains usable if the browser cannot play alert tones.
        }
    }

    setRingtone(enabled) {
        const ringtone = this.ringtone;
        if (!ringtone || !!ringtone.source === enabled) return;
        if (!enabled) {
            ringtone.source.stop();
            ringtone.source.disconnect();
            ringtone.source = null;
            return;
        }

        const { context } = ringtone;
        const source = context.createBufferSource();
        source.buffer = callTone(context, 3, [
            { offset: 0, duration: .18, frequency: 660 },
            { offset: .28, duration: .18, frequency: 784 },
        ]);
        source.loop = true;
        source.connect(context.destination);
        source.start();
        ringtone.source = source;
    }

    closeRingtone() {
        if (!this.ringtone) return;
        this.setRingtone(false);
        void this.ringtone.context.close().catch(() => {});
        this.ringtone = null;
    }

    setRingback(enabled) {
        const media = this.current;
        if (!media || !!media.ringback === enabled) return;
        if (!enabled) {
            media.ringback.stop();
            media.ringback.disconnect();
            media.ringback = undefined;
            return;
        }

        // One second of local tone, followed by a four-second pause.
        const { context } = media;
        const source = context.createBufferSource();
        source.buffer = callTone(context, 5, [{ offset: 0, duration: 1, frequency: 425 }]);
        source.loop = true;
        source.connect(context.destination);
        source.start();
        media.ringback = source;
    }

    play(pcm) {
        const media = this.current;
        if (!media || pcm.byteLength !== media.frameSamples * 2) return;
        const { context, frameSamples } = media;
        if (context.state !== "running") return;
        const now = context.currentTime;
        if (media.playAt > now + .32) return;
        if (media.playAt < now) media.playAt = now + .06;
        const packet = new DataView(pcm);
        const buffer = context.createBuffer(1, frameSamples, context.sampleRate);
        const samples = buffer.getChannelData(0);
        for (let i = 0; i < frameSamples; i++) {
            samples[i] = packet.getInt16(i * 2, true) / 32768;
        }
        const source = context.createBufferSource();
        source.buffer = buffer;
        source.connect(context.destination);
        source.start(media.playAt);
        media.playAt += buffer.duration;
    }

    stop({ playEndedTone = false } = {}) {
        const media = this.current;
        if (!media) return;
        this.setRingback(false);
        this.current = null;
        media.source?.disconnect();
        media.node?.disconnect();
        media.stream?.getTracks().forEach((track) => track.stop());

        const { context } = media;
        const closeContext = () => { void context.close().catch(() => {}); };
        if (!playEndedTone || context.state !== "running") {
            closeContext();
            return;
        }

        const tone = context.createBufferSource();
        tone.buffer = callTone(context, .28, [
            { offset: 0, duration: .11, frequency: 540 },
            { offset: .15, duration: .13, frequency: 370 },
        ]);
        tone.connect(context.destination);
        tone.addEventListener("ended", closeContext, { once: true });
        tone.start(Math.max(context.currentTime, media.playAt));
    }
}
