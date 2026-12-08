class PilotCapture extends AudioWorkletProcessor {
    constructor(options) {
        super();
        this.samples = options.processorOptions.frameSamples;
        this.frame = new DataView(new ArrayBuffer(this.samples * 2));
        this.offset = 0;
    }

    process(inputs) {
        const input = inputs[0]?.[0];
        if (!input) return true;

        for (const sample of input) {
            const value = Math.max(-32768, Math.min(32767, sample * 32768));
            this.frame.setInt16(this.offset * 2, value, true);
            this.offset++;
            if (this.offset === this.samples) {
                const pcm = this.frame.buffer;
                this.port.postMessage(pcm, [pcm]);
                this.frame = new DataView(new ArrayBuffer(this.samples * 2));
                this.offset = 0;
            }
        }
        return true;
    }
}

registerProcessor("pilot-capture", PilotCapture);
