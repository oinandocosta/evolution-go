(() => {
    const root = document.getElementById("root");
    const template = document.getElementById("evolution-dashboard-template");
    const creditTemplate = document.getElementById("evolution-manager-credit-template");
    const number = new Intl.NumberFormat("pt-BR");
    const date = new Intl.DateTimeFormat("pt-BR", { dateStyle: "short" });
    const dateTime = new Intl.DateTimeFormat("pt-BR", { dateStyle: "short", timeStyle: "short" });
    const time = new Intl.DateTimeFormat("pt-BR", { timeStyle: "short" });
    const states = { online: "Conectado", disconnected: "Desconectado", unpaired: "A parear" };
    const badgeClass = "inline-flex items-center justify-center rounded-md border border-transparent px-2 py-0.5 text-xs font-medium w-fit whitespace-nowrap shrink-0 overflow-hidden";
    let active;

    function managerKey() {
        try {
            const auth = JSON.parse(localStorage.getItem("evolution-auth"));
            const session = auth?.state ?? auth;
            const origin = new URL(session?.apiUrl || location.origin, location.origin).origin;
            return origin === location.origin ? session?.apiKey : null;
        } catch {
            return null;
        }
    }

    function make(tag, className, text) {
        const element = document.createElement(tag);
        if (className) element.className = className;
        if (text !== undefined) element.textContent = text;
        return element;
    }

    function normalized(value) {
        return value.toLocaleLowerCase("pt-BR").normalize("NFD").replace(/\p{Diacritic}/gu, "");
    }

    function exportCSV(filename, rows) {
        const escape = (value) => {
            let cell = String(value ?? "");
            if (typeof value === "string" && /^\s*[=+@-]/.test(cell)) cell = "'" + cell;
            return '"' + cell.replaceAll('"', '""') + '"';
        };
        const csv = rows.map((row) => row.map(escape).join(";")).join("\r\n");
        const url = URL.createObjectURL(new Blob(["\ufeff", csv], { type: "text/csv;charset=utf-8" }));
        const link = make("a");
        link.href = url;
        link.download = filename + "-" + new Date().toISOString().slice(0, 10) + ".csv";
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
    }

    function mountDashboard(view) {
        const lifetime = new AbortController();
        const fields = Object.fromEntries([...view.querySelectorAll("[data-field]")]
            .map((element) => [element.dataset.field, element]));
        let overview;
        let history;
        let instances = [];
        let loading = false;
        let historyRevision = 0;

        function put(field, value) {
            fields[field].textContent = typeof value === "number" ? number.format(value) : value;
        }

        async function request(path) {
            const key = managerKey();
            if (!key) throw new Error("Abra o Manager no endereço do seu servidor para consultar as métricas.");
            const response = await fetch(path, {
                headers: { apikey: key },
                cache: "no-store",
                signal: AbortSignal.any([lifetime.signal, AbortSignal.timeout(11000)]),
            });
            if (response.status === 401) throw new Error("Entre novamente no Manager para consultar as métricas.");
            if (!response.ok) throw new Error("A consulta falhou. Use Atualizar para tentar novamente.");
            return response.json();
        }

        function renderInstances() {
            if (!overview) return;
            const query = normalized(fields.search.value.trim());
            const state = fields.status.value;
            instances = overview.instances.filter((item) => (!state || state === item.state) && normalized(item.name).includes(query));
            const rows = document.createDocumentFragment();
            for (const item of instances) {
                const row = make("tr");
                const link = make("a", "", item.name || "Instância sem nome");
                link.href = "/manager/instances/" + encodeURIComponent(item.id) + "/settings";
                row.insertCell().append(link);
                const connected = item.state === "online";
                const colors = connected ? "bg-green-500/10 text-green-500 hover:bg-green-500/20" : "bg-red-500/10 text-red-500 hover:bg-red-500/20";
                const badge = make("span", `${badgeClass} ${colors}`, connected ? states.online : states.disconnected);
                badge.dataset.slot = "badge";
                row.insertCell().append(badge);
                row.insertCell().textContent = item.channels.join(", ") || "Nenhum";
                row.insertCell().textContent = item.callsEnabled ? "Habilitadas" : "Desabilitadas";
                row.insertCell().textContent = date.format(new Date(item.createdAt));
                rows.append(row);
            }
            fields["instance-rows"].replaceChildren(rows);
            fields["instance-table"].hidden = instances.length === 0;
            fields["export-instances"].disabled = instances.length === 0;
            fields.clear.hidden = !query && !state;
            fields.empty.hidden = instances.length !== 0;
            put("empty", overview.instances.length ? "Nenhuma instância corresponde aos filtros." : "Ainda não há instâncias cadastradas.");
            put("instance-count", number.format(instances.length) + " de " + number.format(overview.instances.length) + " instâncias");
        }

        function renderOverview(data) {
            overview = data;
            for (const state of ["total", "online", "disconnected", "unpaired"]) put(state, data.totals[state]);
            put("channels-summary", number.format(data.totals.withChannels) + " com canais configurados");
            const share = data.totals.total ? Math.round(100 * data.totals.online / data.totals.total) : 0;
            put("online-summary", share + "% das instâncias");
            const captured = new Date(data.capturedAt);
            fields.timestamp.dateTime = captured.toISOString();
            fields.timestamp.hidden = false;
            put("timestamp", "Atualizado às " + time.format(captured));
            renderInstances();
        }

        function renderCalls(calls, status = "") {
            const total = calls ? calls.incoming + calls.outgoing : 0;
            put("call-total", calls ? total : "–");
            fields["call-ring"].classList.toggle("has-calls", total > 0);
            fields["call-ring"].style.setProperty("--received-share", (total ? 100 * calls.incoming / total : 0) + "%");
            const message = calls && !total ? "Nenhuma chamada no período." : status;
            fields["call-status"].hidden = !message;
            put("call-status", message);
            for (const type of ["incoming", "outgoing", "connected"]) put("call-" + type, calls?.[type] ?? "–");
            const seconds = calls?.connectedSeconds ?? 0;
            const minutes = Math.floor(seconds / 60);
            put("call-duration", !calls ? "–" : minutes >= 60
                ? Math.floor(minutes / 60) + " h " + minutes % 60 + " min"
                : (minutes ? minutes + " min " : "") + seconds % 60 + " s");
        }

        function renderChart(points) {
            const maxValue = Math.max(...points.map((point) => point.total), 1);
            const step = Math.max(1, Math.ceil(maxValue / 3));
            const top = Math.ceil(maxValue / step) * step;
            const scale = make("div", "evogo-scale");
            const columns = make("div", "evogo-columns");
            const gridlines = make("div", "evogo-gridlines");
            scale.setAttribute("aria-hidden", "true");
            gridlines.setAttribute("aria-hidden", "true");
            columns.setAttribute("role", "group");
            columns.setAttribute("aria-label", "Intervalos do histórico de conexões");
            for (let value = top; value >= 0; value -= step) {
                scale.append(make("span", "", number.format(value)));
                gridlines.append(make("i"));
            }
            columns.append(gridlines);
            const rows = document.createDocumentFragment();
            const labelEvery = Math.ceil(points.length / 7);
            let selected;
            const select = (column) => {
                if (selected) {
                    selected.tabIndex = -1;
                    selected.setAttribute("aria-pressed", "false");
                }
                selected = column;
                column.tabIndex = 0;
                column.setAttribute("aria-pressed", "true");
                put("history-detail", column.getAttribute("aria-label"));
            };
            const buttons = points.map((point, index) => {
                const column = make("button", "evogo-column");
                const stamp = dateTime.format(new Date(point.at));
                const summary = point.samples ? number.format(point.online) + " de " + number.format(point.total) + " conectadas" : "sem coleta";
                const bar = make("span", point.samples ? "evogo-bar" : "evogo-bar is-gap");
                if (point.samples) {
                    bar.style.height = "max(2px, " + point.total * 100 / top + "%)";
                    const connected = make("i");
                    connected.style.height = (point.total ? point.online * 100 / point.total : 0) + "%";
                    bar.append(connected);
                }
                const label = make("span", "evogo-bar-label", index % labelEvery === 0 || index === points.length - 1 ? point.label : "");
                column.type = "button";
                column.tabIndex = -1;
                column.setAttribute("aria-label", stamp + " · " + summary);
                column.setAttribute("aria-pressed", "false");
                label.setAttribute("aria-hidden", "true");
                column.append(bar, label);
                column.addEventListener("pointerenter", () => put("history-detail", column.getAttribute("aria-label")));
                column.addEventListener("focus", () => select(column));
                column.addEventListener("click", () => select(column));
                columns.append(column);
                const row = make("tr");
                row.insertCell().textContent = stamp;
                row.insertCell().textContent = point.samples ? number.format(point.online) : "Sem coleta";
                row.insertCell().textContent = point.samples ? number.format(point.total) : "—";
                rows.append(row);
                return column;
            });
            columns.addEventListener("pointerleave", () => put("history-detail", selected.getAttribute("aria-label")));
            columns.addEventListener("keydown", (event) => {
                const current = buttons.indexOf(event.target);
                if (current < 0) return;
                const indexes = { ArrowLeft: current - 1, ArrowRight: current + 1, Home: 0, End: buttons.length - 1 };
                if (!Object.hasOwn(indexes, event.key)) return;
                event.preventDefault();
                buttons[Math.max(0, Math.min(indexes[event.key], buttons.length - 1))].focus();
            });
            fields.plot.replaceChildren(scale, columns);
            fields["history-rows"].replaceChildren(rows);
            select(buttons[points.findLastIndex((point) => point.samples)]);
        }

        async function loadHistory() {
            const revision = ++historyRevision;
            history = undefined;
            fields["export-history"].disabled = fields.chart.hidden = true;
            fields["history-status"].hidden = false;
            const period = fields.period.selectedOptions[0].textContent;
            put("call-period", (fields.period.value === "24h" ? "Últimas " : "Últimos ") + period);
            if (!overview?.historyAvailable) {
                put("history-status", "O histórico está indisponível neste servidor.");
                renderCalls(undefined, "O histórico de chamadas está indisponível.");
                return;
            }
            put("history-status", "Consultando o histórico…");
            renderCalls(undefined, "Consultando as chamadas…");
            try {
                const data = await request("/dashboard/api/history?range=" + encodeURIComponent(fields.period.value));
                if (revision !== historyRevision || lifetime.signal.aborted) return;
                history = data;
                const hasSamples = data.points.some((point) => point.samples);
                fields.chart.hidden = !hasSamples;
                fields["history-status"].hidden = hasSamples;
                if (hasSamples) renderChart(data.points);
                else put("history-status", "Ainda não há amostras neste período.");
                renderCalls(data.calls);
                fields["export-history"].disabled = !hasSamples && !data.calls.incoming && !data.calls.outgoing;
            } catch (error) {
                if (revision !== historyRevision || lifetime.signal.aborted) return;
                put("history-status", error.message);
                renderCalls(undefined, "Não foi possível consultar as chamadas.");
            }
        }

        async function refresh(withHistory = true) {
            if (loading) return;
            loading = fields.refresh.disabled = true;
            fields.notice.hidden = true;
            try {
                const data = await request("/dashboard/api/overview");
                if (lifetime.signal.aborted) return;
                renderOverview(data);
                if (withHistory) void loadHistory();
            } catch (error) {
                if (lifetime.signal.aborted) return;
                put("notice", error.message);
                fields.notice.hidden = false;
                if (!overview) {
                    put("instance-count", "Instâncias indisponíveis.");
                    put("history-status", "Histórico indisponível.");
                    renderCalls(undefined, "O histórico de chamadas está indisponível.");
                }
            } finally {
                loading = fields.refresh.disabled = false;
            }
        }

        fields.search.addEventListener("input", renderInstances);
        fields.status.addEventListener("change", renderInstances);
        fields.period.addEventListener("change", loadHistory);
        fields.refresh.addEventListener("click", () => refresh());
        fields.clear.addEventListener("click", () => {
            fields.search.value = fields.status.value = "";
            renderInstances();
            fields.search.focus();
        });
        fields["export-instances"].addEventListener("click", () => exportCSV("evogo-instancias", [
            ["Consulta", "Instância", "Status", "Canais", "Piloto de chamadas", "Cadastro"],
            ...instances.map((item) => [overview.capturedAt, item.name, states[item.state], item.channels.join(", "), item.callsEnabled ? "Sim" : "Não", item.createdAt]),
        ]));
        fields["export-history"].addEventListener("click", () => {
            if (!history) return;
            exportCSV("evogo-historico-" + history.range, [
                ["Intervalo", "Amostras", "Instâncias", "Instâncias conectadas", "Chamadas recebidas", "Chamadas realizadas", "Chamadas conectadas", "Tempo em chamada (s)"],
                ...history.points.map(({ at, samples, total, online, calls }) => [at, samples, samples ? total : "", samples ? online : "", calls.incoming, calls.outgoing, calls.connected, calls.connectedSeconds]),
            ]);
        });
        const timer = setInterval(() => {
            if (!document.hidden && overview) void refresh(false);
        }, 45000);
        void refresh();
        return () => {
            clearInterval(timer);
            lifetime.abort();
        };
    }

    function updateManager() {
        const footer = root.querySelector(".mt-auto.p-4.border-t.border-sidebar-border");
        if (creditTemplate && footer?.firstElementChild?.textContent === "Evolution GO" && !footer.querySelector("[data-evogo-credit]")) {
            footer.append(creditTemplate.content.cloneNode(true));
        }

        const page = root.querySelector("main [data-evogo-page]");
        if (page === active?.page) return;
        active?.dispose?.();
        active = undefined;
        if (!page) return;

        const view = template.content.firstElementChild.cloneNode(true);
        const showGuide = page.dataset.evogoPage === "guide";
        view.querySelector(showGuide ? "[data-evogo-dashboard]" : "[data-evogo-guide]").remove();
        page.append(view);
        page.closest("main").scrollTop = 0;
        if (showGuide) {
            view.querySelector("[data-evogo-guide]").hidden = false;
            view.querySelector("h1").focus({ preventScroll: true });
            active = { page };
        } else {
            active = { page, dispose: mountDashboard(view) };
        }
    }

    new MutationObserver(updateManager).observe(root, { childList: true, subtree: true });
    updateManager();
})();
