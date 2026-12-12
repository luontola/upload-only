// The upload form: adding files, the upload of the files in chunks, and the progress.
// See "Phase 4" in docs/plan.md, and the API in web/api.go.

const MAX_PARALLEL = 2;
const FIRST_RETRY_DELAY = 1000;
const MAX_RETRY_DELAY = 30_000;
// A chunk upload that makes no progress for this long is stopped and tried again.
const STALL_TIMEOUT = 120_000;
const SPEED_WINDOW = 10_000;
const RENDER_INTERVAL = 250;

const STATUS_TEXT = {
    pending: "Ready",
    waiting: "Add this file again to continue the upload.",
    queued: "Waiting",
    uploading: "Uploading",
    retrying: "Connection problem. Trying again…",
    complete: "Complete",
    cancelling: "Cancelling…",
};

class Entry {
    constructor({file = null, name, size, lastModified}) {
        this.file = file;
        this.name = name;
        this.size = size;
        this.lastModified = lastModified;
        // pending, waiting, queued, uploading, retrying, complete, failed or cancelling
        this.status = "pending";
        this.set = null;
        this.id = null;
        this.offset = 0;
        this.inFlight = 0;
        this.md5 = "";
        this.error = "";
        this.cancelled = false;
        this.xhr = null;
        this.samples = [];
        this.row = null;
    }

    static fromFile(file) {
        return new Entry({file, name: file.name, size: file.size, lastModified: file.lastModified});
    }

    get loaded() {
        return Math.min(this.size, this.offset + this.inFlight);
    }

    get active() {
        return ["queued", "uploading", "retrying", "cancelling"].includes(this.status);
    }
}

