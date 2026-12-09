/** Connect with an EvoGo ticket or with a gateway on the portal's authenticated origin. */
export function openCallSocket({ url, ticket, instanceId, signal, onState, onAudio, onError, onClose }) {
    return new Promise((resolve, reject) => {
        if (signal?.aborted) return reject(signal.reason);
        const socket = new WebSocket(url);
        socket.binaryType = "arraybuffer";
        let authenticated = false;
        const timer = setTimeout(() => socket.close(), 10000);
        const abort = () => socket.close(1000);
        signal?.addEventListener("abort", abort, { once: true });
        const session = {
            get connected() {
                return authenticated && socket.readyState === WebSocket.OPEN;
            },
            command(action, { number, callId, record } = {}) {
                if (!this.connected) return false;
                socket.send(JSON.stringify({ action, number, callId, record: record || undefined }));
                return true;
            },
            sendAudio(pcm) {
                if (!this.connected || !pcm.byteLength || socket.bufferedAmount >= pcm.byteLength * 4) return false;
                socket.send(pcm);
                return true;
            },
            close() {
                socket.close(1000);
            },
        };
        if (ticket !== undefined) socket.addEventListener("open", () => socket.send(JSON.stringify({ ticket })));
        socket.addEventListener("message", ({ data }) => {
            if (typeof data !== "string") {
                if (authenticated) onAudio?.(data);
                return;
            }
            let message;
            try {
                message = JSON.parse(data);
            } catch {
                onError?.("Resposta inválida do WebSocket de chamadas.");
                return;
            }
            if (message.type === "state") {
                if (instanceId && message.instanceId !== instanceId) {
                    socket.close(1008);
                    return;
                }
                if (!authenticated) {
                    clearTimeout(timer);
                    authenticated = true;
                    resolve(session);
                }
                onState?.(message);
            } else if (message.type === "error") {
                onError?.(message.message);
            }
        });
        socket.addEventListener("close", ({ code }) => {
            clearTimeout(timer);
            signal?.removeEventListener("abort", abort);
            if (authenticated) onClose?.(code);
            else reject(new Error("Sessão de chamadas indisponível. Confira o acesso à instância e reconecte."));
        });
    });
}