export function initUploadForm(form) {
    const state = JSON.parse(document.getElementById("upload-state").textContent);
    const el = {
        fields: form.querySelector("#form-fields"),
        dropZone: form.querySelector("#drop-zone"),
        fileInput: form.querySelector("#files"),
        table: form.querySelector("#file-list"),
        tbody: form.querySelector("#file-list tbody"),
        tfoot: form.querySelector("#file-list tfoot"),
        message: form.querySelector("#upload-message"),
        uploadButton: form.querySelector("#upload-button"),
        newUploadButton: form.querySelector("#new-upload"),
    };

    /** @type {Entry[]} */
    const entries = [];
    // The set that new files go to, or null when the user is filling in the form for a new set.
    let currentSet = null;
    let creatingSet = false;
    let totalSamples = [];

    // After a page reload, continue with the newest set, if it accepts more files.
    if (state.set) {
        currentSet = {
            uploadId: state.set.uploadId,
            chunkSize: state.set.chunkSize,
            form: state.set.form,
            closesAt: Date.now() + state.set.closesInMs,
            closed: false,
        };
        for (const f of state.set.files) {
            const entry = new Entry(f);
            entry.set = currentSet;
            entry.id = f.id;
            entry.offset = f.offset;
            entry.status = "waiting";
            entries.push(entry);
        }
    }

    // Adding files

    el.fileInput.addEventListener("change", () => {
        addFiles([...el.fileInput.files]);
        el.fileInput.value = "";
    });
    el.dropZone.addEventListener("dragover", event => {
        event.preventDefault();
        el.dropZone.classList.add("dragover");
    });
    el.dropZone.addEventListener("dragleave", () => el.dropZone.classList.remove("dragover"));
    el.dropZone.addEventListener("drop", event => {
        event.preventDefault();
        el.dropZone.classList.remove("dragover");
        addFiles(droppedFiles(event.dataTransfer));
    });
    // A file that is dropped outside the drop zone must not open in the browser.
    window.addEventListener("dragover", event => event.preventDefault());
    window.addEventListener("drop", event => event.preventDefault());

    function droppedFiles(dataTransfer) {
        const files = [];
        let folders = 0;
        for (const item of dataTransfer.items) {
            if (item.kind !== "file") {
                continue;
            }
            if (item.webkitGetAsEntry?.()?.isDirectory) {
                folders++;
                continue;
            }
            const file = item.getAsFile();
            if (file) {
                files.push(file);
            }
        }
        if (folders > 0) {
            showMessage("Folders cannot be uploaded. Open the folder, and select the files in it.", true);
        }
        return files;
    }

    function addFiles(files) {
        if (files.length === 0) {
            return;
        }
        clearMessage();
        if (currentSet === null || creatingSet) {
            entries.push(...files.map(Entry.fromFile));
        } else if (!currentSet.closed) {
            void addToSet(currentSet, files);
        }
        updateControls();
        render();
    }

    async function addToSet(set, files) {
        const res = await request("POST", `/api/sets/${encodeURIComponent(set.uploadId)}/files`,
            {form: set.form, files: files.map(describe)});
        if (res?.status === 409 && res.body?.error === "closed") {
            set.closed = true;
            startNewUpload();
            entries.push(...files.map(Entry.fromFile));
            showMessage("The upload set was closed. Press Upload to upload these files to a new upload set.", true);
            updateControls();
            render();
            return;
        }
        if (!res?.ok) {
            showMessage(errorMessage(res), true);
            return;
        }
        res.body.files.forEach((f, i) => {
            // a file that the user added again after a page reload
            let entry = entries.find(e => e.set === set && e.id === f.id && e.status === "waiting");
            if (entry) {
                entry.file = files[i];
            } else {
                entry = Entry.fromFile(files[i]);
                entry.set = set;
                entry.id = f.id;
                entries.push(entry);
            }
            entry.offset = f.offset;
            entry.status = f.complete ? "complete" : "queued";
        });
        touchSet(set);
        uploadsChanged();
        pump();
    }

    function describe(file) {
        return {name: file.name, size: file.size, lastModified: file.lastModified};
    }

    // Starting a new set

    form.addEventListener("input", updateControls);

    el.uploadButton.addEventListener("click", async () => {
        if (!form.reportValidity()) {
            return;
        }
        const pending = entries.filter(e => e.status === "pending");
        if (pending.length === 0) {
            return;
        }
        const values = formValues();
        creatingSet = true;
        el.fields.disabled = true;
        el.uploadButton.disabled = true;
        clearMessage();
        const res = await request("POST", "/api/sets",
            {page: state.page, form: values, files: pending.map(e => describe(e.file))});
        creatingSet = false;
        if (!res?.ok) {
            el.fields.disabled = false;
            showMessage(errorMessage(res), true);
            updateControls();
            return;
        }
        currentSet = {
            uploadId: res.body.uploadId,
            chunkSize: res.body.chunkSize,
            form: values,
            closed: false,
        };
        res.body.files.forEach((f, i) => {
            const entry = pending[i];
            entry.set = currentSet;
            entry.id = f.id;
            entry.offset = f.offset;
            entry.status = f.complete ? "complete" : "queued";
        });
        touchSet(currentSet);
        // files that were added while the set was being made
        const later = entries.filter(e => e.status === "pending");
        if (later.length > 0) {
            later.forEach(remove);
            void addToSet(currentSet, later.map(e => e.file));
        }
        uploadsChanged();
        updateControls();
        pump();
    });

    el.newUploadButton.addEventListener("click", () => {
        startNewUpload();
        updateControls();
        render();
        el.fields.querySelector("input, textarea")?.focus();
    });

    function startNewUpload() {
        currentSet = null;
        // The transfers of the earlier set continue, but its files that are not uploading
        // cannot be added to it anymore.
        entries.filter(e => e.status === "pending" || e.status === "waiting").forEach(remove);
        clearMessage();
    }

    function formValues() {
        const values = {};
        for (const field of el.fields.elements) {
            if (field.name) {
                values[field.name] = field.value;
            }
        }
        return values;
    }

    // Uploading

    function pump() {
        while (entries.filter(e => e.status === "uploading" || e.status === "retrying").length < MAX_PARALLEL) {
            const next = entries.find(e => e.status === "queued");
            if (!next) {
                break;
            }
            next.status = "uploading";
            uploadFile(next).finally(() => {
                updateControls();
                render();
                pump();
            });
        }
        render();
    }

    async function uploadFile(entry) {
        let delay = FIRST_RETRY_DELAY;
        while (!entry.cancelled) {
            const res = await putChunk(entry).catch(() => null);
            if (entry.cancelled) {
                return;
            }
            if (res?.status === 200 && typeof res.body?.offset === "number") {
                delay = FIRST_RETRY_DELAY;
                entry.status = "uploading";
                entry.offset = res.body.offset;
                if (res.body.complete) {
                    complete(entry, res.body.md5);
                    return;
                }
                touchSet(entry.set);
                continue;
            }
            if (res?.status === 409 && res.body?.error === "offset") {
                entry.offset = res.body.offset;
                continue;
            }
            if (res && res.status !== 200 && !retryable(res)) {
                fail(entry, res);
                return;
            }
            // A network error, a server error or an interrupted chunk: wait, and then ask
            // the server where to continue.
            entry.status = "retrying";
            render();
            await sleep(delay);
            delay = Math.min(delay * 2, MAX_RETRY_DELAY);
            if (entry.cancelled) {
                return;
            }
            const status = await request("GET", fileUrl(entry));
            if (entry.cancelled) {
                return;
            }
            if (status?.ok && typeof status.body?.offset === "number") {
                entry.offset = status.body.offset;
                if (status.body.complete) {
                    complete(entry, status.body.md5);
                    return;
                }
            } else if (status && !status.ok && !retryable(status)) {
                fail(entry, status);
                return;
            }
        }
    }

    function retryable(res) {
        return (res.status >= 500 && res.status !== 507)
            || res.status === 408 || res.status === 429
            || (res.status === 409 && res.body?.error === "busy")
            || (res.status === 400 && res.body?.error === "incomplete chunk");
    }

    function complete(entry, md5) {
        entry.status = "complete";
        entry.offset = entry.size;
        entry.md5 = md5;
        touchSet(entry.set);
        uploadsChanged();
    }

    function fail(entry, res) {
        entry.status = "failed";
        entry.error = errorMessage(res);
        if (res.status === 507) {
            showMessage(entry.error, true);
        }
    }

    function putChunk(entry) {
        return new Promise((resolve, reject) => {
            const start = entry.offset;
            const end = Math.min(start + entry.set.chunkSize, entry.size);
            const xhr = new XMLHttpRequest();
            entry.xhr = xhr;
            let lastProgress = Date.now();
            const watchdog = setInterval(() => {
                if (Date.now() - lastProgress > STALL_TIMEOUT) {
                    xhr.abort();
                }
            }, 5000);
            const done = () => {
                clearInterval(watchdog);
                entry.inFlight = 0;
                entry.xhr = null;
            };
            xhr.open("PUT", fileUrl(entry));
            xhr.setRequestHeader("Upload-Offset", String(start));
            xhr.upload.addEventListener("progress", event => {
                lastProgress = Date.now();
                entry.inFlight = event.loaded;
            });
            xhr.addEventListener("load", () => {
                done();
                resolve({status: xhr.status, body: parseJSON(xhr.responseText)});
            });
            xhr.addEventListener("error", () => {
                done();
                reject(new Error("network error"));
            });
            xhr.addEventListener("abort", () => {
                done();
                reject(new Error("aborted"));
            });
            xhr.send(entry.file.slice(start, end));
        });
    }

    function fileUrl(entry) {
        return `/api/sets/${encodeURIComponent(entry.set.uploadId)}/files/${entry.id}`;
    }

    // Removing and cancelling

    async function cancel(entry) {
        if (entry.status === "pending") {
            remove(entry);
            updateControls();
            render();
            return;
        }
        entry.cancelled = true;
        entry.status = "cancelling";
        entry.xhr?.abort();
        render();
        // The server can still be receiving the aborted chunk ("busy"), so try a few times.
        for (let i = 0; i < 20; i++) {
            const res = await request("DELETE", fileUrl(entry));
            if (res?.ok || res?.status === 404) {
                break;
            }
            if (res?.body?.error === "complete") {
                entry.cancelled = false;
                complete(entry, entry.md5);
                render();
                return;
            }
            await sleep(500);
        }
        remove(entry);
        touchSet(entry.set);
        uploadsChanged();
        updateControls();
        pump();
    }

    function remove(entry) {
        const i = entries.indexOf(entry);
        if (i >= 0) {
            entries.splice(i, 1);
        }
        entry.row?.tr.remove();
        entry.row = null;
    }

    // The set's lifetime

    // touchSet records activity in the set, like the server does, to know when the set closes.
    function touchSet(set) {
        const incomplete = entries.some(e => e.set === set && e.status !== "complete");
        set.closesAt = Date.now() + (incomplete ? state.incompleteTimeoutMs : state.openDurationMs);
    }

    setInterval(() => {
        if (currentSet && !currentSet.closed && Date.now() >= currentSet.closesAt) {
            currentSet.closed = true;
            updateControls();
        }
    }, 1000);

    window.addEventListener("beforeunload", event => {
        if (entries.some(e => e.active)) {
            event.preventDefault();
            event.returnValue = "";
        }
    });

    // Rendering

    function updateControls() {
        const editing = currentSet === null;
        el.fields.disabled = !editing || creatingSet;
        el.uploadButton.hidden = !editing;
        el.uploadButton.disabled = creatingSet || !entries.some(e => e.status === "pending") || !fieldsAreValid();
        el.dropZone.hidden = !editing && currentSet.closed;
        el.table.hidden = entries.length === 0;
    }

    function fieldsAreValid() {
        return [...el.fields.elements].every(field => field.checkValidity());
    }

    function render() {
        const now = Date.now();
        for (const entry of entries) {
            if (!entry.row) {
                entry.row = createRow(entry);
                el.tbody.append(entry.row.tr);
            }
            updateRow(entry, now);
        }
        renderTotals(now);
        el.table.hidden = entries.length === 0;
    }

    setInterval(() => {
        if (entries.some(e => e.active)) {
            render();
        }
    }, RENDER_INTERVAL);

    function createRow(entry) {
        const tr = document.createElement("tr");
        const cells = ["name", "size", "progress", "speed", "timeLeft", "status", "action"]
            .map(() => tr.appendChild(document.createElement("td")));
        const row = {tr};
        [row.name, row.size, row.progressCell, row.speed, row.timeLeft, row.status, row.action] = cells;
        row.name.textContent = entry.name;
        row.size.textContent = formatBytes(entry.size);
        row.progress = document.createElement("progress");
        row.percent = document.createElement("span");
        row.progressCell.append(row.progress, " ", row.percent);
        row.button = document.createElement("button");
        row.button.type = "button";
        row.button.addEventListener("click", () => void cancel(entry));
        row.action.append(row.button);
        return row;
    }

    function updateRow(entry, now) {
        const row = entry.row;
        const loaded = entry.loaded;
        row.progressCell.hidden = entry.status === "pending";
        row.progress.max = Math.max(entry.size, 1);
        row.progress.value = entry.size === 0 && entry.status === "complete" ? 1 : loaded;
        row.percent.textContent = `${percent(loaded, entry.size, entry.status === "complete")}%`;
        const speed = entry.status === "uploading" ? measureSpeed(entry.samples, loaded, now) : null;
        row.speed.textContent = speed === null ? "" : `${formatBytes(Math.round(speed))}/s`;
        row.timeLeft.textContent = speed ? formatDuration((entry.size - loaded) / speed) : "";
        row.status.textContent = entry.status === "failed" ? entry.error : STATUS_TEXT[entry.status];
        row.button.textContent = entry.status === "pending" ? "Remove" : "Cancel";
        row.button.hidden = entry.status === "complete" || entry.status === "cancelling";
    }

    function renderTotals(now) {
        const transfers = entries.filter(e => e.set !== null && e.status !== "waiting");
        el.tfoot.replaceChildren();
        if (transfers.length === 0) {
            totalSamples = [];
            return;
        }
        const size = transfers.reduce((sum, e) => sum + e.size, 0);
        const loaded = transfers.reduce((sum, e) => sum + e.loaded, 0);
        const allComplete = transfers.every(e => e.status === "complete");
        const speed = transfers.some(e => e.status === "uploading") ? measureSpeed(totalSamples, loaded, now) : null;
        const tr = el.tfoot.insertRow();
        const progress = document.createElement("progress");
        progress.max = Math.max(size, 1);
        progress.value = allComplete ? progress.max : loaded;
        const cells = [
            "Total",
            formatBytes(size),
            [progress, " ", `${percent(loaded, size, allComplete)}%`],
            speed === null ? "" : `${formatBytes(Math.round(speed))}/s`,
            speed ? formatDuration((size - loaded) / speed) : "",
            allComplete ? "Complete" : "",
            "",
        ];
        for (const content of cells) {
            const td = tr.insertCell();
            td.append(...[content].flat());
        }
    }

    // Messages

    function showMessage(text, isError = false) {
        el.message.textContent = text;
        el.message.classList.toggle("error", isError);
        el.message.hidden = false;
    }

    function clearMessage() {
        el.message.textContent = "";
        el.message.hidden = true;
    }

    function uploadsChanged() {
        document.body.dispatchEvent(new CustomEvent("uploads-changed"));
    }

    updateControls();
    render();
}

// Helpers

async function request(method, url, body) {
    let res;
    try {
        res = await fetch(url, {
            method,
            headers: body ? {"Content-Type": "application/json"} : {},
            body: body ? JSON.stringify(body) : undefined,
        });
    } catch {
        return null; // a network error
    }
    return {ok: res.ok, status: res.status, body: parseJSON(await res.text().catch(() => ""))};
}

function errorMessage(res) {
    if (!res) {
        return "Cannot connect to the server. Check your network connection, and try again.";
    }
    return res.body?.message ?? `The server returned the error ${res.status}.`;
}

function parseJSON(text) {
    try {
        return JSON.parse(text);
    } catch {
        return null;
    }
}

function sleep(ms) {
    return new Promise(resolve => setTimeout(resolve, ms));
}

// measureSpeed returns bytes per second over the last SPEED_WINDOW, or null if it is not known yet.
function measureSpeed(samples, loaded, now) {
    samples.push({time: now, loaded});
    while (samples.length > 2 && samples[0].time < now - SPEED_WINDOW) {
        samples.shift();
    }
    const first = samples[0];
    const elapsed = now - first.time;
    if (elapsed < 1000) {
        return null;
    }
    return (loaded - first.loaded) * 1000 / elapsed;
}

function percent(part, total, complete) {
    if (complete || total === 0) {
        return complete ? 100 : 0;
    }
    return Math.floor(part * 100 / total);
}

// formatBytes shows a size in SI units, e.g. "1.5 GB". web/upload_page.go has the same function.
export function formatBytes(n) {
    const [divisor, unit] = byteUnit(n);
    return `${formatIn(n, divisor)} ${unit}`;
}

// formatBytesOf shows a part of a size, both in the unit of the size, e.g. "2.5 / 4.0 GB".
// web/upload_page.go has the same function.
export function formatBytesOf(part, size) {
    const [divisor, unit] = byteUnit(size);
    return `${formatIn(part, divisor)} / ${formatIn(size, divisor)} ${unit}`;
}

function byteUnit(n) {
    if (n < 1000) {
        return [1, "B"];
    }
    let f = n;
    let divisor = 1;
    for (const unit of ["kB", "MB", "GB", "TB"]) {
        f /= 1000;
        divisor *= 1000;
        if (f < 999.95 || unit === "TB") {
            return [divisor, unit];
        }
    }
}

function formatIn(n, divisor) {
    return divisor === 1 ? String(n) : (n / divisor).toFixed(1);
}

export function formatDuration(seconds) {
    if (!isFinite(seconds) || seconds < 0) {
        return "";
    }
    const s = Math.ceil(seconds);
    if (s < 60) {
        return `${s} s`;
    }
    if (s < 3600) {
        return `${Math.floor(s / 60)} min ${s % 60} s`;
    }
    return `${Math.floor(s / 3600)} h ${Math.floor(s % 3600 / 60)} min`;
}
